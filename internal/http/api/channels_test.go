package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/w4jnl/vink/internal/auth"
	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/notify"
)

// TestChannelHandlersPerLevel walks a project's and an org's channels
// through the same calls: the two answer alike, each at its own path.
func TestChannelHandlersPerLevel(t *testing.T) {
	status := 200
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
	defer ntfy.Close()
	for _, tc := range []struct{ name, base string }{
		{"project", Prefix + "/orgs/homelab/projects/prod/channels"},
		{"org", Prefix + "/orgs/homelab/channels"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			status = 200
			reg, err := notify.NewRegistry(notify.Options{AllowPrivateTargets: true})
			if err != nil {
				t.Fatal(err)
			}
			e.svc.SetNotifier(reg)
			user, err := e.svc.UserBySubject(ctx, "j")
			if err != nil {
				t.Fatal(err)
			}
			as := func(role domain.Role) {
				if err := e.svc.SetMembership(ctx, domain.Scope{InstanceAdmin: true, Role: domain.RoleOwner}, user.ID, e.org.ID, role); err != nil {
					t.Fatal(err)
				}
			}
			as(domain.RoleAdmin)
			call := func(method, path string, body any, want int) resp {
				t.Helper()
				r := e.do(method, tc.base+path, body, func(r *http.Request) {
					r.AddCookie(e.cookie)
					r.Header.Set(auth.CSRFHeader, e.csrf)
				})
				if r.code != want {
					t.Fatalf("%s %s: %d, want %d: %s", method, path, r.code, want, r.body)
				}
				return r
			}
			in := func(name, topic, token string) map[string]any {
				return map[string]any{"name": name, "kind": "ntfy", "config": map[string]any{"url": ntfy.URL, "topic": topic, "token": token}}
			}
			out := func(r resp) (ch ChannelOut, cfg map[string]any) {
				t.Helper()
				r.json(t, &ch)
				_ = json.Unmarshal(ch.Config, &cfg)
				return ch, cfg
			}

			var list page[ChannelOut]
			call("GET", "", nil, 200).json(t, &list)
			if list.Items == nil || len(list.Items) != 0 {
				t.Fatalf("empty list: %+v", list)
			}
			r := call("POST", "", in("phone", "vink", "tk_secret"), 201)
			ch, cfg := out(r)
			if r.hdr.Get("Location") != tc.base+"/"+ch.ID || ch.Name != "phone" || !ch.Enabled || cfg["token"] != "***" {
				t.Fatalf("created: %s %+v %v", r.hdr.Get("Location"), ch, cfg)
			}
			if got := call("GET", "/"+ch.ID, nil, 200); string(got.body) != string(r.body) {
				t.Errorf("get: %s\nwant %s", got.body, r.body)
			}
			call("GET", "", nil, 200).json(t, &list)
			if len(list.Items) != 1 || list.Items[0].ID != ch.ID {
				t.Fatalf("list: %+v", list)
			}
			upd := in("phone", "alerts", "***")
			upd["enabled"] = false
			if got, cfg := out(call("PUT", "/"+ch.ID, upd, 200)); got.ID != ch.ID || got.Enabled || cfg["topic"] != "alerts" || cfg["token"] != "***" {
				t.Errorf("updated: %+v %v", got, cfg)
			}

			call("POST", "", "{not json", 400)
			call("PUT", "/"+ch.ID, "{not json", 400)
			call("POST", "", in("phone", "x", "y"), 409)
			call("POST", "", map[string]any{"name": "bad", "kind": "carrier-pigeon", "config": map[string]any{}}, 422)
			call("PUT", "/"+ch.ID, map[string]any{"name": "", "kind": "ntfy", "config": map[string]any{}}, 422)

			if r := call("POST", "/"+ch.ID+"/test", nil, 200); string(r.body) != "{\"ok\":true}\n" {
				t.Errorf("test: %q", r.body)
			}
			status = 403
			if r := call("POST", "/"+ch.ID+"/test", nil, 502); !strings.HasPrefix(string(r.body), `{"error":"`) || !strings.HasSuffix(string(r.body), "\"ok\":false}\n") {
				t.Errorf("failed test: %q", r.body)
			}

			as(domain.RoleViewer)
			call("POST", "", in("other", "x", "y"), 403)
			call("PUT", "/"+ch.ID, upd, 403)
			call("DELETE", "/"+ch.ID, nil, 403)
			call("POST", "/"+ch.ID+"/test", nil, 403)
			as(domain.RoleAdmin)

			if r := call("DELETE", "/"+ch.ID, nil, 204); len(r.body) != 0 {
				t.Errorf("delete: %s", r.body)
			}
			call("GET", "/"+ch.ID, nil, 404)
			call("PUT", "/"+ch.ID, upd, 404)
			call("DELETE", "/"+ch.ID, nil, 404)
			call("POST", "/"+ch.ID+"/test", nil, 404)
		})
	}
}
