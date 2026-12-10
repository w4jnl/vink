package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/service"
)

// wideCLI adds a second project with a down monitor and a second org to
// the usual env, and returns an org key and an instance admin key.
func wideCLI(t *testing.T) (e *cliEnv, orgKey, adminKey string) {
	t.Helper()
	e = newCLIEnv(t)
	ctx := context.Background()
	root := domain.Scope{InstanceAdmin: true, Role: domain.RoleOwner, Actor: "seed"}
	e.monitor("web")
	hb := func() *domain.HeartbeatSpec {
		return &domain.HeartbeatSpec{Schedule: domain.Schedule{Period: domain.MustDuration("1h")}, Grace: domain.MustDuration("5m")}
	}
	lab, err := e.svc.CreateProject(ctx, root, e.project.OrgID, "lab", "Lab", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	labSc := domain.Scope{OrgID: lab.OrgID, ProjectID: lab.ID, Role: domain.RoleAdmin, Actor: "test"}
	if _, err := e.svc.CreateMonitor(ctx, labSc, &domain.Monitor{Slug: "nightly", Name: "Nightly", Kind: domain.KindHeartbeat, Tags: []string{"batch"}, Heartbeat: hb()}); err != nil {
		t.Fatal(err)
	}
	tgt, err := e.svc.ResolvePing(ctx, lab.PingKey, "nightly", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.RecordPing(ctx, tgt, service.PingObservation{Signal: domain.SignalFail}); err != nil {
		t.Fatal(err)
	}
	acme, err := e.svc.CreateOrg(ctx, root, "acme", "Acme")
	if err != nil {
		t.Fatal(err)
	}
	shop, err := e.svc.CreateProject(ctx, root, acme.ID, "shop", "Shop", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CreateMonitor(ctx, domain.Scope{OrgID: acme.ID, ProjectID: shop.ID, Role: domain.RoleAdmin, Actor: "test"},
		&domain.Monitor{Slug: "checkout", Name: "Checkout", Kind: domain.KindHeartbeat, Heartbeat: hb()}); err != nil {
		t.Fatal(err)
	}
	if _, orgKey, err = e.svc.CreateOrgAPIKey(ctx, domain.Scope{OrgID: e.project.OrgID, Role: domain.RoleAdmin, Actor: "seed"}, "dash", domain.AccessRO); err != nil {
		t.Fatal(err)
	}
	if _, adminKey, err = e.svc.CreateAdminKey(ctx, root, "dash", domain.AccessRO, 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	return e, orgKey, adminKey
}

func TestCLIOrgKeyReadsEveryProject(t *testing.T) {
	e, orgKey, _ := wideCLI(t)
	t.Setenv("VINK_KEY", orgKey)

	out, errs, code := e.run("", "ls")
	if code != 0 || !strings.HasPrefix(out, "PROJECT") || !strings.Contains(out, "lab") || !strings.Contains(out, "nightly") || !strings.Contains(out, "web") || strings.Contains(out, "checkout") {
		t.Fatalf("ls: %d %s %s", code, out, errs)
	}
	if out, _, code := e.run("", "ls", "--project", "lab"); code != 0 || !strings.Contains(out, "nightly") || strings.Contains(out, "web") {
		t.Fatalf("ls --project: %d %s", code, out)
	}
	if out, _, code := e.run("", "ls", "--state", "down"); code != 0 || !strings.Contains(out, "nightly") || strings.Contains(out, "web") {
		t.Fatalf("ls --state: %d %s", code, out)
	}
	if out, _, code := e.run("", "ls", "--json"); code != 0 || !strings.Contains(out, `"project":"lab"`) {
		t.Fatalf("ls --json: %d %s", code, out)
	}
	if _, errs, code := e.run("", "ls", "--project", "nope"); code == 0 || !strings.Contains(errs, "project not found") {
		t.Fatalf("ls --project nope: %d %s", code, errs)
	}
	if _, errs, code := e.run("", "ls", "--org", "acme"); code != 1 || !strings.Contains(errs, "reads the org homelab only") {
		t.Fatalf("ls --org acme: %d %s", code, errs)
	}

	out, errs, code = e.run("", "status")
	if code != 3 || !strings.Contains(out, "2 projects") || !strings.Contains(out, "2 monitors") || !strings.Contains(out, "lab/nightly down for") {
		t.Fatalf("status: %d %s %s", code, out, errs)
	}
	if out, _, code := e.run("", "status", "--project", "prod"); code != 0 || !strings.Contains(out, "1 project ") || strings.Contains(out, "nightly") {
		t.Fatalf("status --project: %d %s", code, out)
	}

	out, errs, code = e.run("", "projects")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 3 || !strings.HasPrefix(lines[0], "PROJECT") || !strings.HasPrefix(lines[1], "lab") || !strings.HasPrefix(lines[2], "prod") {
		t.Fatalf("projects: %d %s %s", code, out, errs)
	}
	if f := strings.Fields(lines[1]); len(f) != 9 || f[2] != "1" || f[5] != "1" || f[8] != "1" {
		t.Fatalf("lab row: %q", lines[1])
	}
}

func TestCLIAdminKeyReadsEveryOrg(t *testing.T) {
	e, _, adminKey := wideCLI(t)
	t.Setenv("VINK_KEY", adminKey)

	out, errs, code := e.run("", "ls")
	if code != 0 || !strings.HasPrefix(out, "ORG") || !strings.Contains(out, "checkout") || !strings.Contains(out, "nightly") || !strings.Contains(out, "web") {
		t.Fatalf("ls: %d %s %s", code, out, errs)
	}
	if out, _, code := e.run("", "ls", "--org", "acme"); code != 0 || !strings.Contains(out, "checkout") || strings.Contains(out, "nightly") {
		t.Fatalf("ls --org: %d %s", code, out)
	}
	if out, _, code := e.run("", "status"); code != 3 || !strings.Contains(out, "3 projects") || !strings.Contains(out, "homelab/lab/nightly down for") {
		t.Fatalf("status: %d %s", code, out)
	}
	if out, _, code := e.run("", "status", "--org", "acme"); code != 0 || !strings.Contains(out, "1 project ") {
		t.Fatalf("status --org: %d %s", code, out)
	}
	out, _, code = e.run("", "projects")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 4 || !strings.HasPrefix(lines[0], "ORG") || !strings.HasPrefix(lines[1], "acme") || !strings.HasPrefix(lines[3], "homelab") {
		t.Fatalf("projects: %d %s", code, out)
	}
}

func TestCLIProjectKeyStaysInItsProject(t *testing.T) {
	e, _, _ := wideCLI(t)
	if out, _, code := e.run("", "ls"); code != 0 || !strings.HasPrefix(out, "SLUG") || !strings.Contains(out, "web") || strings.Contains(out, "nightly") {
		t.Fatalf("ls: %d %s", code, out)
	}
	if _, errs, code := e.run("", "ls", "--project", "lab"); code != 1 || !strings.Contains(errs, "reads the project homelab/prod only") {
		t.Fatalf("ls --project: %d %s", code, errs)
	}
	out, _, code := e.run("", "projects")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 2 || !strings.HasPrefix(lines[1], "prod") {
		t.Fatalf("projects: %d %s", code, out)
	}
	if out, _, code := e.run("", "status"); code != 0 || strings.Contains(out, "project") || !strings.Contains(out, "1 monitors") {
		t.Fatalf("status: %d %s", code, out)
	}
}

func TestCLIUptimeAndPages(t *testing.T) {
	e, orgKey, adminKey := wideCLI(t)
	ctx := context.Background()
	if _, err := e.svc.CreateStatusPage(ctx, e.scope, &domain.StatusPage{Slug: "prod-status", Title: "Prod status", Public: true}, ""); err != nil {
		t.Fatal(err)
	}
	orgAdmin := domain.Scope{OrgID: e.project.OrgID, Role: domain.RoleAdmin, Actor: "test"}
	if _, err := e.svc.CreateOrgStatusPage(ctx, orgAdmin, &domain.StatusPage{Slug: "homelab-status", Title: "Homelab status"}, "open sesame 1"); err != nil {
		t.Fatal(err)
	}

	// a project key: its project
	out, errs, code := e.run("", "uptime", "--width", "120")
	if code != 0 || !strings.HasPrefix(out, "Prod  ·  ● All systems operational\n") || !strings.Contains(out, "\nmonitors\n  web  ◌ new  "+strings.Repeat("·", 90)+"  no data\n") ||
		!strings.Contains(out, "90 days to today  ·  ━ up  ▄ late  █ down  · no data") || !strings.Contains(out, "\nupdated ") {
		t.Fatalf("uptime: %d %q %s", code, out, errs)
	}
	if out, _, code := e.run("", "uptime", "--width", "70"); code != 0 || !strings.Contains(out, "  web  ◌ new  "+strings.Repeat("·", 45)+"  no data\n") || !strings.Contains(out, "90 days to today, 2 days a cell") {
		t.Fatalf("a narrow terminal folds days: %d %q", code, out)
	}
	if out, _, code := e.run("", "uptime", "--days", "7", "--width", "60"); code != 0 || !strings.Contains(out, "  web  ◌ new  "+strings.Repeat("·", 7)+"  no data\n") || !strings.Contains(out, "7 days to today  ·") {
		t.Fatalf("--days 7: %d %q", code, out)
	}
	if _, errs, code := e.run("", "uptime", "--days", "5"); code != 1 || !strings.Contains(errs, "--days is 7, 30 or 90") {
		t.Fatalf("--days 5: %d %s", code, errs)
	}
	if out, _, code := e.run("", "uptime", "prod-status"); code != 0 || !strings.HasPrefix(out, "Prod status  ·  ") {
		t.Fatalf("uptime of a page: %d %q", code, out)
	}
	if _, errs, code := e.run("", "uptime", "homelab-status"); code == 0 || !strings.Contains(errs, "status page not found") {
		t.Fatalf("the org's page with a project key: %d %s", code, errs)
	}
	if _, errs, code := e.run("", "uptime", "prod-status", "--tag", "x"); code != 1 || !strings.Contains(errs, "leave out --tag") {
		t.Fatalf("page with --tag: %d %s", code, errs)
	}
	if out, _, code := e.run("", "uptime", "--json"); code != 0 || !strings.Contains(out, `"days":["none"`) {
		t.Fatalf("uptime --json: %d %s", code, out)
	}
	if out, _, code := e.run("", "pages"); code != 0 || !strings.Contains(out, "prod-status") || !strings.Contains(out, "project prod") || strings.Contains(out, "homelab-status") {
		t.Fatalf("pages: %d %s", code, out)
	}

	// an org key: every project, the down one named
	t.Setenv("VINK_KEY", orgKey)
	out, errs, code = e.run("", "uptime", "--width", "100")
	if code != 0 || !strings.HasPrefix(out, "Homelab  ·  ◆ 1 service down\n") || !strings.Contains(out, "\nLab\n  Nightly  ◆ down  ") || !strings.Contains(out, "\nProd\n  web      ◌ new   ") ||
		!strings.Contains(out, "\nOpen incidents\n  Nightly  lab  since ") {
		t.Fatalf("org uptime: %d %q %s", code, out, errs)
	}
	if !strings.Contains(out, "█  ") {
		t.Fatalf("today is down for the down monitor: %q", out)
	}
	if out, _, code := e.run("", "uptime", "--project", "prod"); code != 0 || strings.Contains(out, "Nightly") || !strings.Contains(out, "All systems operational") {
		t.Fatalf("org uptime --project: %d %q", code, out)
	}
	if out, _, code := e.run("", "uptime", "--tag", "batch"); code != 0 || !strings.Contains(out, "Nightly") || strings.Contains(out, "web") {
		t.Fatalf("org uptime --tag: %d %q", code, out)
	}
	if out, _, code := e.run("", "uptime", "homelab-status"); code != 0 || !strings.HasPrefix(out, "Homelab status  ·  ◆ 1 service down") {
		t.Fatalf("org page: %d %q", code, out)
	}
	out, _, code = e.run("", "pages")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 3 || !strings.HasPrefix(lines[1], "homelab-status") || !strings.Contains(lines[1], "password") || !strings.Contains(lines[1], " org ") || !strings.HasPrefix(lines[2], "prod-status") || !strings.Contains(lines[2], "public") {
		t.Fatalf("org pages: %d %s", code, out)
	}
	if _, errs, code := e.run("", "pages", "--org", "acme"); code != 1 || !strings.Contains(errs, "reads the org homelab only") {
		t.Fatalf("pages --org with an org key: %d %s", code, errs)
	}

	// an admin key: a view per org
	t.Setenv("VINK_KEY", adminKey)
	out, _, code = e.run("", "uptime", "--width", "100")
	if code != 0 || !strings.HasPrefix(out, "Acme  ·  ● All systems operational\n") || !strings.Contains(out, "\n\nHomelab  ·  ◆ 1 service down\n") || !strings.Contains(out, "Checkout") {
		t.Fatalf("admin uptime: %d %q", code, out)
	}
	if out, _, code := e.run("", "uptime", "--org", "acme"); code != 0 || strings.Contains(out, "Homelab") {
		t.Fatalf("admin uptime --org: %d %q", code, out)
	}
	if out, _, code := e.run("", "pages"); code != 0 || !strings.Contains(out, "homelab/prod") || !strings.Contains(out, "homelab-status") {
		t.Fatalf("admin pages: %d %s", code, out)
	}
}
