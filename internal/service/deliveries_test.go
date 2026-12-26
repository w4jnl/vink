package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w4jnl/vink/internal/db"
	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/engine"
	"github.com/w4jnl/vink/internal/notify"
)

// receiver is a webhook sink.
type receiver struct {
	mu     sync.Mutex
	bodies []map[string]any
	fail   bool
	srv    *httptest.Server
}

func newReceiver(t *testing.T) *receiver {
	t.Helper()
	rc := &receiver{}
	rc.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		rc.mu.Lock()
		rc.bodies = append(rc.bodies, m)
		fail := rc.fail
		rc.mu.Unlock()
		if fail {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	t.Cleanup(rc.srv.Close)
	return rc
}

func (rc *receiver) count() int {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return len(rc.bodies)
}

func (rc *receiver) last() map[string]any {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if len(rc.bodies) == 0 {
		return nil
	}
	return rc.bodies[len(rc.bodies)-1]
}

func withNotifier(t *testing.T, f *fixture) {
	t.Helper()
	reg, err := notify.NewRegistry(notify.Options{AllowPrivateTargets: true})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.SetNotifier(reg)
}

func TestDownToWebhookThroughDispatcher(t *testing.T) {
	f := newFixture(t)
	withNotifier(t, f)
	rc := newReceiver(t)
	ctx := context.Background()
	ch, err := f.svc.CreateChannel(ctx, f.member, &domain.Channel{Name: "hook", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"` + rc.srv.URL + `"}`), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	// the default route came with the first channel; add a repeating one
	if _, err := f.svc.CreateRoute(ctx, f.member, &domain.Route{ChannelIDs: []string{ch.ID}, On: []domain.State{domain.StateDown}, RepeatEvery: 10 * time.Minute}); err != nil {
		t.Fatal(err)
	}
	f.heartbeat(t, "job", "1h", "5m", "prod")
	tgt, _ := f.svc.ResolvePing(ctx, f.project.PingKey, "job", "", false)
	if _, _, err := f.svc.RecordPing(ctx, tgt, PingObservation{Signal: domain.SignalOK}); err != nil {
		t.Fatal(err)
	}
	m, _ := f.svc.MonitorBySlug(ctx, f.member, "job")
	now := f.clock.Add(70 * time.Minute)
	if err := f.svc.Tick(ctx, m.ID, now); err != nil {
		t.Fatal(err)
	}
	disp := engine.NewDispatcher(f.svc, f.svc.log, f.clock.Now)
	sent, failed, err := disp.RunOnce(ctx)
	if err != nil || sent != 2 || failed != 0 {
		t.Fatalf("dispatch: sent=%d failed=%d err=%v", sent, failed, err)
	}
	if rc.count() != 2 {
		t.Fatalf("receiver got %d posts", rc.count())
	}
	body := rc.last()
	if body["event"] != "down" || body["title"] != "[vink] DOWN job (prod)" {
		t.Fatalf("payload: %v", body)
	}
	links := body["links"].(map[string]any)
	if !strings.HasSuffix(links["monitor"].(string), "/o/homelab/p/prod/m/job/history") || !strings.Contains(links["ack"].(string), "/a/") {
		t.Fatalf("links: %v", links)
	}
	// nothing more to do right away
	if sent, _, _ := disp.RunOnce(ctx); sent != 0 {
		t.Fatal("re-run must not resend")
	}
	// repeat after the interval, only on the repeating route
	f.clock.Add(11 * time.Minute)
	sent, _, _ = disp.RunOnce(ctx)
	if sent != 1 || rc.last()["repeat"] != true || rc.last()["title"] != "[vink] STILL DOWN job (prod)" {
		t.Fatalf("repeat: sent=%d last=%v", sent, rc.last())
	}
	// ack via the signed link silences repeats
	ackURL := links["ack"].(string)
	token := ackURL[strings.LastIndex(ackURL, "/")+1:]
	inc, err := f.svc.AckIncidentByToken(ctx, token)
	if err != nil || inc.AckedAt == nil || inc.AckedBy != "link:ack" {
		t.Fatalf("ack by token: %+v %v", inc, err)
	}
	f.clock.Add(11 * time.Minute)
	if sent, _, _ := disp.RunOnce(ctx); sent != 0 {
		t.Fatal("acked incident must not repeat")
	}
	if _, err := f.svc.AckIncidentByToken(ctx, "bogus"); err == nil {
		t.Fatal("bogus token accepted")
	}
	// recovery: up delivery on the default route only
	f.clock.Add(time.Minute)
	if _, _, err := f.svc.RecordPing(ctx, tgt, PingObservation{Signal: domain.SignalOK}); err != nil {
		t.Fatal(err)
	}
	sent, _, _ = disp.RunOnce(ctx)
	if sent != 1 || rc.last()["event"] != "up" {
		t.Fatalf("up: sent=%d last=%v", sent, rc.last())
	}
	recent, _ := f.svc.DB().Read().ListRecentDeliveries(ctx, db.ListRecentDeliveriesParams{ProjectID: f.project.ID, Limit: 10})
	if len(recent) != 4 {
		t.Fatalf("recent deliveries: %d", len(recent))
	}
}

func TestFailPingMessageReachesTheChannel(t *testing.T) {
	f := newFixture(t)
	withNotifier(t, f)
	rc := newReceiver(t)
	ctx := context.Background()
	if _, err := f.svc.CreateChannel(ctx, f.member, &domain.Channel{Name: "hook", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"` + rc.srv.URL + `"}`), Enabled: true}); err != nil {
		t.Fatal(err)
	}
	f.heartbeat(t, "job", "1h", "5m", "prod")
	tgt, _ := f.svc.ResolvePing(ctx, f.project.PingKey, "job", "", false)
	if _, _, err := f.svc.RecordPing(ctx, tgt, PingObservation{Signal: domain.SignalOK}); err != nil {
		t.Fatal(err)
	}
	disp := engine.NewDispatcher(f.svc, f.svc.log, f.clock.Now)
	// an exit code with a ?msg=: both land in the text and the payload
	one := int64(1)
	f.clock.Add(time.Minute)
	if _, _, err := f.svc.RecordPing(ctx, tgt, PingObservation{Signal: domain.SignalExit, ExitCode: &one, Msg: "repository is already locked by PID 4120", Body: []byte("ignored when a msg is there")}); err != nil {
		t.Fatal(err)
	}
	if sent, _, err := disp.RunOnce(ctx); err != nil || sent != 1 {
		t.Fatalf("dispatch: sent=%d err=%v", sent, err)
	}
	body := rc.last()
	if body["event"] != "down" || body["message"] != "repository is already locked by PID 4120" || body["exit_code"] != float64(1) || body["reason"] != "exit 1" {
		t.Fatalf("payload: %v", body)
	}
	if text, _ := body["text"].(string); !strings.Contains(text, "exit      1\nmessage   repository is already locked by PID 4120\n") {
		t.Fatalf("text: %q", text)
	}
	// recovery carries neither
	f.clock.Add(time.Minute)
	if _, _, err := f.svc.RecordPing(ctx, tgt, PingObservation{Signal: domain.SignalOK}); err != nil {
		t.Fatal(err)
	}
	if sent, _, _ := disp.RunOnce(ctx); sent != 1 {
		t.Fatalf("up: sent=%d", sent)
	}
	if body := rc.last(); body["event"] != "up" || body["message"] != nil || body["exit_code"] != nil {
		t.Fatalf("up payload: %v", body)
	}
	// a /fail with a POST body and no msg: the tail of the body is the message
	f.clock.Add(time.Minute)
	if _, _, err := f.svc.RecordPing(ctx, tgt, PingObservation{Signal: domain.SignalFail, Body: []byte("restic backup /home\nFatal: unable to open repository\n"), ContentType: "text/plain"}); err != nil {
		t.Fatal(err)
	}
	if sent, _, _ := disp.RunOnce(ctx); sent != 1 {
		t.Fatalf("down again: sent=%d", sent)
	}
	if body := rc.last(); body["event"] != "down" || body["message"] != "restic backup /home\nFatal: unable to open repository" || body["exit_code"] != nil {
		t.Fatalf("body payload: %v", body)
	}
	// a deadline flip has no observation and says nothing
	if n, err := f.svc.BuildNotification(ctx, domain.Delivery{ProjectID: f.project.ID, EventID: firstEventID(t, f, "job"), MonitorID: tgt.Monitor.ID}); err != nil || n.Message != "" || n.ExitCode != nil {
		t.Fatalf("first ok event: %+v %v", n, err)
	}
}

