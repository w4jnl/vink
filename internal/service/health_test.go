package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/engine"
)

// pingAs takes a monitor down with a fail ping, or up again.
func (f *fixture) pingAs(t *testing.T, slug string, sig domain.Signal) {
	t.Helper()
	ctx := context.Background()
	tgt, err := f.svc.ResolvePing(ctx, f.project.PingKey, slug, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.RecordPing(ctx, tgt, PingObservation{Signal: sig}); err != nil {
		t.Fatal(err)
	}
}

// giveUp runs the dispatcher until every queued alert was tried six times.
func (f *fixture) giveUp(t *testing.T, disp *engine.Dispatcher) {
	t.Helper()
	for range domain.DeliveryAttempts {
		if _, _, err := disp.RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		f.clock.Add(2*time.Hour + time.Minute)
	}
}

func TestChannelHealth(t *testing.T) {
	f := newFixture(t)
	withNotifier(t, f)
	rc := newReceiver(t)
	rc.fail = true
	ctx := context.Background()
	ch, err := f.svc.CreateChannel(ctx, f.member, &domain.Channel{Name: "hook", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"` + rc.srv.URL + `"}`), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	health := func() domain.ChannelHealth {
		t.Helper()
		cur, err := f.svc.Channel(ctx, f.viewer, ch.ID)
		if err != nil {
			t.Fatal(err)
		}
		h, err := f.svc.ChannelHealth(ctx, f.viewer, cur)
		if err != nil {
			t.Fatal(err)
		}
		n, err := f.svc.FailingChannels(ctx, f.viewer)
		if err != nil || (n == 1) != h.Failing() {
			t.Fatalf("failing channels: %d %v, health %+v", n, err, h)
		}
		return h
	}
	disp := engine.NewDispatcher(f.svc, f.svc.log, f.clock.Now)
	if h := health(); h.Failing() || h.Waiting != 0 || h.LastSent != nil {
		t.Fatalf("new channel: %+v", h)
	}

	// the first attempt fails: retrying
	f.heartbeat(t, "job", "24h", "1h")
	f.pingAs(t, "job", domain.SignalFail)
	if _, _, err := disp.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	h := health()
	if h.Failing() || h.Waiting != 1 || h.Attempts != 1 || !h.NextAttempt.Equal(f.clock.Now().Add(30*time.Second)) || h.Error == "" {
		t.Fatalf("retrying: %+v", h)
	}
	// given up after six
	f.giveUp(t, disp)
	h = health()
	if h.GivenUp != 1 || h.Waiting != 0 || h.Error != "webhook returned 503 Service Unavailable:" && h.Error != "webhook returned 503 Service Unavailable: " {
		t.Fatalf("given up: %+v", h)
	}
	list, n, err := f.svc.ListUndelivered(ctx, f.viewer, f.clock.Now().Add(-24*time.Hour), 20)
	if err != nil || n != 1 || len(list) != 1 || list[0].Kind != "down" || list[0].MonitorSlug != "job" || list[0].Channel != "hook" || !list[0].FailedAt.Equal(h.Since) {
		t.Fatalf("undelivered: %d %+v %v", n, list, err)
	}

	// a failed test changes nothing, one that works ends it; the list stays
	if err := f.svc.TestChannel(ctx, f.member, ch.ID); err == nil || !health().Failing() {
		t.Fatalf("failed test: %v", err)
	}
	rc.mu.Lock()
	rc.fail = false
	rc.mu.Unlock()
	if err := f.svc.TestChannel(ctx, f.member, ch.ID); err != nil || health().Failing() {
		t.Fatalf("test: %v", err)
	}
	if _, n, _ := f.svc.ListUndelivered(ctx, f.viewer, f.clock.Now().Add(-24*time.Hour), 20); n != 1 {
		t.Fatalf("undelivered after the test: %d", n)
	}

	// it fails again, and the next alert that arrives ends it too
	rc.mu.Lock()
	rc.fail = true
	rc.mu.Unlock()
	f.clock.Add(time.Minute)
	f.pingAs(t, "job", domain.SignalOK)
	f.giveUp(t, disp)
	if h := health(); h.GivenUp != 1 {
		t.Fatalf("only what came after the test counts: %+v", h)
	}
	rc.mu.Lock()
	rc.fail = false
	rc.mu.Unlock()
	f.pingAs(t, "job", domain.SignalFail)
	if _, _, err := disp.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if h := health(); h.Failing() || h.LastSent == nil {
		t.Fatalf("after an alert arrived: %+v", h)
	}
	if list, n, _ := f.svc.ListUndelivered(ctx, f.viewer, f.clock.Now().Add(-240*time.Hour), 1); n != 2 || len(list) != 1 || list[0].Kind != "up" {
		t.Fatalf("limit: %d %+v", n, list)
	}
}

func TestAlertsOfASwitchedOffChannelAreDropped(t *testing.T) {
	f := newFixture(t)
	withNotifier(t, f)
	rc := newReceiver(t)
	rc.fail = true
	ctx := context.Background()
	ch, err := f.svc.CreateChannel(ctx, f.member, &domain.Channel{Name: "hook", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"` + rc.srv.URL + `"}`), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	disp := engine.NewDispatcher(f.svc, f.svc.log, f.clock.Now)
	f.heartbeat(t, "job", "24h", "1h")
	f.pingAs(t, "job", domain.SignalFail)
	if _, _, err := disp.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if ch, err = f.svc.SetChannelEnabled(ctx, f.member, ch.ID, false); err != nil {
		t.Fatal(err)
	}
	f.giveUp(t, disp)
	if ch, err = f.svc.SetChannelEnabled(ctx, f.member, ch.ID, true); err != nil {
		t.Fatal(err)
	}
	h, err := f.svc.ChannelHealth(ctx, f.member, ch)
	if err != nil || h.Failing() || h.Waiting != 0 || rc.count() != 1 {
		t.Fatalf("health %+v, %d posts, %v", h, rc.count(), err)
	}
	if _, n, _ := f.svc.ListUndelivered(ctx, f.member, time.Time{}, 20); n != 0 {
		t.Fatalf("undelivered: %d", n)
	}
}

// An org's failing channel shows in the org, never in its projects or in
// another org.
func TestOrgChannelHealthStaysInTheOrg(t *testing.T) {
	f := newFixture(t)
	withNotifier(t, f)
	rc := newReceiver(t)
	rc.fail = true
	ctx := context.Background()
	orgSc := domain.Scope{OrgID: f.org.ID, Role: domain.RoleAdmin, Actor: "user:a"}
	ch, err := f.svc.CreateOrgChannel(ctx, orgSc, &domain.Channel{Name: "ops", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"` + rc.srv.URL + `"}`), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateOrgRoute(ctx, orgSc, &domain.Route{ChannelIDs: []string{ch.ID}, On: []domain.State{domain.StateDown}}); err != nil {
		t.Fatal(err)
	}
	f.heartbeat(t, "job", "24h", "1h")
	f.pingAs(t, "job", domain.SignalFail)
	f.giveUp(t, engine.NewDispatcher(f.svc, f.svc.log, f.clock.Now))

	h, err := f.svc.ChannelHealth(ctx, orgSc, ch)
	if err != nil || h.GivenUp != 1 {
		t.Fatalf("org health: %+v %v", h, err)
	}
	list, n, err := f.svc.ListUndelivered(ctx, orgSc, time.Time{}, 20)
	if err != nil || n != 1 || list[0].ProjectSlug != f.project.Slug {
		t.Fatalf("org undelivered: %d %+v %v", n, list, err)
	}
	if n, _ := f.svc.FailingChannels(ctx, f.member); n != 0 {
		t.Errorf("the project counts the org's channel")
	}
	if _, n, _ := f.svc.ListUndelivered(ctx, f.member, time.Time{}, 20); n != 0 {
		t.Errorf("the project lists the org's alert")
	}
	if h, _ := f.svc.ChannelHealth(ctx, f.member, ch); h.Failing() {
		t.Errorf("the project reads the org's channel: %+v", h)
	}
	other := domain.Scope{OrgID: "other", Role: domain.RoleAdmin, Actor: "user:b"}
	if h, _ := f.svc.ChannelHealth(ctx, other, ch); h.Failing() {
		t.Errorf("another org reads the channel: %+v", h)
	}
	if _, n, _ := f.svc.ListUndelivered(ctx, other, time.Time{}, 20); n != 0 {
		t.Errorf("another org lists the alert")
	}
	member := domain.Scope{OrgID: f.org.ID, Role: domain.RoleMember, Actor: "user:m"}
	if _, _, err := f.svc.ListUndelivered(ctx, member, time.Time{}, 20); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("a member reads the org's list: %v", err)
	}
	if err := f.svc.TestOrgChannel(ctx, orgSc, ch.ID); err == nil {
		t.Error("the test should fail")
	}
}
