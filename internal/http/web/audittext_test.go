package web

import (
	"testing"
	"time"

	"github.com/w4jnl/vink/internal/service"
)

// TestAuditText holds the sentence of every action the audit log knows.
func TestAuditText(t *testing.T) {
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	type d = map[string]any
	for _, tc := range []struct {
		action, target string
		detail         d
		want           string
	}{
		{"monitor.create", "a<b", nil, "created monitor <code>a&lt;b</code>"},
		{"monitor.update", "api", nil, "changed monitor <code>api</code>"},
		{"monitor.update", "api", d{"fields": []any{"grace", "<tags>"}}, "changed monitor <code>api</code>: grace, &lt;tags&gt;"},
		{"monitor.delete", "api", nil, "deleted monitor <code>api</code>"},
		{"monitor.pause", "api", nil, "paused <code>api</code>"},
		{"monitor.resume", "api", nil, "resumed <code>api</code>"},
		{"monitor.check", "api", nil, "ran a check on <code>api</code>"},
		{"channel.create", "hook", nil, "created channel <code>hook</code>"},
		{"channel.update", "hook", d{"fields": []any{"enabled"}}, "changed channel <code>hook</code>: enabled"},
		{"channel.delete", "hook", nil, "deleted channel <code>hook</code>"},
		{"route.create", "* → hook", nil, "created route <code>* → hook</code>"},
		{"route.update", "r", nil, "changed route <code>r</code>"},
		{"route.delete", "r", nil, "deleted route <code>r</code>"},
		{"page.create", "home", nil, "created status page <code>home</code>"},
		{"page.update", "home", nil, "changed status page <code>home</code>"},
		{"page.delete", "home", nil, "deleted status page <code>home</code>"},
		{"maintenance.create", "patching", nil, "scheduled maintenance <code>patching</code>"},
		{"maintenance.update", "patching", d{"fields": []any{"to"}}, "changed maintenance <code>patching</code>: to"},
		{"maintenance.delete", "patching", nil, "deleted maintenance <code>patching</code>"},
		{"maintenance.end", "patching", nil, "ended maintenance <code>patching</code> early"},
		{"project.create", "prod", nil, "created project <code>prod</code>"},
		{"project.update", "prod", nil, "changed project <code>prod</code>"},
		{"project.delete", "prod", nil, "deleted project <code>prod</code>"},
		{"org.create", "acme", nil, "created org <code>acme</code>"},
		{"org.update", "acme", nil, "changed org <code>acme</code>"},
		{"org.delete", "acme", nil, "deleted org <code>acme</code>"},
		{"org.transfer", "j&d", nil, "transferred ownership to j&amp;d"},
		{"agent.create", "lab", nil, "added agent <code>lab</code>"},
		{"agent.update", "lab", nil, "changed agent <code>lab</code>"},
		{"agent.delete", "lab", nil, "deleted agent <code>lab</code>"},
		{"agent.labels", "lab", nil, "changed the labels of agent <code>lab</code>"},
		{"agent.revoke", "lab", nil, "revoked agent <code>lab</code>"},
		{"apply", "vink.yaml", nil, "applied vink.yaml: nothing changed"},
		{"apply", "org file", d{"project_created": true, "created": 2.0, "updated": 1.0, "recreated": 3.0, "deleted": 4.0, "unchanged": 9.0}, "applied org file: project created, 2 created, 1 updated, 3 recreated, 4 deleted"},
		{"pingkey.rotate", "prod", nil, "rotated the ping key of <code>prod</code>"},
		{"pingkey.rotate", "prod", d{"old_key_until": "2026-10-06T12:00:00Z"}, "rotated the ping key of <code>prod</code>; the old one works until in 24 h"},
		{"key.create", "ci", nil, "created API key <code>ci</code>"},
		{"key.create", "ci", d{"access": "rw"}, "created API key <code>ci</code> (rw)"},
		{"key.revoke", "ci", nil, "revoked API key <code>ci</code>"},
		{"orgkey.create", "ci", nil, "created org key <code>ci</code>"},
		{"orgkey.create", "ci", d{"access": "ro"}, "created org key <code>ci</code> (ro)"},
		{"orgkey.revoke", "ci", nil, "revoked org key <code>ci</code>"},
		{"adminkey.create", "ci", nil, "created admin key <code>ci</code>"},
		{"adminkey.create", "ci", d{"access": "ro"}, "created admin key <code>ci</code> (ro)"},
		{"auth.roles", "auth.oidc", d{"to": "vink", "memberships": 1.0}, "set the roles of <code>auth.oidc</code> in vink from now on; 1 role from groups became ordinary ones"},
		{"auth.roles", "auth.oidc", d{"to": "groups", "memberships_set_in_vink": 2.0}, "let the groups of <code>auth.oidc</code> decide roles again; 2 roles set in vink stay and override them"},
		{"member.role", "anna", d{"to": "viewer"}, "added anna as viewer"},
		{"member.role", "anna", d{"from": "viewer", "to": "admin"}, "changed the role of anna: viewer → admin"},
		{"member.role", "anna", d{"to": "viewer", "project": "shop"}, "added anna as viewer in project shop"},
		{"member.role", "anna", d{"from": "viewer", "to": "admin", "project": "shop"}, "changed the role of anna in project shop: viewer → admin"},
		{"member.remove", "anna", nil, "removed anna"},
		{"member.remove", "anna", d{"project": "shop"}, "removed anna from project shop"},
		{"invite.create", "Lisa", d{"role": "member", "project": "shop"}, "invited Lisa as member in project shop"},
		{"invite.accept", "Lisa", d{"subject": "lisa", "role": "member", "project": "shop"}, "joined as lisa (member in project shop) through the invite for Lisa"},
		{"invite.create", "x@example.com", d{"role": "member"}, "invited x@example.com as member"},
		{"invite.accept", "x@example.com", d{"subject": "x", "role": "member"}, "joined as x (member) through the invite for x@example.com"},
		{"invite.revoke", "x@example.com", nil, "revoked the invite for x@example.com"},
		{"incident.ack", "api", nil, "acked the incident on <code>api</code>"},
		{"incident.note", "api", d{"note": "disk <full>"}, "wrote a note on the incident on <code>api</code>: disk &lt;full&gt;"},
		{"incident.note", "api", nil, "cleared the note on the incident on <code>api</code>"},
		{"user.create", "x", nil, "created the account x"},
		{"user.create", "x", d{"invite": "x@example.com"}, "created the account x from an invite"},
		{"user.password", "x", nil, "changed the password of x"},
		{"user.password", "x", d{"via_link": true}, "set a new password through a reset link"},
		{"user.instance_admin", "x", d{"admin": true}, "made x instance admin"},
		{"user.instance_admin", "x", d{"admin": true, "source": "groups"}, "made x instance admin, by the provider’s groups"},
		{"user.disable", "x", nil, "disabled the account x"},
		{"user.enable", "x", nil, "enabled the account x"},
		{"user.totp_reset", "x", nil, "reset two-factor for x"},
		{"user.reset_link", "x", nil, "made a reset link for x"},
		{"user.signin", "x", d{"method": "password"}, "signed in with a password"},
		{"user.signin", "x", d{"method": "recovery", "left": 7.0}, "signed in with a recovery code; 7 left"},
		{"user.signin", "x", nil, "signed in "},
		{"user.source", "x", d{"from": "proxy", "to": "oidc"}, "moved the account x from proxy to oidc"},
		{"user.totp_on", "x", nil, "turned on two-factor sign-in"},
		{"user.totp_off", "x", nil, "turned off two-factor sign-in"},
		{"user.recovery_codes", "x", nil, "made a new set of recovery codes"},
		{"user.profile", "x", nil, "changed the account x"},
		{"user.profile", "x", d{"fields": []any{"name", "email"}}, "changed name, email of the account x"},
		{"user.signin_failed", "x", d{"method": "totp"}, "failed to sign in as x with a code"},
		{"user.signout", "x", nil, "signed out"},
		{"user.signout", "x", d{"others": 1.0}, "signed out 1 other session"},
		{"user.signout", "x", d{"others": 2.0}, "signed out 2 other sessions"},
		// what no sentence knows
		{"monitor.teleport", "api", nil, "monitor teleport <code>api</code>"},
		{"some.new_thing", "x<y", nil, "some new_thing <code>x&lt;y</code>"},
	} {
		if got := string(auditText(service.AuditEntry{Source: "audit", Action: tc.action, Target: tc.target, Detail: tc.detail}, now)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.action, got, tc.want)
		}
	}
	for _, tc := range []struct {
		action string
		detail d
		want   string
	}{
		{"state.down", nil, "<code>api</code> went down"},
		{"state.down", d{"reason": "a<b"}, "<code>api</code> went down: a&lt;b"},
		{"state.up", d{"from": "new", "reason": "x"}, "<code>api</code> is up"},
		{"state.up", d{"from": "down", "after_ms": 240000.0}, "<code>api</code> is up again after 4 min"},
		{"state.up", d{"from": "down"}, "<code>api</code> is up again"},
		{"state.late", d{"reason": "no ping"}, "<code>api</code> is late: no ping"},
		{"state.paused", d{"reason": "x"}, "<code>api</code> was paused"},
		{"state.new", d{"reason": "x"}, "<code>api</code> was reset"},
		{"state.odd", d{"reason": "x"}, "<code>api</code> went odd: x"},
	} {
		if got := string(auditText(service.AuditEntry{Source: "event", Action: tc.action, Target: "api", Detail: tc.detail}, now)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.action, got, tc.want)
		}
	}
}
