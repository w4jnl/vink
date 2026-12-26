package web

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/w4jnl/vink/internal/config"
	"github.com/w4jnl/vink/internal/domain"
)

// TestProjectAccessTab: an org admin gives a role in one project, changes
// and removes it, and invites into one project.
func TestProjectAccessTab(t *testing.T) {
	e := newEnvAuth(t, proxyAuth(config.RolesVink))
	root := "/o/homelab/admin/members"
	e.get(root, false).has(t, `Project access</h2>`, `href="/o/homelab/admin/members?access=1">Give access</a>`)
	e.get(root+"?access=1", false).has(t, `Give access to one project</h2>`, `Sign-in name`, `<option value="`+e.project.ID+`"`)
	give := func(name, role string) page {
		return e.post(root+"/access", url.Values{"acc_name": {name}, "acc_project": {e.project.ID}, "acc_role": {role}}, false)
	}
	if r := give("JDoe", "admin"); r.code != 303 || !strings.Contains(r.hdr.Get("Location"), "jdoe+is+admin+in+prod+now.") {
		t.Fatalf("give: %d %s", r.code, r.hdr.Get("Location"))
	}
	if r := give("jdoe", "viewer"); r.code != 422 || !strings.Contains(r.body, "Has a role in this project already") {
		t.Fatalf("twice: %d", r.code)
	}
	if r := give("bob", "owner"); r.code != 422 {
		t.Fatalf("owner: %d", r.code)
	}
	u, err := e.svc.UserBySubject(context.Background(), "jdoe")
	if err != nil {
		t.Fatal(err)
	}
	e.get(root, false).has(t, `<span>1 person</span>`, `aria-label="Role for jdoe in prod"`)
	row := root + "/" + u.ID + "/projects/" + e.project.ID
	r := e.post(row+"/role", url.Values{"role": {"viewer"}}, true)
	if r.code != 200 || !strings.Contains(r.body, `<option value="viewer" selected>`) || strings.Contains(r.body, "<main") {
		t.Fatalf("change: %d %s", r.code, r.body)
	}
	e.get("/o/homelab/admin/audit", false).has(t, "in project prod")
	if r := e.post(row+"/remove", nil, false); r.code != 303 {
		t.Fatalf("remove: %d", r.code)
	}
	if p := e.proxyGet(projPath, "jdoe", ""); p.code != 404 {
		t.Fatalf("after the removal: %d", p.code)
	}

	inv := e.post(root+"/invites", url.Values{"inv_for": {"Lisa"}, "inv_role": {"viewer"}, "inv_project": {e.project.ID}}, false)
	inv.has(t, "only prod")
	link := regexpFind(inv.body, `/invite/iv_[A-Za-z0-9_-]+`)
	e.do("GET", link, nil, false, false).has(t, "Join homelab / prod")
}

// TestProjectOnlyPerson: a group for one project opens that project and
// nothing else of the org, whatever the role.
func TestProjectOnlyPerson(t *testing.T) {
	e := newEnvAuth(t, proxyAuth(config.RolesGroups))
	ctx := context.Background()
	admin := domain.Scope{InstanceAdmin: true, Role: domain.RoleOwner, Actor: "test"}
	org, _ := e.svc.OrgBySlug(ctx, "homelab")
	if _, err := e.svc.CreateProject(ctx, admin, org.ID, "secret", "Secret", "UTC"); err != nil {
		t.Fatal(err)
	}
	const groups = "vink:homelab/prod:admin"
	for path, want := range map[string]int{
		projPath: 200, projPath + "/settings/channels": 200, projPath + "/settings/keys": 200, "/projects": 200,
		"/o/homelab/p/secret": 404, "/o/homelab/p/secret/settings/channels": 404,
		"/o/homelab/admin": 404, "/o/homelab/admin/members": 404, "/o/homelab/admin/projects": 404, "/o/homelab/admin/channels": 404,
		"/o/homelab/admin/audit": 404, "/o/homelab/admin/agents": 404, "/admin/users": 404,
	} {
		p := e.proxyGet(path, "anna", groups)
		if p.code != want {
			t.Errorf("%s: %d, want %d", path, p.code, want)
		}
		if strings.Contains(p.body, "secret") && p.code == 200 {
			t.Errorf("%s names the other project", path)
		}
		if p.code == 200 && (strings.Contains(p.body, "+ Project") || strings.Contains(p.body, "/o/homelab/admin/")) {
			t.Errorf("%s links to the org's settings", path)
		}
	}
	if home := e.proxyGet("/", "anna", groups); home.code != 303 || home.hdr.Get("Location") != projPath {
		t.Errorf("home: %d %s", home.code, home.hdr.Get("Location"))
	}
	// the org's admin sees where the role comes from and cannot change it here
	tab := e.get("/o/homelab/admin/members", false)
	tab.has(t, "anna · role from the proxy’s groups", "1 member is from the proxy.", "vink:homelab/&lt;project&gt;:&lt;role&gt; for one project")
	if sel := regexpFind(tab.body, `<select[^>]*aria-label="Role for anna in prod"[^>]*>`); !strings.Contains(sel, "disabled") {
		t.Errorf("the select is open: %q", sel)
	}
	// the group goes, the access goes with the next request
	if p := e.proxyGet(projPath, "anna", "staff"); p.code != 404 {
		t.Errorf("without the group: %d", p.code)
	}
}
