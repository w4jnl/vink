package service

import (
	"context"
	"strings"
	"testing"

	"github.com/w4jnl/vink/internal/apply"
	"github.com/w4jnl/vink/internal/domain"
)

const applySample = `version: 1
project: {slug: prod, name: Production, timezone: Europe/Amsterdam}
channels:
  - {name: mail, kind: smtp, to: [ops@example.com]}
  - {name: hook, kind: webhook, url: https://hooks.example.com/x, headers: {X-Token: abc}}
routes:
  - {match_tags: [prod], channels: [mail, hook], on: [down, up], repeat_every: 4h}
  - {match_tags: [], channels: [mail], on: [down, up]}
maintenance:
  - {name: weekly patching, match_tags: [prod], rrule: "FREQ=WEEKLY;BYDAY=SU", from: "02:00", to: "04:00"}
monitors:
  - {slug: nightly-backup, kind: heartbeat, schedule: {cron: "0 3 * * *"}, grace: 30m, tags: [backup, prod]}
  - {slug: api-health, name: Public API, kind: http, interval: 30s, tags: [prod], http: {url: https://api.example.com/healthz, expect_body: {jsonpath: {path: $.status, equals: ok}}}}
status_pages:
  - {slug: homelab, title: Homelab status, match_tags: [prod], public: true}
`

