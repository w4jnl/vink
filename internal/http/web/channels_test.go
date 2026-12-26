package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/w4jnl/vink/internal/domain"
)

// TestChannelHandlersPerLevel walks the channel handlers of a project and
// of an org through the same steps: both answer alike, each at its own
// path, except that a project's swapped tab also refreshes the top bar.
func TestChannelHandlersPerLevel(t *testing.T) {
	var hits int
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; w.WriteHeader(200) }))
	defer hook.Close()
	for _, tc := range []struct {
		name, root string
		list       func(e *env) ([]*domain.Channel, error)
		topnav     bool
	}{
		{"project", projPath + "/settings/channels", func(e *env) ([]*domain.Channel, error) {
			return e.svc.ListChannels(context.Background(), e.scope)
		}, true},
		{"org", "/o/homelab/admin/channels", func(e *env) ([]*domain.Channel, error) {
			return e.svc.ListOrgChannels(context.Background(), domain.Scope{OrgID: e.org.ID, Role: domain.RoleAdmin})
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			form := func(name, target string) url.Values {
				return url.Values{"name": {name}, "kind": {"webhook"}, "url": {target}}
			}
			with := func(v url.Values, key, value string) url.Values {
				v.Set(key, value)
				return v
			}
			expect := func(step string, p page, code int, parts ...string) {
				t.Helper()
				if p.code != code {
					t.Fatalf("%s: %d, want %d: %s", step, p.code, code, p.body)
				}
				p.has(t, parts...)
			}
			saved := func(step string, p page) {
				t.Helper()
				if p.code != 303 || p.hdr.Get("Location") != tc.root {
					t.Fatalf("%s: %d %s %s", step, p.code, p.hdr.Get("Location"), p.body)
				}
			}
			swapped := func(step string, p page) {
				t.Helper()
				if strings.Contains(p.body, "<html") || strings.Contains(p.body, `hx-target=".vk-top__nav"`) != tc.topnav {
					t.Errorf("%s: want the tab alone, with the top bar: %v\n%s", step, tc.topnav, p.body)
				}
			}
			channels := func(want int) []*domain.Channel {
				t.Helper()
				list, err := tc.list(e)
				if err != nil || len(list) != want {
					t.Fatalf("channels: %v %d, want %d", err, len(list), want)
				}
				return list
			}

			// a refused form test names the field and saves nothing
			expect("bad test", e.post(tc.root, with(form("hook", "ftp://x"), "action", "test"), true), 422, "vk-field--error", `value="hook"`)
			channels(0)
			saved("create", e.post(tc.root, with(form("hook", hook.URL+"/x"), "headers", "X-Token: abc"), false))
			saved("create another", e.post(tc.root, form("other", hook.URL+"/o"), false))
			if p := e.post(tc.root, form("third", hook.URL+"/t"), true); p.code != 204 || p.hdr.Get("HX-Redirect") != tc.root {
				t.Fatalf("htmx create: %d %v", p.code, p.hdr)
			}
			id := ""
			for _, ch := range channels(3) {
				if ch.Name == "hook" {
					id = ch.ID
				}
			}
			expect("duplicate", e.post(tc.root, form("hook", hook.URL+"/x"), false), 422, "A channel with this name exists.")
			expect("rename onto another", e.post(tc.root+"/"+id, form("other", hook.URL+"/x"), false), 422, "A channel with this name exists.", `action="`+tc.root+"/"+id+`"`)
			expect("bad edit", e.post(tc.root+"/"+id, form("hook", "ftp://x"), false), 422, "vk-field--error")
			expect("no name", e.post(tc.root, form("", hook.URL+"/x"), false), 422, "vk-field--error")

			// the edit panel tests with the stored secret, then keeps it
			hits = 0
			expect("test the edit", e.post(tc.root+"/"+id, with(with(form("hook", hook.URL+"/x"), "headers", "***"), "action", "test"), true), 200, "Test sent.")
			if hits != 1 {
				t.Errorf("hits: %d", hits)
			}
			saved("toggle", e.post(tc.root+"/"+id+"/toggle", nil, false))
			saved("edit", e.post(tc.root+"/"+id, with(form("hook2", hook.URL+"/y"), "headers", "***"), false))
			for _, ch := range channels(3) {
				if ch.ID == id && (ch.Name != "hook2" || ch.Enabled || !strings.Contains(string(ch.Config), "abc") || !strings.Contains(string(ch.Config), "/y")) {
					t.Errorf("edited: %+v %s", ch, ch.Config)
				}
			}

			on := e.post(tc.root+"/"+id+"/toggle", nil, true)
			expect("toggle by htmx", on, 200, `aria-checked="true"`)
			swapped("toggle", on)
			sent := e.post(tc.root+"/"+id+"/test", nil, true)
			expect("test by htmx", sent, 200, "Test sent.")
			swapped("test", sent)
			expect("test the page", e.post(tc.root+"/"+id+"/test", nil, false), 200, "Test sent.", "<html")

			// a channel that is not there
			expect("edit panel", e.get(tc.root+"?edit=nope", false), 404)
			for _, path := range []string{"/nope", "/nope/delete", "/nope/test", "/nope/toggle"} {
				expect(path, e.post(tc.root+path, form("x", hook.URL), false), 404)
			}
			saved("delete", e.post(tc.root+"/"+id+"/delete", nil, false))
			channels(2)

			// a viewer reads a project's channels and changes none
			ctx := context.Background()
			admin := domain.Scope{InstanceAdmin: true, Role: domain.RoleOwner}
			viewer, _ := e.svc.CreateLocalUser(ctx, admin, "v", "v@example.com", "V", "correct horse", false)
			_ = e.svc.SetMembership(ctx, admin, viewer.ID, e.org.ID, domain.RoleViewer)
			rec := httptest.NewRecorder()
			p, err := e.authn.Login(rec, httptest.NewRequest("POST", "/login", nil), "v", "correct horse")
			if err != nil {
				t.Fatal(err)
			}
			e.cookie, e.csrf = rec.Result().Cookies()[0], p.CSRF()
			other := channels(2)[0].ID
			expect("viewer: panel", e.get(tc.root+"?add=1", false), 403)
			expect("viewer: create", e.post(tc.root, form("v", hook.URL), false), 403)
			expect("viewer: form test", e.post(tc.root, with(form("v", hook.URL), "action", "test"), false), 403)
			for _, path := range []string{"", "/delete", "/test", "/toggle"} {
				expect("viewer: "+path, e.post(tc.root+"/"+other+path, form("v", hook.URL), false), 403)
			}
			channels(2)
		})
	}
}
