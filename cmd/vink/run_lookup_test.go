package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/w4jnl/vink/internal/cli"
	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/service"
)

// TestRunStartsTheCommandWithoutVink: when the ping key has to be looked
// up and vink is away or failing, vink run warns, runs the command and
// exits with its code. A mistake still stops it before the command.
func TestRunStartsTheCommandWithoutVink(t *testing.T) {
	e := newCLIEnv(t)
	answers := func(status int, body string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	const away = "http://127.0.0.1:1"
	for _, tc := range []struct {
		name    string
		server  string
		key     string
		context string // --context
		config  string // the contexts file
		runs    bool
		want    string // on stderr
	}{
		{name: "unreachable, from the environment", server: away, key: "vk_x", runs: true, want: "refused"},
		{name: "unreachable, a context that never pinged", config: "current = 'c'\n[contexts.c]\nserver = '" + away + "'\nkey = 'vk_x'\n", runs: true, want: "refused"},
		{name: "a server error", server: answers(500, `{"title":"Internal error","status":500}`), key: "vk_x", runs: true, want: "Internal error"},
		{name: "a proxy's error page", server: answers(502, "<html>"), key: "vk_x", runs: true, want: "502 Bad Gateway"},
		{name: "a login page instead of the API", server: answers(200, "<html>"), key: "vk_x", runs: true, want: "decode response"},
		{name: "rate limited", server: answers(429, `{"title":"Too many requests","status":429}`), key: "vk_x", runs: true, want: "Too many requests"},
		{name: "a refused key", server: e.srv.URL, key: "vk_not_a_key", want: "Authentication required"},
		{name: "a read-only key", server: e.srv.URL, key: e.roKey, want: "cannot see the ping key"},
		{name: "an unknown context", server: away, key: "vk_x", context: "nope", want: `no context named "nope"`},
		{name: "no context at all", want: "no context"},
		{name: "a broken contexts file", config: "current = ", want: "parse"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("VINK_SERVER", tc.server)
			t.Setenv("VINK_KEY", tc.key)
			_ = os.Remove(cli.ConfigPath())
			if tc.config != "" {
				if err := os.WriteFile(cli.ConfigPath(), []byte(tc.config), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, errs, code := e.run("", "run", "job", "--context", tc.context, "--", "sh", "-c", "echo ran; exit 7")
			if !strings.Contains(errs, tc.want) {
				t.Errorf("stderr %q lacks %q", errs, tc.want)
			}
			if tc.runs && (code != 7 || out != "ran\n" || !strings.Contains(errs, "warning: start ping failed")) {
				t.Fatalf("the command must run: %d %q %q", code, out, errs)
			}
			if !tc.runs && (code != 1 || out != "") {
				t.Fatalf("the command must not run: %d %q %q", code, out, errs)
			}
		})
	}
}

// TestRunFinishesWhenVinkIsBack: vink was away for the start; the finish
// looks the ping key up again and is recorded.
func TestRunFinishesWhenVinkIsBack(t *testing.T) {
	e := newCLIEnv(t)
	e.monitor("job")
	real := e.srv.Config.Handler
	var asked atomic.Int32
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		real.ServeHTTP(w, r)
	}))
	defer front.Close()
	t.Setenv("VINK_SERVER", front.URL)
	if _, errs, code := e.run("", "run", "job", "--", "sh", "-c", "echo done; exit 4"); code != 4 || !strings.Contains(errs, "start ping failed") || strings.Contains(errs, "finish") {
		t.Fatalf("run: %d %q", code, errs)
	}
	obs, _ := e.svc.ListObservations(context.Background(), e.scope, "job", service.HistoryPage{Limit: 10})
	if len(obs) != 1 || obs[0].ExitCode == nil || *obs[0].ExitCode != 4 || !obs[0].HasBody {
		t.Fatalf("observations: %+v", obs)
	}
}

// TestPingRefreshesARotatedKey: a cached ping key the server no longer
// knows is looked up again once, by ping and by run, and kept.
func TestPingRefreshesARotatedKey(t *testing.T) {
	e := newCLIEnv(t)
	e.monitor("job")
	t.Setenv("VINK_SERVER", "")
	t.Setenv("VINK_KEY", "")
	if _, errs, code := e.run("", "ctx", "add", "home", "--server", e.srv.URL, "--key", e.rwKey); code != 0 {
		t.Fatal(errs)
	}
	stale := func() {
		t.Helper()
		cfg, err := cli.LoadConfig(cli.ConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		c := cfg.Contexts["home"]
		c.PingBase, c.PingKey = e.srv.URL+"/ping/", "rotatedaway"
		cfg.Contexts["home"] = c
		if err := cfg.Save(); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args  []string
		pings int
	}{
		{[]string{"ping", "job"}, 1},
		{[]string{"run", "job", "--", "true"}, 2},
	} {
		stale()
		before, _ := e.svc.ListObservations(context.Background(), e.scope, "job", service.HistoryPage{Limit: 100})
		if _, errs, code := e.run("", tc.args...); code != 0 || errs != "" {
			t.Fatalf("%v: %d %q", tc.args, code, errs)
		}
		obs, _ := e.svc.ListObservations(context.Background(), e.scope, "job", service.HistoryPage{Limit: 100})
		if len(obs)-len(before) != tc.pings {
			t.Fatalf("%v: %d pings, want %d", tc.args, len(obs)-len(before), tc.pings)
		}
		if tc.pings == 2 && (obs[0].Signal != domain.SignalExit || obs[0].DurationMs == nil) {
			t.Errorf("start and finish are not one run: %+v", obs[0])
		}
		if cfg, _ := cli.LoadConfig(cli.ConfigPath()); cfg.Contexts["home"].PingKey != e.project.PingKey {
			t.Errorf("%v: the new key was not kept", tc.args)
		}
	}
	// a slug nobody knows is still a 404 with a good key
	if _, errs, code := e.run("", "ping", "nope"); code != 1 || !strings.Contains(errs, "404") {
		t.Fatalf("unknown slug: %d %q", code, errs)
	}
}