// firstEventID is the oldest event of a monitor: the new → up flip.
func firstEventID(t *testing.T, f *fixture, slug string) string {
	t.Helper()
	events, err := f.svc.ListEvents(context.Background(), f.member, slug, 50)
	if err != nil || len(events) == 0 {
		t.Fatalf("events: %v %v", events, err)
	}
	return events[len(events)-1].ID
}

func TestToggleWorksWhenTheKindCannotBeValidated(t *testing.T) {
	f := newFixture(t)
	withNotifier(t, f)
	ctx := context.Background()
	ch, err := f.svc.CreateChannel(ctx, f.member, &domain.Channel{Name: "mail", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"https://hooks.example.com/x"}`), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	// the instance lost what the kind needs (an SMTP channel on a server without [smtp] host)
	f.svc.SetChannelValidator(func(domain.ChannelKind, []byte) error { return errors.New("no mail server is configured") })
	if _, err := f.svc.UpdateChannel(ctx, f.member, ch.ID, &domain.Channel{Name: "mail", Enabled: false}); err == nil {
		t.Fatal("an update still validates")
	}
	off, err := f.svc.SetChannelEnabled(ctx, f.member, ch.ID, false)
	if err != nil || off.Enabled {
		t.Fatalf("toggle off: %+v %v", off, err)
	}
	on, err := f.svc.SetChannelEnabled(ctx, f.member, ch.ID, true)
	if err != nil || !on.Enabled || string(on.Config) != string(ch.Config) {
		t.Fatalf("toggle on: %+v %v", on, err)
	}
	if _, err := f.svc.SetChannelEnabled(ctx, f.viewer, ch.ID, false); err == nil {
		t.Fatal("a viewer must not toggle")
	}
	if _, err := f.svc.SetChannelEnabled(ctx, f.member, "01ARZ3NDEKTSV4RRFFQ69G5FAV", false); err == nil {
		t.Fatal("an unknown channel must be not found")
	}
	entries, _ := f.svc.AuditLog(ctx, f.admin, AuditFilter{OrgID: f.org.ID, Changes: true})
	var toggles int
	for _, e := range entries.Entries {
		if e.Action == "channel.update" {
			toggles++
		}
	}
	if toggles != 2 {
		t.Fatalf("audit rows for the toggles: %d", toggles)
	}
}

func TestDeliveryFailureBackoffAndDisabledChannel(t *testing.T) {
	f := newFixture(t)
	withNotifier(t, f)
	rc := newReceiver(t)
	rc.fail = true
	ctx := context.Background()
	ch, _ := f.svc.CreateChannel(ctx, f.member, &domain.Channel{Name: "hook", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"` + rc.srv.URL + `"}`), Enabled: true})
	f.heartbeat(t, "job", "1h", "5m")
	tgt, _ := f.svc.ResolvePing(ctx, f.project.PingKey, "job", "", false)
	_, _, _ = f.svc.RecordPing(ctx, tgt, PingObservation{Signal: domain.SignalFail})
	disp := engine.NewDispatcher(f.svc, f.svc.log, f.clock.Now)
	sent, failed, _ := disp.RunOnce(ctx)
	if sent != 0 || failed != 0 {
		t.Fatalf("first attempt: sent=%d failed=%d", sent, failed)
	}
	due, _ := f.svc.DueDeliveries(ctx, ch.ID, f.clock.Now().Add(31*time.Second), 10)
	if len(due) != 1 || due[0].Attempt != 1 || !strings.Contains(due[0].Error, "503") {
		t.Fatalf("rescheduled row: %+v", due)
	}
	// an alert whose channel was switched off is dropped
	if _, err := f.svc.UpdateChannel(ctx, f.member, ch.ID, &domain.Channel{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(time.Minute)
	_, _, _ = disp.RunOnce(ctx)
	due, _ = f.svc.DueDeliveries(ctx, ch.ID, f.clock.Now().Add(3*time.Minute), 10)
	if len(due) != 0 || rc.count() != 1 {
		t.Fatalf("disabled channel: %+v, %d posts", due, rc.count())
	}
}

func TestChannelTest(t *testing.T) {
	f := newFixture(t)
	withNotifier(t, f)
	rc := newReceiver(t)
	ctx := context.Background()
	ch, _ := f.svc.CreateChannel(ctx, f.member, &domain.Channel{Name: "hook", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"` + rc.srv.URL + `"}`), Enabled: true})
	if err := f.svc.TestChannel(ctx, f.member, ch.ID); err != nil {
		t.Fatal(err)
	}
	if rc.last()["event"] != "test" {
		t.Fatalf("test payload: %v", rc.last())
	}
	rc.fail = true
	if err := f.svc.TestChannel(ctx, f.member, ch.ID); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("failing test must surface the error: %v", err)
	}
	if err := f.svc.TestChannel(ctx, f.viewer, ch.ID); err == nil {
		t.Fatal("viewer must not test channels")
	}
	// registry validation is applied on create
	_, err := f.svc.CreateChannel(ctx, f.member, &domain.Channel{Name: "bad", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"ftp://x"}`), Enabled: true})
	if _, ok := domain.AsValidation(err); !ok {
		t.Fatalf("expected validation error from the registry, got %v", err)
	}
}