func parseSample(t *testing.T, text string) *apply.File {
	t.Helper()
	f, err := apply.Parse([]byte(text), true)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestApplyCreatesUpdatesPrunesAndRoundTrips(t *testing.T) {
	f := newFixture(t)
	withChecker(t, f)
	ctx := context.Background()
	file := parseSample(t, applySample)
	diff, err := f.svc.Apply(ctx, f.member, file, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Created) != 7 || len(diff.Updated) != 0 || len(diff.Unchanged) != 2 || diff.Unchanged[1] != "route * → mail" {
		// the first channel brings a default route, which the file's catch-all route already matches
		t.Fatalf("first apply: %+v", diff)
	}
	// the same file again changes nothing
	diff, err = f.svc.Apply(ctx, f.member, file, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if diff.Changes() != 0 || len(diff.Unchanged) != 9 {
		t.Fatalf("second apply: %+v", diff)
	}
	// export round-trips to an empty diff, with secrets redacted and kept
	exported, err := f.svc.Export(ctx, f.member, false)
	if err != nil {
		t.Fatal(err)
	}
	text, err := apply.Encode(exported)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "headers: '***'") && !strings.Contains(string(text), "headers: \"***\"") && !strings.Contains(string(text), "headers: '***'") {
		if !strings.Contains(string(text), "***") {
			t.Fatalf("export must redact secrets:\n%s", text)
		}
	}
	back := parseSample(t, string(text))
	diff, err = f.svc.Apply(ctx, f.member, back, ApplyOptions{Prune: true})
	if err != nil {
		t.Fatalf("apply export: %v\n%s", err, text)
	}
	if diff.Changes() != 0 {
		t.Fatalf("export round trip: %+v\n%s", diff, text)
	}
	if ch, _ := f.svc.ListChannels(ctx, f.member); !strings.Contains(string(ch[0].Config)+string(ch[1].Config), "abc") {
		t.Fatal("the redacted secret must be kept on apply")
	}
	if _, err := f.svc.Export(ctx, f.viewer, true); err == nil {
		t.Fatal("secrets need edit rights")
	}
	withSecrets, _ := f.svc.Export(ctx, f.member, true)
	if text, _ := apply.Encode(withSecrets); !strings.Contains(string(text), "abc") {
		t.Fatal("export with secrets must include them")
	}
	// a kind change recreates, a dry run changes nothing, prune deletes
	changed := strings.Replace(applySample, "kind: http, interval: 30s, tags: [prod], http: {url: https://api.example.com/healthz, expect_body: {jsonpath: {path: $.status, equals: ok}}}", "kind: tcp, tags: [prod], tcp: {host: api.example.com, port: 443}", 1)
	changed = strings.Replace(changed, "  - {slug: nightly-backup, kind: heartbeat, schedule: {cron: \"0 3 * * *\"}, grace: 30m, tags: [backup, prod]}\n", "", 1)
	dry, err := f.svc.Apply(ctx, f.member, parseSample(t, changed), ApplyOptions{DryRun: true, Prune: true})
	if err != nil {
		t.Fatal(err)
	}
	if !dry.DryRun || len(dry.Recreated) != 1 || dry.Recreated[0] != "monitor api-health" || len(dry.Deleted) != 1 || dry.Deleted[0] != "monitor nightly-backup" {
		t.Fatalf("dry run: %+v", dry)
	}
	if m, err := f.svc.MonitorBySlug(ctx, f.member, "api-health"); err != nil || m.Kind != domain.KindHTTP {
		t.Fatalf("dry run must not change anything: %v %+v", err, m)
	}
	if _, err := f.svc.MonitorBySlug(ctx, f.member, "nightly-backup"); err != nil {
		t.Fatal("dry run must not prune")
	}
	real, err := f.svc.Apply(ctx, f.member, parseSample(t, changed), ApplyOptions{Prune: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(real.Recreated) != 1 || len(real.Deleted) != 1 {
		t.Fatalf("real apply: %+v", real)
	}
	if m, _ := f.svc.MonitorBySlug(ctx, f.member, "api-health"); m.Kind != domain.KindTCP {
		t.Fatalf("recreated: %+v", m)
	}
	if _, err := f.svc.MonitorBySlug(ctx, f.member, "nightly-backup"); err == nil {
		t.Fatal("pruned monitor still exists")
	}
	// mistakes come back as field errors with the list index, and nothing is applied
	bad := strings.Replace(applySample, "channels: [mail, hook]", "channels: [mail, nope]", 1)
	if _, err := f.svc.Apply(ctx, f.member, parseSample(t, bad), ApplyOptions{}); err == nil || !strings.Contains(err.Error(), "routes[0].channels") {
		t.Fatalf("unknown channel: %v", err)
	}
	if _, err := f.svc.Apply(ctx, f.viewer, file, ApplyOptions{}); err == nil {
		t.Fatal("viewers cannot apply")
	}
	wrong := strings.Replace(applySample, "slug: prod, ", "slug: other, ", 1)
	if _, err := f.svc.Apply(ctx, f.member, parseSample(t, wrong), ApplyOptions{}); err == nil || !strings.Contains(err.Error(), "project.slug") {
		t.Fatalf("project slug mismatch: %v", err)
	}
}

// TestApplySections: every section of a project file is created, updated
// and pruned in a fixed order, with one audit row for the whole apply.
func TestApplySections(t *testing.T) {
	f := newFixture(t)
	withChecker(t, f)
	ctx := context.Background()
	run := func(file *apply.File, o ApplyOptions) *apply.Diff {
		t.Helper()
		diff, err := f.svc.Apply(ctx, f.member, file, o)
		if err != nil {
			t.Fatal(err)
		}
		return diff
	}
	expect := func(step string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, "; ") != strings.Join(want, "; ") {
			t.Errorf("%s:\n got %q\nwant %q", step, got, want)
		}
	}
	first := run(parseSample(t, applySample), ApplyOptions{})
	expect("created", first.Created, "channel mail", "channel hook", "route prod → mail, hook", "maintenance weekly patching", "page homelab", "monitor nightly-backup", "monitor api-health")
	expect("unchanged", first.Unchanged, "project prod", "route * → mail")

	member := f.member
	f.member.Role = domain.RoleAdmin // renaming the project takes an admin
	changed := parseSample(t, strings.NewReplacer(
		"name: Production", "name: Prod",
		"to: [ops@example.com]", "to: [oncall@example.com]",
		"{name: hook, kind: webhook,", "{name: hook, enabled: false, kind: webhook,",
		"on: [down, up], repeat_every: 4h", "repeat_every: 2h",
		`to: "04:00"`, `to: "05:00"`,
		"title: Homelab status", "title: Status",
		"grace: 30m", "grace: 45m",
	).Replace(applySample))
	second := run(changed, ApplyOptions{})
	expect("updated", second.Updated, "project prod", "channel mail", "channel hook", "route prod → mail, hook", "maintenance weekly patching", "page homelab", "monitor nightly-backup")
	expect("left", second.Unchanged, "route * → mail", "monitor api-health")
	expect("none created", second.Created)
	routes, err := f.svc.ListRoutes(ctx, f.member)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range routes {
		if len(r.On) != 2 {
			t.Errorf("a route without on: fires on down and up: %+v", r)
		}
	}
	// a page password is written every time: vink cannot compare it
	secret := "s3cret pass"
	changed.StatusPages[0].Password = secret
	expect("page password", run(changed, ApplyOptions{}).Updated, "page homelab")

	// without prune nothing goes; with it monitors, routes and channels do,
	// and maintenance and pages stay
	empty := &apply.File{Version: 1}
	if d := run(empty, ApplyOptions{}); d.Changes() != 0 || len(d.Unchanged) != 0 {
		t.Fatalf("an empty file: %+v", d)
	}
	pruned := run(empty, ApplyOptions{Prune: true}).Deleted
	if len(pruned) != 6 || !strings.HasPrefix(pruned[0], "monitor ") || !strings.HasPrefix(pruned[1], "monitor ") ||
		!strings.HasPrefix(pruned[2], "route ") || !strings.HasPrefix(pruned[3], "route ") || !strings.HasPrefix(pruned[4], "channel ") || !strings.HasPrefix(pruned[5], "channel ") {
		t.Errorf("pruned: %q", pruned)
	}
	windows, _ := f.svc.ListMaintenance(ctx, f.member)
	pages, _ := f.svc.ListStatusPages(ctx, f.member)
	if len(windows) != 1 || len(pages) != 1 {
		t.Errorf("prune leaves maintenance and pages: %d %d", len(windows), len(pages))
	}
	log, err := f.svc.AuditLog(ctx, f.member, AuditFilter{Changes: true})
	if err != nil {
		t.Fatal(err)
	}
	applies := 0
	for _, e := range log.Entries {
		switch e.Action {
		case "apply":
			applies++
		case "project.create", "org.create":
		default:
			t.Errorf("an apply writes one row of its own: %s %s", e.Action, e.Target)
		}
	}
	if applies != 5 {
		t.Errorf("apply rows: %d", applies)
	}

	// only an admin renames the project
	f.member = member
	if _, err := f.svc.Apply(ctx, f.member, parseSample(t, applySample), ApplyOptions{}); err == nil {
		t.Error("a member renamed the project")
	}
}

// TestApplySectionErrors: a mistake names its section and list index, the
// first section in the file's order wins, and nothing is applied.
func TestApplySectionErrors(t *testing.T) {
	f := newFixture(t)
	withChecker(t, f)
	ctx := context.Background()
	if _, err := f.svc.Apply(ctx, f.member, parseSample(t, applySample), ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		edit  func(file *apply.File)
		field string
	}{
		{"channel without a name", func(file *apply.File) { file.Channels[1].Name = "" }, "channels[1].name"},
		{"channel update", func(file *apply.File) { file.Channels[1].Kind = "pigeon" }, "channels[1].kind"},
		{"channel create", func(file *apply.File) { file.Channels[1].Name, file.Channels[1].Kind = "new", "pigeon" }, "channels[1].kind"},
		{"route channel", func(file *apply.File) { file.Routes[1].Channels = []string{"nope"} }, "routes[1].channels"},
		{"route update", func(file *apply.File) { file.Routes[0].RepeatEvery = domain.MustDuration("1m") }, "routes[0].repeat_every"},
		{"route create", func(file *apply.File) {
			file.Routes[0].MatchTags, file.Routes[0].RepeatEvery = []string{"x"}, domain.MustDuration("1m")
		}, "routes[0].repeat_every"},
		{"maintenance update", func(file *apply.File) { file.Maintenance[0].Timezone = "Mars/Base" }, "maintenance[0].timezone"},
		{"maintenance create", func(file *apply.File) {
			file.Maintenance[0].Name, file.Maintenance[0].Timezone = "new", "Mars/Base"
		}, "maintenance[0].timezone"},
		{"page update", func(file *apply.File) { file.StatusPages[0].Title = "" }, "status_pages[0].title"},
		{"page create", func(file *apply.File) { file.StatusPages[0].Slug = "Bad Slug" }, "status_pages[0].slug"},
		{"monitor update", func(file *apply.File) { file.Monitors[0].Tags = []string{"no spaces allowed"} }, "monitors[0].tags"},
		{"monitor create", func(file *apply.File) { file.Monitors[0].Slug = "Bad Slug" }, "monitors[0].slug"},
		{"the first section wins", func(file *apply.File) {
			file.Monitors[0].Slug, file.StatusPages[0].Slug, file.Routes[0].Channels = "Bad Slug", "Bad Slug", []string{"nope"}
		}, "routes[0].channels"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := parseSample(t, applySample)
			file.Channels[0].Config["to"] = []any{"changed@example.com"} // would be applied first
			tc.edit(file)
			_, err := f.svc.Apply(ctx, f.member, file, ApplyOptions{Prune: true})
			if !invalidField(err, tc.field) {
				t.Fatalf("error %v, want one on %s", err, tc.field)
			}
			if d, err := f.svc.Apply(ctx, f.member, parseSample(t, applySample), ApplyOptions{DryRun: true}); err != nil || d.Changes() != 0 {
				t.Fatalf("a failed apply left changes: %v %+v", err, d)
			}
		})
	}
}
