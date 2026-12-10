package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/service"
)

// wideEnv is the usual env with a monitor in each of the org's two
// projects, one of them down, and an org key and an admin key.
func wideEnv(t *testing.T) (e *env, orgKey, adminKey string) {
	t.Helper()
	e = newEnv(t)
	ctx := context.Background()
	e.createMonitor("backup")
	lab := domain.Scope{OrgID: e.org.ID, ProjectID: e.other.ID, Role: domain.RoleAdmin, Actor: "test"}
	hb := func() *domain.HeartbeatSpec {
		return &domain.HeartbeatSpec{Schedule: domain.Schedule{Period: domain.MustDuration("1h")}, Grace: domain.MustDuration("5m")}
	}
	if _, err := e.svc.CreateMonitor(ctx, lab, &domain.Monitor{Slug: "nightly", Name: "Nightly", Kind: domain.KindHeartbeat, Tags: []string{"batch"}, Heartbeat: hb()}); err != nil {
		t.Fatal(err)
	}
	tgt, err := e.svc.ResolvePing(ctx, e.other.PingKey, "nightly", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.RecordPing(ctx, tgt, service.PingObservation{Signal: domain.SignalFail}); err != nil {
		t.Fatal(err)
	}
	foreign := domain.Scope{OrgID: e.foreign.OrgID, ProjectID: e.foreign.ID, Role: domain.RoleAdmin, Actor: "test"}
	if _, err := e.svc.CreateMonitor(ctx, foreign, &domain.Monitor{Slug: "acme-job", Name: "Acme job", Kind: domain.KindHeartbeat, Heartbeat: hb()}); err != nil {
		t.Fatal(err)
	}
	if _, orgKey, err = e.svc.CreateOrgAPIKey(ctx, domain.Scope{OrgID: e.org.ID, Role: domain.RoleAdmin, Actor: "seed"}, "dash", domain.AccessRO); err != nil {
		t.Fatal(err)
	}
	if _, adminKey, err = e.svc.CreateAdminKey(ctx, domain.Scope{InstanceAdmin: true, Role: domain.RoleOwner, Actor: "seed"}, "dash", domain.AccessRO, 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	return e, orgKey, adminKey
}

func TestOrgWideReads(t *testing.T) {
	e, orgKey, adminKey := wideEnv(t)

	var projects page[ProjectOverviewOut]
	r := e.key(orgKey, "GET", "/orgs/homelab/projects", nil)
	if r.code != 200 {
		t.Fatalf("projects: %d %s", r.code, r.body)
	}
	r.json(t, &projects)
	if len(projects.Items) != 2 || projects.Items[0].Project != "lab" || projects.Items[1].Project != "prod" {
		t.Fatalf("projects by name: %s", r.body)
	}
	if lab := projects.Items[0]; lab.Org != "homelab" || lab.Total != 1 || lab.Counts[domain.StateDown] != 1 || lab.OpenIncidents != 1 {
		t.Fatalf("lab: %+v", lab)
	}

	var monitors page[WideMonitorOut]
	r = e.key(orgKey, "GET", "/orgs/homelab/monitors", nil)
	r.json(t, &monitors)
	if r.code != 200 || len(monitors.Items) != 2 || monitors.Items[0].Project != "lab" || monitors.Items[0].Slug != "nightly" || monitors.Items[1].Project != "prod" || monitors.Items[1].Slug != "backup" {
		t.Fatalf("monitors: %d %s", r.code, r.body)
	}
	if strings.Contains(string(r.body), "acme-job") {
		t.Fatalf("another org's monitor: %s", r.body)
	}
	if strings.Contains(string(r.body), `"ping_url":"http`) {
		t.Fatalf("a read-only key sees no ping URL: %s", r.body)
	}
	for path, want := range map[string]string{"?state=down": "nightly", "?tag=prod": "backup", "?project=lab": "nightly"} {
		var got page[WideMonitorOut]
		r := e.key(orgKey, "GET", "/orgs/homelab/monitors"+path, nil)
		r.json(t, &got)
		if r.code != 200 || len(got.Items) != 1 || got.Items[0].Slug != want {
			t.Fatalf("%s: %d %s", path, r.code, r.body)
		}
	}
	if r := e.key(orgKey, "GET", "/orgs/homelab/monitors?state=broken", nil); r.code != 400 {
		t.Fatalf("unknown state: %d", r.code)
	}
	if r := e.key(orgKey, "GET", "/orgs/homelab/monitors?project=nope", nil); r.code != 404 {
		t.Fatalf("unknown project: %d", r.code)
	}

	var status WideStatusOut
	r = e.key(orgKey, "GET", "/orgs/homelab/status", nil)
	r.json(t, &status)
	if r.code != 200 || status.Total != 2 || status.Counts[domain.StateDown] != 1 || status.Counts[domain.StateNew] != 1 || len(status.Projects) != 2 {
		t.Fatalf("status: %d %s", r.code, r.body)
	}
	if len(status.OpenIncidents) != 1 || status.OpenIncidents[0].Project != "lab" || status.OpenIncidents[0].Monitor != "nightly" {
		t.Fatalf("open incidents: %s", r.body)
	}

	// who may read: the org's key and anyone with a role there
	for _, p := range []string{"/projects", "/monitors", "/status"} {
		if r := e.key(orgKey, "GET", "/orgs/acme"+p, nil); r.code != 404 {
			t.Fatalf("org key on another org %s: %d", p, r.code)
		}
		if r := e.key(e.rw, "GET", "/orgs/homelab"+p, nil); r.code != 403 || !strings.Contains(string(r.body), "project key acts as its project") {
			t.Fatalf("project key on %s: %d %s", p, r.code, r.body)
		}
		if r := e.key(adminKey, "GET", "/orgs/homelab"+p, nil); r.code != 403 {
			t.Fatalf("admin key on %s: %d", p, r.code)
		}
		member := func(org string) resp {
			return e.do("GET", Prefix+"/orgs/"+org+p, nil, func(r *http.Request) { r.AddCookie(e.cookie) })
		}
		if r := member("homelab"); r.code != 200 {
			t.Fatalf("a member's session on %s: %d %s", p, r.code, r.body)
		}
		if r := member("acme"); r.code != 404 {
			t.Fatalf("a member's session on another org %s: %d", p, r.code)
		}
		if r := e.do("GET", Prefix+"/orgs/homelab"+p, nil, nil); r.code != 401 {
			t.Fatalf("anonymous on %s: %d", p, r.code)
		}
	}
	// the org key still acts on nothing else
	if r := e.key(orgKey, "GET", "/orgs/homelab/agents", nil); r.code != 403 {
		t.Fatalf("org key on agents: %d", r.code)
	}
}

func TestAdminWideReads(t *testing.T) {
	e, orgKey, adminKey := wideEnv(t)

	var projects page[ProjectOverviewOut]
	r := e.key(adminKey, "GET", "/admin/projects", nil)
	r.json(t, &projects)
	if r.code != 200 || len(projects.Items) != 3 || projects.Items[0].Org != "acme" || projects.Items[1].Project != "lab" || projects.Items[2].Project != "prod" {
		t.Fatalf("projects by org and name: %d %s", r.code, r.body)
	}

	var monitors page[WideMonitorOut]
	r = e.key(adminKey, "GET", "/admin/monitors", nil)
	r.json(t, &monitors)
	if r.code != 200 || len(monitors.Items) != 3 || monitors.Items[0].Org != "acme" || monitors.Items[0].Slug != "acme-job" {
		t.Fatalf("monitors: %d %s", r.code, r.body)
	}
	if strings.Contains(string(r.body), `"ping_url":"http`) {
		t.Fatalf("an admin reads as a viewer, without ping URLs: %s", r.body)
	}
	for path, want := range map[string]int{"?org=homelab": 2, "?org=acme": 1, "?project=prod": 2, "?org=homelab&project=prod": 1, "?state=down": 1} {
		var got page[WideMonitorOut]
		r := e.key(adminKey, "GET", "/admin/monitors"+path, nil)
		r.json(t, &got)
		if r.code != 200 || len(got.Items) != want {
			t.Fatalf("%s: %d %s", path, r.code, r.body)
		}
	}
	for _, path := range []string{"?org=nope", "?project=nope", "?org=acme&project=lab"} {
		if r := e.key(adminKey, "GET", "/admin/monitors"+path, nil); r.code != 404 {
			t.Fatalf("%s: %d %s", path, r.code, r.body)
		}
	}

	var status WideStatusOut
	r = e.key(adminKey, "GET", "/admin/status", nil)
	r.json(t, &status)
	if r.code != 200 || status.Total != 3 || status.Counts[domain.StateDown] != 1 || len(status.Projects) != 3 || len(status.OpenIncidents) != 1 || status.OpenIncidents[0].Org != "homelab" {
		t.Fatalf("status: %d %s", r.code, r.body)
	}

	for _, p := range []string{"/projects", "/monitors", "/status"} {
		if r := e.key(orgKey, "GET", "/admin"+p, nil); r.code != 403 {
			t.Fatalf("org key on /admin%s: %d", p, r.code)
		}
		if r := e.key(e.rw, "GET", "/admin"+p, nil); r.code != 403 {
			t.Fatalf("project key on /admin%s: %d", p, r.code)
		}
	}
}