// Sixty monitors go down while their channel is unreachable and come back
// before the retries: the ups that wait must not crowd out the downs they
// wait for, nor another org's alert.
func TestWaitingDeliveriesDoNotBlockTheOutbox(t *testing.T) {
	f := newFixture(t)
	withNotifier(t, f)
	ctx := context.Background()
	bad, good := newReceiver(t), newReceiver(t)
	bad.fail = true
	channel := func(name, url string) {
		t.Helper()
		if _, err := f.svc.CreateChannel(ctx, f.member, &domain.Channel{Name: name, Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"` + url + `"}`), Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	ping := func(key, slug string, sig domain.Signal) {
		t.Helper()
		tgt, err := f.svc.ResolvePing(ctx, key, slug, "", false)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.svc.RecordPing(ctx, tgt, PingObservation{Signal: sig}); err != nil {
			t.Fatal(err)
		}
	}
	disp := engine.NewDispatcher(f.svc, f.svc.log, f.clock.Now)
	run := func() {
		t.Helper()
		if _, _, err := disp.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	channel("bad", bad.srv.URL)
	const n = 60
	for i := range n {
		f.heartbeat(t, fmt.Sprintf("job%d", i), "24h", "1h")
		ping(f.project.PingKey, fmt.Sprintf("job%d", i), domain.SignalFail)
	}
	run()
	run()
	f.clock.Add(time.Second)
	for i := range n {
		ping(f.project.PingKey, fmt.Sprintf("job%d", i), domain.SignalOK)
	}
	org, err := f.svc.CreateOrg(ctx, f.admin, "other", "Other")
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.svc.CreateProject(ctx, f.admin, org.ID, "p", "P", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	f.member.OrgID, f.member.ProjectID = org.ID, p.ID
	channel("good", good.srv.URL)
	f.heartbeat(t, "victim", "24h", "1h")
	ping(p.PingKey, "victim", domain.SignalFail)
	run()
	if good.count() != 1 {
		t.Fatalf("the healthy channel got %d posts, want 1", good.count())
	}
	// the channel comes back: every down, then every up
	bad.mu.Lock()
	bad.fail, bad.bodies = false, nil
	bad.mu.Unlock()
	f.clock.Add(time.Minute)
	for range 5 {
		run()
	}
	if bad.count() != 2*n || bad.last()["event"] != "up" {
		t.Fatalf("after the repair: %d posts, last %v; want %d ending in up", bad.count(), bad.last()["event"], 2*n)
	}
}
