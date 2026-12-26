package http

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/w4jnl/vink/internal/auth"
	"github.com/w4jnl/vink/internal/config"
	"github.com/w4jnl/vink/internal/db/dbtest"
	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/engine"
	"github.com/w4jnl/vink/internal/http/api"
	"github.com/w4jnl/vink/internal/service"
)

// tenant is one org with one project, its keys, a session and some data.
type tenant struct {
	org, project        string
	rw, ro              string
	orgRW, orgRO        string
	cookie              *http.Cookie
	csrf                string
	monitor, obs, event string
	incident, channel   string
	route, key          string
	window              string
	page, orgPage       string
	agent               string
	orgChannel          string
	orgRoute            string
}

func TestCrossTenantIsolation(t *testing.T) {
	d := dbtest.Open(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := service.New(d, nil, quiet, service.DefaultConfig())
	cfg := config.Default()
	authn, err := auth.New(svc, cfg.Auth, cfg.Server.BaseURL, quiet)
	if err != nil {
		t.Fatal(err)
	}
	sched := engine.NewScheduler(svc, svc.Bus(), quiet, nil)
	h := Handler(Deps{Cfg: cfg, Svc: svc, Auth: authn, Log: quiet, Sched: sched}, true)
	ctx := context.Background()
	admin := domain.Scope{InstanceAdmin: true, Role: domain.RoleOwner}

	mk := func(name string) *tenant {
		org, _ := svc.CreateOrg(ctx, admin, name, name)
		project, _ := svc.CreateProject(ctx, admin, org.ID, "prod", "Prod", "UTC")
		sc := domain.Scope{OrgID: org.ID, ProjectID: project.ID, Role: domain.RoleAdmin, Actor: "seed"}
		tn := &tenant{org: name, project: "prod"}
		_, tn.rw, _ = svc.CreateAPIKey(ctx, sc, "rw", domain.AccessRW)
		_, tn.ro, _ = svc.CreateAPIKey(ctx, sc, "ro", domain.AccessRO)
		orgAdmin := domain.Scope{OrgID: org.ID, Role: domain.RoleAdmin, Actor: "seed"}
		_, tn.orgRW, _ = svc.CreateOrgAPIKey(ctx, orgAdmin, "org rw", domain.AccessRW)
		_, tn.orgRO, _ = svc.CreateOrgAPIKey(ctx, orgAdmin, "org ro", domain.AccessRO)
		user, _ := svc.CreateLocalUser(ctx, admin, name+"-user", "", "", "correct horse", false)
		_ = svc.SetMembership(ctx, admin, user.ID, org.ID, domain.RoleAdmin)
		rec := httptest.NewRecorder()
		p, err := authn.Login(rec, httptest.NewRequest("POST", "/login", nil), user.Subject, "correct horse")
		if err != nil {
			t.Fatal(err)
		}
		tn.cookie, tn.csrf = rec.Result().Cookies()[0], p.CSRF()
		m, _ := svc.CreateMonitor(ctx, sc, &domain.Monitor{Slug: name + "-job", Kind: domain.KindHeartbeat, Heartbeat: &domain.HeartbeatSpec{Schedule: domain.Schedule{Period: domain.MustDuration("1h")}}})
		tn.monitor = m.Slug
		tgt, _ := svc.ResolvePing(ctx, project.PingKey, m.Slug, "", false)
		obs, _, _ := svc.RecordPing(ctx, tgt, service.PingObservation{Signal: domain.SignalFail, Body: []byte("x")})
		tn.obs = obs.ID
		events, _ := svc.ListEvents(ctx, sc, m.Slug, 1)
		tn.event = events[0].ID
		incs, _ := svc.ListIncidents(ctx, sc, true, 0, time.Time{})
		tn.incident = incs[0].ID
		ch, _ := svc.CreateChannel(ctx, sc, &domain.Channel{Name: "hook", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"https://hooks.example.com/x"}`), Enabled: true})
		tn.channel = ch.ID
		routes, _ := svc.ListRoutes(ctx, sc)
		tn.route = routes[0].ID
		keys, _ := svc.ListAPIKeys(ctx, sc)
		tn.key = keys[0].ID
		later := time.Now().Add(time.Hour)
		win, err := svc.CreateMaintenance(ctx, sc, &domain.Maintenance{Name: name + " window", StartsAt: ptrTime(time.Now()), EndsAt: &later})
		if err != nil {
			t.Fatal(err)
		}
		tn.window = win.ID
		page, err := svc.CreateStatusPage(ctx, sc, &domain.StatusPage{Slug: name + "-status", Title: name + " status", Public: true}, "")
		if err != nil {
			t.Fatal(err)
		}
		tn.page = page.Slug
		agent, _, err := svc.CreateAgent(ctx, sc, name+"-probe", map[string]string{"site": name})
		if err != nil {
			t.Fatal(err)
		}
		tn.agent = agent.Name
		orgPage, err := svc.CreateOrgStatusPage(ctx, sc, &domain.StatusPage{Slug: name + "-everything", Title: name + " everything", Public: true}, "")
		if err != nil {
			t.Fatal(err)
		}
		tn.orgPage = orgPage.Slug
		orgCh, err := svc.CreateOrgChannel(ctx, sc, &domain.Channel{Name: "org hook", Kind: domain.ChannelWebhook, Config: json.RawMessage(`{"url":"https://hooks.example.com/org-` + name + `"}`), Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		tn.orgChannel = orgCh.ID
		orgRoute, err := svc.CreateOrgRoute(ctx, sc, &domain.Route{ChannelIDs: []string{orgCh.ID}, Projects: []string{project.ID}})
		if err != nil {
			t.Fatal(err)
		}
		tn.orgRoute = orgRoute.ID
		return tn
	}
	a, b := mk("alpha"), mk("beta")
	// an instance admin with a session, and rw and ro instance admin keys
	root, _ := svc.CreateLocalUser(ctx, admin, "root", "", "", "correct horse", true)
	rootSc := domain.Scope{UserID: root.ID, InstanceAdmin: true, Role: domain.RoleOwner, Actor: "user:root"}
	_, adminRW, err := svc.CreateAdminKey(ctx, rootSc, "admin rw", domain.AccessRW, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, adminRO, _ := svc.CreateAdminKey(ctx, rootSc, "admin ro", domain.AccessRO, 0)
	rootRec := httptest.NewRecorder()
	rootP, err := authn.Login(rootRec, httptest.NewRequest("POST", "/login", nil), "root", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	rootCookie, rootCSRF := rootRec.Result().Cookies()[0], rootP.CSRF()

	// a guest is admin of one project of alpha and has no role in the org
	alpha, _ := svc.OrgBySlug(ctx, "alpha")
	side, err := svc.CreateProject(ctx, admin, alpha.ID, "side", "Side", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	guest, _ := svc.CreateLocalUser(ctx, admin, "guest", "", "", "correct horse", false)
	if err := svc.SetProjectRole(ctx, domain.Scope{OrgID: alpha.ID, Role: domain.RoleAdmin, Actor: "seed"}, guest.ID, side.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	guestRec := httptest.NewRecorder()
	guestP, err := authn.Login(guestRec, httptest.NewRequest("POST", "/login", nil), "guest", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	asGuest := func(r *http.Request) {
		r.AddCookie(guestRec.Result().Cookies()[0])
		r.Header.Set(auth.CSRFHeader, guestP.CSRF())
	}

	// every route with a path parameter, filled with tenant A's ids
	fill := func(path string) string {
		r := strings.NewReplacer("{slug}", a.monitor, "{id}", "")
		out := r.Replace(path)
		switch {
		case strings.Contains(path, "/observations/{id}"):
			out = strings.Replace(path, "{slug}", a.monitor, 1)
			out = strings.Replace(out, "{id}", a.obs, 1)
		case strings.Contains(path, "/incidents/{id}"):
			out = strings.Replace(path, "{id}", a.incident, 1)
		case strings.Contains(path, "/channels/{id}"):
			out = strings.Replace(path, "{id}", a.channel, 1)
		case strings.Contains(path, "/routes/{id}"):
			out = strings.Replace(path, "{id}", a.route, 1)
		case strings.Contains(path, "/keys/{id}"):
			out = strings.Replace(path, "{id}", a.key, 1)
		case strings.Contains(path, "/maintenance/{id}"):
			out = strings.Replace(path, "{id}", a.window, 1)
		case strings.Contains(path, "/status-pages/{slug}"):
			out = strings.Replace(path, "{slug}", a.page, 1)
		}
		return out
	}
	spec := api.New(nil, nil, quiet)
	spec.Mount(http.NewServeMux())

	type caller struct {
		name     string
		apply    func(r *http.Request)
		path     func(p string) string
		ro       bool
		orgKey   bool
		adminKey bool
	}
	callers := []caller{
		{"rw key", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+b.rw) }, func(p string) string { return "/api/v1" + p }, false, false, false},
		{"ro key", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+b.ro) }, func(p string) string { return "/api/v1" + p }, true, false, false},
		{"org rw key", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+b.orgRW) }, func(p string) string { return "/api/v1" + p }, false, true, false},
		{"org ro key", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+b.orgRO) }, func(p string) string { return "/api/v1" + p }, true, true, false},
		{"session", func(r *http.Request) { r.AddCookie(b.cookie); r.Header.Set(auth.CSRFHeader, b.csrf) }, func(p string) string { return "/api/v1/orgs/beta/projects/prod" + p }, false, false, false},
		{"session via A's org path", func(r *http.Request) { r.AddCookie(b.cookie); r.Header.Set(auth.CSRFHeader, b.csrf) }, func(p string) string { return "/api/v1/orgs/alpha/projects/prod" + p }, false, false, false},
		{"project admin beside, via A's org path", asGuest, func(p string) string { return "/api/v1/orgs/alpha/projects/prod" + p }, false, false, false},
		{"admin key", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+adminRW) }, func(p string) string { return "/api/v1" + p }, false, false, true},
		{"admin key via A's project path", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+adminRW) }, func(p string) string { return "/api/v1/orgs/alpha/projects/prod" + p }, false, false, true},
	}
	checked := 0
	for _, route := range spec.Routes {
		method, path, _ := strings.Cut(route, " ")
		hasParam := strings.Contains(path, "{")
		for _, c := range callers {
			t.Run(c.name+" "+route, func(t *testing.T) {
				var body io.Reader
				if method == "POST" || method == "PUT" || method == "PATCH" {
					body = bytes.NewReader([]byte(`{}`))
				}
				req := httptest.NewRequest(method, c.path(fill(path)), body)
				if body != nil {
					req.Header.Set("Content-Type", "application/json")
				}
				c.apply(req)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				checked++
				viaAlpha := strings.Contains(c.name, "A's org")
				switch {
				case c.adminKey:
					// an instance admin key sees /me and nothing of any project
					want := 403
					if path == "/me" {
						want = 200
					}
					if rec.Code != want || (want == 200 && bytes.Contains(rec.Body.Bytes(), []byte(`"project"`))) {
						t.Fatalf("admin key on a project route: %d %s", rec.Code, rec.Body.String())
					}
				case c.orgKey:
					// an org key sees /me and nothing of any project
					want := 403
					if path == "/me" {
						want = 200
					}
					if rec.Code != want || (want == 200 && (bytes.Contains(rec.Body.Bytes(), []byte(a.monitor)) || bytes.Contains(rec.Body.Bytes(), []byte(`"project"`)))) {
						t.Fatalf("org key on a project route: %d %s", rec.Code, rec.Body.String())
					}
				case c.ro && method != "GET":
					if rec.Code != 403 {
						t.Fatalf("ro key write: %d %s", rec.Code, rec.Body.String())
					}
				case viaAlpha:
					// B has no role in alpha: everything is 404, even /me
					if rec.Code != 404 {
						t.Fatalf("foreign org path: %d %s", rec.Code, rec.Body.String())
					}
				case hasParam:
					if rec.Code != 404 {
						t.Fatalf("A's resource through B: %d %s", rec.Code, rec.Body.String())
					}
				case method == "GET":
					// lists and summaries must not show A's data
					if rec.Code != 200 && rec.Code != 403 {
						t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
					}
					if bytes.Contains(rec.Body.Bytes(), []byte(a.monitor+`"`)) && bytes.Contains(rec.Body.Bytes(), []byte(`"alpha"`)) {
						t.Fatalf("list leaks A: %s", rec.Body.String())
					}
					for _, id := range []string{a.obs, a.event, a.incident, a.channel, a.route, a.key} {
						if bytes.Contains(rec.Body.Bytes(), []byte(id)) {
							t.Fatalf("list leaks A id %s: %s", id, rec.Body.String())
						}
					}
				}
			})
		}
	}
	// the guest's project answers, and the org's own routes do not exist for them
	guestGets := func(method, path string) int {
		req := httptest.NewRequest(method, "/api/v1/orgs/alpha"+path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		asGuest(req)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := guestGets("GET", "/projects/side/monitors"); code != 200 {
		t.Fatalf("the guest's own project: %d", code)
	}
	for _, route := range append(append([]string{}, spec.OrgRoutes...), spec.OrgReadRoutes...) {
		method, path, _ := strings.Cut(route, " ")
		if code := guestGets(method, fill(path)); code != 404 {
			t.Errorf("guest on org route %s: %d", route, code)
		}
		checked++
	}
	if checked < 100 {
		t.Fatalf("only %d cross-tenant checks ran", checked)
	}

	// org-level routes: B's session sees nothing of alpha, keys are refused
	for _, route := range spec.OrgRoutes {
		method, path, _ := strings.Cut(route, " ")
		filled := strings.NewReplacer("{name}", a.agent, "{slug}", a.orgPage).Replace(path)
		switch {
		case strings.HasPrefix(path, "/channels/{id}"):
			filled = strings.Replace(path, "{id}", a.orgChannel, 1)
		case strings.HasPrefix(path, "/routes/{id}"):
			filled = strings.Replace(path, "{id}", a.orgRoute, 1)
		}
		for _, c := range []struct {
			name   string
			prefix string
			key    string
			want   int
		}{
			{"own org, A's agent", "/api/v1/orgs/beta", "", 404},
			{"A's org", "/api/v1/orgs/alpha", "", 404},
			{"rw key", "/api/v1/orgs/beta", b.rw, 403},
			{"ro key", "/api/v1/orgs/alpha", b.ro, 403},
			{"org rw key, own org", "/api/v1/orgs/beta", b.orgRW, 403},
			{"org rw key, A's org", "/api/v1/orgs/alpha", b.orgRW, 404},
			{"admin key", "/api/v1/orgs/alpha", adminRW, 403},
		} {
			t.Run(c.name+" "+route, func(t *testing.T) {
				var body io.Reader
				if method == "POST" || method == "PUT" {
					body = bytes.NewReader([]byte(`{}`))
				}
				req := httptest.NewRequest(method, c.prefix+filled, body)
				if body != nil {
					req.Header.Set("Content-Type", "application/json")
				}
				if c.key != "" {
					req.Header.Set("Authorization", "Bearer "+c.key)
				} else {
					req.AddCookie(b.cookie)
					req.Header.Set(auth.CSRFHeader, b.csrf)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				ownOrg := c.prefix == "/api/v1/orgs/beta"
				keyRoute := path == "/apply" || path == "/export" // the two routes an org key may call
				if !strings.Contains(path, "{") && ownOrg && (c.want == 404 || (keyRoute && c.key == b.orgRW)) {
					// a list, create, export or apply in B's own org: never
					// A's agent, A's monitor, A's org page or A's org
					leak := bytes.Contains(rec.Body.Bytes(), []byte(a.agent)) || bytes.Contains(rec.Body.Bytes(), []byte(a.monitor)) || bytes.Contains(rec.Body.Bytes(), []byte(a.orgPage)) || bytes.Contains(rec.Body.Bytes(), []byte("org: alpha")) ||
						bytes.Contains(rec.Body.Bytes(), []byte(a.orgChannel)) || bytes.Contains(rec.Body.Bytes(), []byte(a.orgRoute)) || bytes.Contains(rec.Body.Bytes(), []byte("hooks.example.com/org-alpha"))
					if rec.Code == 404 || rec.Code == 403 || leak {
						t.Fatalf("own org %s: %d %s", route, rec.Code, rec.Body.String())
					}
					return
				}
				if rec.Code != c.want {
					t.Fatalf("%s: %d %s", route, rec.Code, rec.Body.String())
				}
			})
		}
	}

	// reads across an org's projects: B's session and B's org keys read
	// beta and never alpha; project and admin keys are refused
	readChecked := 0
	for _, route := range spec.OrgReadRoutes {
		_, path, _ := strings.Cut(route, " ")
		for _, c := range []struct {
			name string
			org  string
			key  string
			want int
		}{
			{"own org, session", "beta", "", 200},
			{"own org, org rw key", "beta", b.orgRW, 200},
			{"own org, org ro key", "beta", b.orgRO, 200},
			{"A's org, session", "alpha", "", 404},
			{"A's org, org rw key", "alpha", b.orgRW, 404},
			{"A's org, org ro key", "alpha", b.orgRO, 404},
			{"own org, project key", "beta", b.rw, 403},
			{"A's org, project key", "alpha", b.ro, 403},
			{"admin key", "alpha", adminRW, 403},
		} {
			t.Run(c.name+" "+route, func(t *testing.T) {
				req := httptest.NewRequest("GET", "/api/v1/orgs/"+c.org+path, nil)
				if c.key != "" {
					req.Header.Set("Authorization", "Bearer "+c.key)
				} else {
					req.AddCookie(b.cookie)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				readChecked++
				if rec.Code != c.want {
					t.Fatalf("%d %s", rec.Code, rec.Body.String())
				}
				for _, leak := range []string{a.monitor, a.incident, a.page, a.orgPage, `"alpha"`} {
					if bytes.Contains(rec.Body.Bytes(), []byte(leak)) {
						t.Fatalf("leaks A's %s: %s", leak, rec.Body.String())
					}
				}
				if c.want == 200 && path != "/pages" && !bytes.Contains(rec.Body.Bytes(), []byte(`"beta"`)) {
					t.Fatalf("B's own org is missing: %s", rec.Body.String())
				}
			})
		}
	}
	if readChecked < 27 {
		t.Fatalf("only %d org read checks ran", readChecked)
	}

	// pings: A's key cannot reach B's monitor slug in B's project
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/ping/"+pingKey(t, svc, "alpha")+"/alpha-job", nil))
	if rec.Code != 200 {
		t.Fatalf("own ping: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/ping/"+pingKey(t, svc, "beta")+"/alpha-job", nil))
	if rec.Code != 404 {
		t.Fatalf("B's key on A's slug must be 404: %d", rec.Code)
	}
	// UI: B's session cannot open A's project pages
	for _, p := range []string{"/o/alpha/p/prod", "/o/alpha/p/prod/m/alpha-job", "/o/alpha/p/prod/incidents", "/o/alpha/p/prod/settings/keys"} {
		req := httptest.NewRequest("GET", p, nil)
		req.AddCookie(b.cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 404 {
			t.Errorf("UI %s via B: %d", p, rec.Code)
		}
	}
	// and B's own pages work
	req := httptest.NewRequest("GET", "/o/beta/p/prod/m/beta-job", nil)
	req.AddCookie(b.cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("own UI page: %d", rec.Code)
	}

	// instance admin routes, last: an allowed write may change things.
	// Path values name nothing, so an allowed call ends in 404 or 422.
	adminFill := strings.NewReplacer("{org}", "no-such-org", "{id}", "no-such-id", "{user}", "no-such-user", "{name}", "no-such-agent")
	adminChecked := 0
	for _, route := range spec.AdminRoutes {
		method, path, _ := strings.Cut(route, " ")
		for _, c := range []struct {
			name    string
			key     string
			cookie  *http.Cookie
			csrf    string
			allowed bool
		}{
			{"anonymous", "", nil, "", false},
			{"project rw key", b.rw, nil, "", false},
			{"org rw key", b.orgRW, nil, "", false},
			{"org admin session", "", b.cookie, b.csrf, false},
			{"admin rw key", adminRW, nil, "", true},
			{"admin ro key", adminRO, nil, "", method == "GET"},
			{"instance admin session", "", rootCookie, rootCSRF, true},
		} {
			t.Run("admin "+c.name+" "+route, func(t *testing.T) {
				var body io.Reader
				if method == "POST" || method == "PUT" || method == "PATCH" {
					body = bytes.NewReader([]byte(`{}`))
				}
				req := httptest.NewRequest(method, "/api/v1/admin"+adminFill.Replace(path), body)
				if body != nil {
					req.Header.Set("Content-Type", "application/json")
				}
				if c.key != "" {
					req.Header.Set("Authorization", "Bearer "+c.key)
				}
				if c.cookie != nil {
					req.AddCookie(c.cookie)
					req.Header.Set(auth.CSRFHeader, c.csrf)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				adminChecked++
				switch {
				case c.name == "anonymous":
					if rec.Code != 401 {
						t.Fatalf("%d %s", rec.Code, rec.Body.String())
					}
				case !c.allowed:
					if rec.Code != 403 {
						t.Fatalf("%d %s", rec.Code, rec.Body.String())
					}
				default:
					if rec.Code == 401 || rec.Code == 403 || rec.Code >= 500 {
						t.Fatalf("refused: %d %s", rec.Code, rec.Body.String())
					}
				}
			})
		}
	}
	if adminChecked < 14 {
		t.Fatalf("only %d admin route checks ran", adminChecked)
	}
}

func pingKey(t *testing.T, svc *service.Service, orgSlug string) string {
	t.Helper()
	org, err := svc.OrgBySlug(context.Background(), orgSlug)
	if err != nil {
		t.Fatal(err)
	}
	p, err := svc.ProjectBySlug(context.Background(), org.ID, "prod")
	if err != nil {
		t.Fatal(err)
	}
	return p.PingKey
}

func ptrTime(t time.Time) *time.Time { return &t }
