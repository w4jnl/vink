package apply

import (
	"strings"
	"testing"
	"time"
)

func env(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
}

// TestExpandKeepsTextText: whatever a variable holds, a text field gets
// that text, in every way of writing the reference.
func TestExpandKeepsTextText(t *testing.T) {
	if data, err := Expand([]byte("a: 1 # kept\n"), nil); err != nil || string(data) != "a: 1 # kept\n" {
		t.Fatalf("no variables: %q %v", data, err)
	}
	for _, value := range []string{
		"tk_plain", "12345678", "0123", "1e5", "true", "null", "~", "", "2026-12-25", "a: b", "a #b", "- x", "{a: b}", "[x]",
		`quote " and ' and \ back`, "two\nlines", "*alias", "&anchor", "!tag", "%x", "@x", " spaced ", "${OTHER}", "é✓",
	} {
		for name, doc := range map[string]string{
			"flow":          "channels: [{name: n, kind: ntfy, token: ${T}}]",
			"block":         "channels:\n  - name: n\n    kind: ntfy\n    token: ${T}\n",
			"double quotes": "channels: [{name: n, kind: ntfy, token: \"${T}\"}]",
			"single quotes": "channels: [{name: n, kind: ntfy, token: '${T}'}]",
			"json":          `{"channels": [{"name": "n", "kind": "ntfy", "token": "${T}"}]}`,
			"block scalar":  "channels:\n  - name: n\n    kind: ntfy\n    token: |-\n      ${T}\n",
		} {
			if name == "json" {
				doc = `{"version": 1, ` + doc[1:]
			} else {
				doc = "version: 1\n" + doc
			}
			data, err := Expand([]byte(doc), env(map[string]string{"T": value}))
			if err != nil {
				t.Fatalf("%s, %q: %v", name, value, err)
			}
			f, err := Parse(data, true)
			if err != nil {
				t.Fatalf("%s, %q: %v\n%s", name, value, err, data)
			}
			if got := f.Channels[0].Config["token"]; got != value {
				t.Errorf("%s, %q: got %#v", name, value, got)
			}
		}
	}
}

// TestExpandTypedFields: a number, a boolean, a duration, a time and a
// status range from a variable read as they would written out.
func TestExpandTypedFields(t *testing.T) {
	doc := `version: ${V}
channels:
  - {name: "${N}", kind: gotify, url: "https://${HOST}/x", token: ${PORT}, priority: ${PRIO}, enabled: ${NO}}
  - {name: hook, kind: webhook, url: https://h.example, headers: {"${HK}": ${PORT}}}
maintenance:
  - {name: once, starts_at: ${FROM}, ends_at: ${TO}}
monitors:
  - {slug: db, name: ${PORT}, kind: tcp, interval: ${EVERY}, failure_threshold: ${PRIO}, tcp: {host: ${HOST}, port: ${PORT}}}
  - {slug: web, kind: http, tags: [${TAG}], http: {url: "https://${HOST}:${PORT}/", verify_tls: ${NO}, expect_status: [${ST}, ${RANGE}], expect_body: {jsonpath: {path: $.n, equals: ${PRIO}}}}}
status_pages:
  - {slug: home, title: ${PORT}, public: ${NO}, incidents: ${INC}}
`
	data, err := Expand([]byte(doc), env(map[string]string{
		"V": "1", "N": "007", "HOST": "db.lan", "PORT": "5432", "PRIO": "5", "NO": "false", "HK": "X-Num", "FROM": "2026-12-25T01:00:00Z", "TO": "2026-12-25 02:00:00",
		"EVERY": "90s", "TAG": "123", "ST": "200", "RANGE": "300-399", "INC": "30d",
	}))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(data, true)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	c, hook := f.Channels[0], f.Channels[1]
	if c.Name != "007" || c.Config["url"] != "https://db.lan/x" || c.Config["token"] != "5432" || c.Config["priority"] != float64(5) || c.Enabled == nil || *c.Enabled {
		t.Errorf("channel: %+v", c)
	}
	if h, _ := hook.Config["headers"].(map[string]any); h["X-Num"] != "5432" {
		t.Errorf("headers: %+v", hook.Config)
	}
	if w := f.Maintenance[0]; w.StartsAt == nil || w.EndsAt == nil || w.EndsAt.Sub(*w.StartsAt).Hours() != 1 {
		t.Errorf("maintenance: %+v", w)
	}
	db, web := f.Monitors[0], f.Monitors[1]
	if db.Name != "5432" || db.Interval.Std() != 90*time.Second || db.FailureThreshold != 5 || db.TCP.Port != 5432 || db.TCP.Host != "db.lan" {
		t.Errorf("tcp monitor: %+v %+v", db, db.TCP)
	}
	if web.Tags[0] != "123" || web.HTTP.URL != "https://db.lan:5432/" || web.HTTP.Verify() || len(web.HTTP.ExpectStatus) != 2 || web.HTTP.ExpectStatus[0].Lo != 200 || web.HTTP.ExpectStatus[1].Hi != 399 || web.HTTP.ExpectBody.JSONPath.Equals != float64(5) {
		t.Errorf("http monitor: %+v %+v", web, web.HTTP)
	}
	if pg := f.StatusPages[0]; pg.Title != "5432" || pg.Public == nil || *pg.Public || pg.Incidents != "30d" {
		t.Errorf("page: %+v", pg)
	}
}

func TestExpandOrgFileEscapeAndMistakes(t *testing.T) {
	org := "version: 1\norg: homelab # ${UNUSED}\nprojects:\n  - slug: prod\n    monitors:\n      - {slug: db, kind: tcp, tcp: {host: ${N}, port: ${N}}}\nchannels:\n  - {name: hook, kind: webhook, url: https://h.example, body_template: '$${N} is ${N}, $N {{.State}}', token: $${N}}\n"
	data, err := Expand([]byte(org), env(map[string]string{"N": "42"}))
	if err != nil {
		t.Fatal(err)
	}
	f, err := ParseOrg(data, true)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	if m := f.Projects[0].Monitors[0]; m.TCP.Host != "42" || m.TCP.Port != 42 {
		t.Errorf("monitor: %+v", m.TCP)
	}
	if c := f.Channels[0].Config; c["body_template"] != "${N} is 42, $N {{.State}}" || c["token"] != "${N}" {
		t.Errorf("escape: %+v", c)
	}
	for _, tc := range []struct{ doc, want string }{
		{"a: ${X}\nb: [${Y}, ${X}]\n", "environment variables not set: X, Y"},
		{"a: ${N}\nb: [\n", "parse: yaml: line"},
		{"version: 1\nmonitors: [{slug: db, kind: tcp, tcp: {host: h, port: ${WORD}}}]\n", ""},
	} {
		data, err := Expand([]byte(tc.doc), env(map[string]string{"N": "42", "WORD": "high"}))
		if tc.want == "" {
			// what does not fit the field is the schema's to refuse
			if err == nil {
				_, err = Parse(data, true)
			}
			tc.want = "/monitors/0/tcp/port"
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: want %q, got %v", tc.doc, tc.want, err)
		}
	}
}
