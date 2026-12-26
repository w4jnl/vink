// Package auth turns requests into principals and scopes. Three inputs
// feed one shape: trusted-proxy identity headers, the local session
// cookie, and project-scoped API keys. Handlers read the Scope from the
// context and never look at credentials themselves.
package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/w4jnl/vink/internal/config"
	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/http/middleware"
	"github.com/w4jnl/vink/internal/outbound"
	"github.com/w4jnl/vink/internal/ratelimit"
	"github.com/w4jnl/vink/internal/service"
)

// CookieName is the local session cookie.
const CookieName = "vink_session"

// CSRFHeader carries the double-submit token on htmx and fetch requests;
// CSRFField carries it in plain forms.
const (
	CSRFHeader = "X-CSRF-Token"
	CSRFField  = "_csrf"
	// ChallengeCookie carries the sign-in challenge between the password
	// and the code step.
	ChallengeCookie = "vink_login"
)

// Principal is an authenticated person.
type Principal struct {
	User          domain.User
	InstanceAdmin bool
	Memberships   []domain.Membership
	// Projects are roles in single projects, beside the orgs'.
	Projects []domain.ProjectMembership
	// Session is set for local sessions; proxy identities have none.
	Session *service.Session
	// Source is "session" or "proxy".
	Source string
	// Groups are the raw proxy groups, for the no-access page.
	Groups []string
}

// RoleIn returns the principal's role in an org. Instance admins are
// owners everywhere.
func (p *Principal) RoleIn(orgID string) (domain.Role, bool) {
	if p.InstanceAdmin {
		return domain.RoleOwner, true
	}
	for _, m := range p.Memberships {
		if m.OrgID == orgID {
			return m.Role, true
		}
	}
	return "", false
}

// RoleInProject returns the principal's role in a project: the higher of
// the org's and the project's own. projectRole says the project's is the
// higher one, so it gives nothing in the org.
func (p *Principal) RoleInProject(project *domain.Project) (role domain.Role, projectRole, ok bool) {
	role, ok = p.RoleIn(project.OrgID)
	for _, m := range p.Projects {
		if m.ProjectID == project.ID && m.Role.Level() > role.Level() {
			return m.Role, true, true
		}
	}
	return role, false, ok
}

// loadRoles reads the person's roles in orgs and in single projects.
func (a *Authenticator) loadRoles(ctx context.Context, p *Principal) (*Principal, error) {
	var err error
	if p.Memberships, err = a.svc.MembershipsForUser(ctx, p.User.ID); err != nil {
		return nil, err
	}
	if p.Projects, err = a.svc.ProjectMembershipsForUser(ctx, p.User.ID); err != nil {
		return nil, err
	}
	return p, nil
}

// CSRF returns the session's token, or "" for proxy identities.
func (p *Principal) CSRF() string {
	if p.Session == nil {
		return ""
	}
	return p.Session.CSRF
}

// Authenticator resolves identities.
type Authenticator struct {
	svc        *service.Service
	cfg        config.Auth
	log        *slog.Logger
	secure     bool
	cookiePath string
	trusted    []*net.IPNet
	groupRe    *regexp.Regexp
	loginIP    *ratelimit.Limiter
	loginUser  *ratelimit.Limiter
	codeIP     *ratelimit.Limiter
	sameOrigin *http.CrossOriginProtection
	now        func() time.Time
	baseURL    string
	// proxyRules and oidcRules map each provider's groups to roles.
	proxyRules groupRules
	oidcRules  groupRules
	// proxyAdmins and oidcAdmins are auth.<provider>.instance_admins,
	// normalised.
	proxyAdmins map[string]bool
	oidcAdmins  map[string]bool
	// adminNets is auth.admin_keys.allowed_cidrs; empty accepts admin
	// keys from anywhere.
	adminNets  []*net.IPNet
	outbound   *outbound.Env
	oidcMu     sync.Mutex
	oidc       *oidcState
	usedStates map[string]time.Time
}

// New builds an authenticator. baseURL decides whether cookies are Secure.
func New(svc *service.Service, cfg config.Auth, baseURL string, log *slog.Logger) (*Authenticator, error) {
	a := &Authenticator{
		svc: svc, cfg: cfg, log: log, baseURL: baseURL,
		loginIP: ratelimit.New(10, 10), loginUser: ratelimit.New(5, 5), codeIP: ratelimit.New(10, 10),
		sameOrigin: http.NewCrossOriginProtection(),
		now:        func() time.Time { return time.Now().UTC() },
	}
	if u, err := url.Parse(baseURL); err == nil {
		// a proxy may rewrite Host, so the public address is named here
		if u.Scheme != "" && u.Host != "" {
			if err := a.sameOrigin.AddTrustedOrigin(u.Scheme + "://" + u.Host); err != nil {
				return nil, fmt.Errorf("server.base_url: %w", err)
			}
		}
		a.secure = u.Scheme == "https"
		// cookies are scoped to the path vink is served under
		if p := strings.TrimRight(u.Path, "/"); p != "" {
			a.cookiePath = p
		}
	}
	if a.cookiePath == "" {
		a.cookiePath = "/"
	}
	for _, c := range cfg.Proxy.TrustedCIDRs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			return nil, err
		}
		a.trusted = append(a.trusted, n)
	}
	for _, c := range cfg.AdminKeys.AllowedCIDRs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			return nil, fmt.Errorf("auth.admin_keys.allowed_cidrs: %w", err)
		}
		a.adminNets = append(a.adminNets, n)
	}
	if cfg.Proxy.Enabled {
		re, err := regexp.Compile(cfg.Proxy.GroupPattern)
		if err != nil {
			return nil, err
		}
		a.groupRe = re
		a.proxyRules = groupRules{re: re, adminGroup: cfg.Proxy.InstanceAdminGroup, groupMap: cfg.Proxy.GroupMap, defaultOrg: cfg.Proxy.DefaultOrg}
		a.proxyAdmins = adminSet(cfg.Proxy.InstanceAdmins, cfg.Proxy.StripRealm, cfg.Proxy.Lowercase)
	}
	// a logout URL without a return address strands people at the provider
	for _, l := range []struct{ key, url string }{{"auth.proxy.logout_url", cfg.Proxy.LogoutURL}, {"auth.oidc.logout_url", cfg.OIDC.LogoutURL}} {
		if l.url != "" && !strings.Contains(l.url, "?") {
			log.Warn("logout url has no return parameter; people stay on the provider's page after signing in again", "key", l.key, "url", l.url, "hint", "Authelia and oauth2-proxy take ?rd="+baseURL+", Keycloak ?post_logout_redirect_uri="+baseURL+"&client_id=...")
		}
	}
	if cfg.OIDC.Enabled {
		re, err := regexp.Compile(cfg.OIDC.GroupPattern)
		if err != nil {
			return nil, fmt.Errorf("auth.oidc.group_pattern: %w", err)
		}
		a.oidcRules = groupRules{re: re, adminGroup: cfg.OIDC.InstanceAdminGroup, groupMap: cfg.OIDC.GroupMap, defaultOrg: cfg.OIDC.DefaultOrg}
		a.oidcAdmins = adminSet(cfg.OIDC.InstanceAdmins, cfg.OIDC.StripRealm, cfg.OIDC.Lowercase)
	}
	return a, nil
}

// ErrNeedsCode says the password matched and the code step comes next;
// the challenge cookie is set.
var ErrNeedsCode = errors.New("two-factor code needed")

// TOTPRequired reports whether every local account must have two-factor.
func (a *Authenticator) TOTPRequired() bool { return a.cfg.Local.TOTP == "required" }

// NeedsTOTPSetup reports whether the person must set up two-factor before
// anything else: auth.local.totp is required and their local account has none.
func (a *Authenticator) NeedsTOTPSetup(p *Principal) bool {
	return a.TOTPRequired() && p.Session != nil && p.User.Source == "local" && !p.User.TOTPOn()
}

// LocalEnabled reports whether the password form is available.
func (a *Authenticator) LocalEnabled() bool { return a.cfg.Local.Enabled }

// ProxyEnabled reports whether identity headers are honoured.
func (a *Authenticator) ProxyEnabled() bool { return a.cfg.Proxy.Enabled }

// GroupPattern is the regex that maps groups to roles, for the no-access page.
func (a *Authenticator) GroupPattern() string { return a.cfg.Proxy.GroupPattern }

// GroupHint says, for an org's members tab, which groups of a provider
// (source header for the proxy, oidc for OIDC) give roles in the org and
// when vink reads them, from the configured pattern, group map and
// default org rather than the default names.
func (a *Authenticator) GroupHint(source, orgSlug string) string {
	pattern, groupMap, defaultOrg := a.cfg.Proxy.GroupPattern, a.cfg.Proxy.GroupMap, a.cfg.Proxy.DefaultOrg
	when := "vink reads the groups again on every request."
	if source == "oidc" {
		pattern, groupMap, defaultOrg = a.cfg.OIDC.GroupPattern, a.cfg.OIDC.GroupMap, a.cfg.OIDC.DefaultOrg
		when = "vink reads the groups again at each sign-in."
	}
	var parts []string
	if pattern == "" || pattern == config.DefaultGroupPattern {
		parts = append(parts, "groups named vink:"+orgSlug+":<role>, or vink:"+orgSlug+"/<project>:<role> for one project")
	} else {
		parts = append(parts, "groups matching "+pattern)
	}
	mapped := false
	for _, target := range groupMap {
		where, _, _ := strings.Cut(target, ":")
		if org, _, _ := strings.Cut(where, "/"); org == orgSlug {
			mapped = true
		}
	}
	if mapped {
		parts = append(parts, "the groups group_map names for "+orgSlug)
	}
	text := "Their roles follow " + strings.Join(parts, " and ")
	if defaultOrg == orgSlug {
		text += "; everyone else who signs in this way is a viewer here (default_org)"
	}
	return text + ". Change them in your identity provider; " + when
}

// AccessHint says, for the no-access page, which groups of a provider
// (source proxy or oidc) give access to an org: the configured pattern,
// and the group map when there is one.
func (a *Authenticator) AccessHint(source string) string {
	pattern, groupMap, setting := a.cfg.Proxy.GroupPattern, a.cfg.Proxy.GroupMap, "auth.proxy"
	if source == "oidc" {
		pattern, groupMap, setting = a.cfg.OIDC.GroupPattern, a.cfg.OIDC.GroupMap, "auth.oidc"
	}
	hint := "a group matching " + pattern
	if pattern == "" || pattern == config.DefaultGroupPattern {
		hint = "vink:<org>:<role> or vink:<org>/<project>:<role>, for example vink:homelab:viewer"
	}
	if len(groupMap) > 0 {
		hint += ", or a group in " + setting + ".group_map"
	}
	return hint
}

// LogoutURL is where a proxy identity signs out, or "".
func (a *Authenticator) LogoutURL() string { return a.cfg.Proxy.LogoutURL }

// Why the proxy's identity was refused although the request was trusted.
const (
	// RefusedDisabled: the account is disabled in vink.
	RefusedDisabled = "disabled"
	// RefusedLocal: the name belongs to a local account, which signs in
	// with its password and never through the proxy.
	RefusedLocal = "local_account"
)

// RefusedError is a trusted proxy identity vink will not accept. Identity
// stores it on the request (RefusalFrom) and goes on without a principal,
// so the handler can say why; the API answers 401.
type RefusedError struct {
	Reason  string // RefusedDisabled or RefusedLocal
	Subject string
}

func (e *RefusedError) Error() string {
	if e.Reason == RefusedDisabled {
		return "the account " + e.Subject + " is disabled"
	}
	return e.Subject + " is a local account here; it signs in with its password, not through the proxy"
}

type refusalKey struct{}

// RefusalFrom returns why the proxy's identity was refused on this
// request, or nil.
func RefusalFrom(ctx context.Context) *RefusedError {
	ref, _ := ctx.Value(refusalKey{}).(*RefusedError)
	return ref
}

// Identify resolves the principal of a UI request: the proxy identity
// when proxy mode is on and the request is trusted, else the session
// cookie when local mode is on. It returns nil, nil for anonymous, and a
// *RefusedError for a trusted proxy identity vink does not accept; a
// local account's name from the proxy falls back to that person's own
// session, if they signed in with the password.
func (a *Authenticator) Identify(r *http.Request) (*Principal, error) {
	if a.cfg.Proxy.Enabled {
		p, err := a.fromProxy(r)
		var ref *RefusedError
		if errors.As(err, &ref) {
			if ref.Reason == RefusedLocal && (a.cfg.Local.Enabled || a.cfg.OIDC.Enabled) {
				if sp, serr := a.fromSession(r); serr == nil && sp != nil && sp.User.Subject == ref.Subject {
					return sp, nil
				}
			}
			return nil, err
		}
		if err != nil {
			return nil, err
		}
		if p != nil {
			return p, nil
		}
	}
	return a.IdentifySession(r)
}

// IdentifySession resolves the session cookie alone. The API uses it: it
// never reads identity headers.
func (a *Authenticator) IdentifySession(r *http.Request) (*Principal, error) {
	if a.cfg.Local.Enabled || a.cfg.OIDC.Enabled {
		return a.fromSession(r)
	}
	return nil, nil
}

// fromProxy validates peer address and secret before reading identity.
func (a *Authenticator) fromProxy(r *http.Request) (*Principal, error) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(host)
	refused := func(reason string) (*Principal, error) {
		if r.Header.Get(a.cfg.Proxy.UserHeader) == "" && r.Header.Get(a.cfg.Proxy.SecretHeader) == "" {
			// No proxy header at all: say which headers did arrive, so a
			// proxy that forwards nothing shows up at once.
			names := make([]string, 0, len(r.Header))
			for name := range r.Header {
				names = append(names, name)
			}
			sort.Strings(names)
			a.log.Debug("proxy mode on, but the request carries no identity", "peer", host, "path", r.URL.Path, "expects", a.cfg.Proxy.UserHeader+" and "+a.cfg.Proxy.SecretHeader, "headers", strings.Join(names, ","))
			return nil, nil
		}
		a.log.Debug("proxy identity refused", "reason", reason, "peer", host, "path", r.URL.Path)
		return nil, nil
	}
	if peer == nil || !a.trustedPeer(peer) {
		return refused("peer not in auth.proxy.trusted_cidrs")
	}
	secret := r.Header.Get(a.cfg.Proxy.SecretHeader)
	if secret == "" {
		return refused("no " + a.cfg.Proxy.SecretHeader + " header")
	}
	if subtle.ConstantTimeCompare([]byte(secret), []byte(a.cfg.Proxy.Secret)) != 1 {
		return refused(a.cfg.Proxy.SecretHeader + " does not match auth.proxy.secret")
	}
	subject := strings.TrimSpace(r.Header.Get(a.cfg.Proxy.UserHeader))
	if subject == "" {
		return refused("no " + a.cfg.Proxy.UserHeader + " header")
	}
	subject = a.normalizeSubject(subject)
	email := strings.TrimSpace(r.Header.Get(a.cfg.Proxy.EmailHeader))
	name := strings.TrimSpace(r.Header.Get(a.cfg.Proxy.NameHeader))
	groups := splitGroups(r.Header.Get(a.cfg.Proxy.GroupsHeader), a.cfg.Proxy.GroupsSeparator)
	roles, instanceAdmin := a.mapGroups(groups)

	ctx := r.Context()
	user, err := a.svc.EnsureProxyUser(ctx, subject, email, name)
	if err != nil {
		return nil, err
	}
	switch {
	case user.Source == "local":
		a.log.Info("proxy identity refused: the name belongs to a local account", "subject", subject, "path", r.URL.Path)
		return nil, &RefusedError{Reason: RefusedLocal, Subject: subject}
	case user.Disabled():
		a.log.Info("proxy identity refused: the account is disabled", "subject", subject, "path", r.URL.Path)
		return nil, &RefusedError{Reason: RefusedDisabled, Subject: subject}
	}
	if err := a.applyRoles(ctx, user, "header", a.cfg.Proxy.Roles, a.proxyAdmins, roles, instanceAdmin); err != nil {
		return nil, err
	}
	return a.loadRoles(ctx, &Principal{User: *user, InstanceAdmin: user.InstanceAdmin, Source: "proxy", Groups: groups})
}

// applyRoles puts a provider's say over a person's roles into vink at a
// proxy request or an OIDC sign-in. In groups mode the groups set the
// memberships and, with instance_admins, the stored instance admin flag;
// in vink mode roles are left to vink and only a listed name is made
// instance admin. source is the membership source, header or oidc.
func (a *Authenticator) applyRoles(ctx context.Context, user *domain.User, source, mode string, admins map[string]bool,
	roles map[string]domain.Role, adminGroup bool) error {
	listed := admins[user.Subject]
	if mode == config.RolesVink {
		if listed {
			return a.svc.SetDerivedInstanceAdmin(ctx, user, true, "config")
		}
		return nil
	}
	if err := a.svc.SyncDerivedMemberships(ctx, user.ID, roles, source); err != nil {
		return err
	}
	why := "group"
	if listed && !adminGroup {
		why = "config"
	}
	return a.svc.SetDerivedInstanceAdmin(ctx, user, adminGroup || listed, why)
}

// PolicyFrom is the role source vink serve puts in force from config.
func PolicyFrom(cfg config.Auth) service.AuthPolicy {
	provider := func(enabled bool, roles string, admins []string, stripRealm, lowercase bool, adminGroup string) service.ProviderPolicy {
		p := service.ProviderPolicy{Enabled: enabled, Roles: roles, StripRealm: stripRealm, Lowercase: lowercase, AdminGroup: adminGroup}
		for _, n := range admins {
			p.InstanceAdmins = append(p.InstanceAdmins, p.Normalize(n))
		}
		return p
	}
	return service.AuthPolicy{
		Proxy: provider(cfg.Proxy.Enabled, cfg.Proxy.Roles, cfg.Proxy.InstanceAdmins, cfg.Proxy.StripRealm, cfg.Proxy.Lowercase, cfg.Proxy.InstanceAdminGroup),
		OIDC:  provider(cfg.OIDC.Enabled, cfg.OIDC.Roles, cfg.OIDC.InstanceAdmins, cfg.OIDC.StripRealm, cfg.OIDC.Lowercase, cfg.OIDC.InstanceAdminGroup),
	}
}

// adminSet normalises an instance_admins list the way the provider
// normalises names.
func adminSet(names []string, stripRealm, lowercase bool) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[domain.NormalizeSubject(n, stripRealm, lowercase)] = true
	}
	return out
}

func (a *Authenticator) trustedPeer(ip net.IP) bool {
	for _, n := range a.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (a *Authenticator) normalizeSubject(s string) string {
	return domain.NormalizeSubject(s, a.cfg.Proxy.StripRealm, a.cfg.Proxy.Lowercase)
}

func splitGroups(raw, sep string) []string {
	if sep == "" {
		sep = ","
	}
	var out []string
	for _, g := range strings.Split(raw, sep) {
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, g)
		}
	}
	return out
}

// mapGroups applies the proxy's group rules.
func (a *Authenticator) mapGroups(groups []string) (map[string]domain.Role, bool) {
	return mapGroupRules(a.proxyRules, groups)
}

func (a *Authenticator) fromSession(r *http.Request) (*Principal, error) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	ctx := r.Context()
	sess, err := a.svc.Session(ctx, c.Value)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	user, err := a.svc.UserByID(ctx, sess.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if user.Disabled() {
		return nil, nil
	}
	a.svc.SeenSession(ctx, sess, middleware.ClientIP(r))
	return a.loadRoles(ctx, &Principal{User: *user, InstanceAdmin: user.InstanceAdmin, Session: sess, Source: "session"})
}

// LoginNext verifies a local password, rate-limited per IP and per
// subject, and starts a fresh session (any previous cookie is replaced),
// or opens the code step when the account has two-factor on. next is
// where the person goes afterwards.
func (a *Authenticator) LoginNext(w http.ResponseWriter, r *http.Request, subject, password, next string) (*Principal, error) {
	if !a.cfg.Local.Enabled {
		return nil, domain.ErrForbidden
	}
	subject = strings.TrimSpace(subject)
	if ok, _ := a.loginIP.Allow(middleware.ClientIP(r)); !ok {
		return nil, domain.ErrRateLimited
	}
	if ok, _ := a.loginUser.Allow(strings.ToLower(subject)); !ok {
		return nil, domain.ErrRateLimited
	}
	ctx := r.Context()
	user, err := a.svc.VerifyPassword(ctx, subject, password)
	if err != nil {
		a.log.Info("login failed", "subject", subject, "ip", middleware.ClientIP(r))
		_ = a.svc.RecordSignIn(ctx, nil, subject, "password", false)
		return nil, err
	}
	if user.TOTPOn() {
		id, err := a.svc.StartChallenge(ctx, user.ID, middleware.ClientIP(r), r.UserAgent(), next)
		if err != nil {
			return nil, err
		}
		a.setNamedCookie(w, ChallengeCookie, id, a.now().Add(service.ChallengeTTL))
		return nil, ErrNeedsCode
	}
	return a.startSession(w, r, user, "password", nil)
}

// Login is LoginNext with the home page as the destination.
func (a *Authenticator) Login(w http.ResponseWriter, r *http.Request, subject, password string) (*Principal, error) {
	return a.LoginNext(w, r, subject, password, "/")
}

// startSession replaces any session cookie with a fresh session and
// writes the sign-in to the audit log.
func (a *Authenticator) startSession(w http.ResponseWriter, r *http.Request, user *domain.User, method string, extra map[string]any) (*Principal, error) {
	ctx := r.Context()
	if old, err := r.Cookie(CookieName); err == nil && old.Value != "" {
		_ = a.svc.DeleteSession(ctx, old.Value)
	}
	sess, err := a.svc.CreateSessionWith(ctx, user.ID, middleware.ClientIP(r), r.UserAgent())
	if err != nil {
		return nil, err
	}
	a.setCookie(w, sess.ID, sess.ExpiresAt)
	a.log.Info("login", "subject", user.Subject, "method", method, "ip", middleware.ClientIP(r))
	if err := a.svc.RecordSignInDetail(ctx, user, user.Subject, method, true, extra); err != nil {
		return nil, err
	}
	return a.loadRoles(ctx, &Principal{User: *user, InstanceAdmin: user.InstanceAdmin, Session: sess, Source: "session"})
}

// Challenge returns the open code step of this browser, if any.
func (a *Authenticator) Challenge(r *http.Request) (*service.LoginChallenge, error) {
	c, err := r.Cookie(ChallengeCookie)
	if err != nil || c.Value == "" {
		return nil, domain.NotFound("sign-in")
	}
	return a.svc.Challenge(r.Context(), c.Value)
}

// CompleteChallenge checks the code (from the app or a recovery code) and
// starts the session. A wrong code is ErrUnauthorized; too many wrong
// codes end the attempt with service.ErrCodeLocked and clear the cookie.
func (a *Authenticator) CompleteChallenge(w http.ResponseWriter, r *http.Request, code string) (*Principal, string, error) {
	c, err := r.Cookie(ChallengeCookie)
	if err != nil || c.Value == "" {
		return nil, "", domain.NotFound("sign-in")
	}
	if ok, _ := a.codeIP.Allow(middleware.ClientIP(r)); !ok {
		return nil, "", domain.ErrRateLimited
	}
	ctx := r.Context()
	res, err := a.svc.CompleteChallenge(ctx, c.Value, code)
	if err != nil {
		if errors.Is(err, service.ErrCodeLocked) || errors.Is(err, domain.ErrNotFound) {
			a.setNamedCookie(w, ChallengeCookie, "", time.Unix(0, 0))
		}
		if errors.Is(err, domain.ErrUnauthorized) || errors.Is(err, service.ErrCodeLocked) {
			if ch, cerr := a.svc.Challenge(ctx, c.Value); cerr == nil {
				_ = a.svc.RecordSignIn(ctx, nil, ch.Subject, "totp", false)
			}
		}
		return nil, "", err
	}
	a.setNamedCookie(w, ChallengeCookie, "", time.Unix(0, 0))
	var extra map[string]any
	if res.Method == "recovery" {
		extra = map[string]any{"left": res.Left}
	}
	p, err := a.startSession(w, r, res.User, res.Method, extra)
	return p, res.Next, err
}

// Logout ends the session and clears the cookie.
func (a *Authenticator) Logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		if p := PrincipalFrom(r.Context()); p != nil {
			_ = a.svc.RecordSignOut(r.Context(), &p.User)
		}
		if err := a.svc.DeleteSession(r.Context(), c.Value); err != nil {
			return err
		}
	}
	a.setCookie(w, "", time.Unix(0, 0))
	return nil
}

func (a *Authenticator) setCookie(w http.ResponseWriter, value string, exp time.Time) {
	a.setNamedCookie(w, CookieName, value, exp)
}

func (a *Authenticator) setNamedCookie(w http.ResponseWriter, name, value string, exp time.Time) {
	c := &http.Cookie{ //nolint:gosec // G124: Secure follows server.base_url's scheme; plain http is legitimate on a LAN install
		Name: name, Value: value, Path: a.cookiePath, HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode, Expires: exp,
	}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// CheckCSRF validates the double-submit token for a session request. A
// proxy identity has no session to keep a token in, and the proxy may sign
// people in by itself (Kerberos), so there the request must come from this
// origin.
func (a *Authenticator) CheckCSRF(r *http.Request, p *Principal) bool {
	if p == nil {
		return true
	}
	if p.Session == nil {
		return a.sameOrigin.Check(r) == nil
	}
	token := r.Header.Get(CSRFHeader)
	if token == "" {
		token = r.PostFormValue(CSRFField)
	}
	if token == "" {
		token = r.URL.Query().Get(CSRFField)
	}
	return token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(p.Session.CSRF)) == 1
}

// BearerScope resolves any bearer token. An instance admin key (vka_…) is
// checked against auth.admin_keys.allowed_cidrs before its hash is, so a
// caller from elsewhere never costs an argon2 run; other tokens are
// project or org keys.
func (a *Authenticator) BearerScope(ctx context.Context, token, clientIP string) (domain.Scope, error) {
	if !strings.HasPrefix(token, "vka_") {
		return a.KeyScope(ctx, token)
	}
	if !a.AdminKeyNetAllowed(clientIP) {
		return domain.Scope{}, fmt.Errorf("%w: admin keys are not accepted from %s; auth.admin_keys.allowed_cidrs names the networks they are", domain.ErrForbidden, clientIP)
	}
	key, err := a.svc.VerifyAdminKey(ctx, token, clientIP)
	if err != nil {
		return domain.Scope{}, err
	}
	return service.AdminKeyScope(key), nil
}

// AdminKeyNetAllowed reports whether admin keys are accepted from ip.
func (a *Authenticator) AdminKeyNetAllowed(ip string) bool {
	if len(a.adminNets) == 0 {
		return true
	}
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false
	}
	for _, n := range a.adminNets {
		if n.Contains(parsed) {
			return true
		}
	}
	return false
}

// AdminNetworks lists auth.admin_keys.allowed_cidrs, for the UI.
func (a *Authenticator) AdminNetworks() []string {
	return append([]string(nil), a.cfg.AdminKeys.AllowedCIDRs...)
}

// KeyScope resolves a bearer token to a project scope: viewer for ro
// keys, admin for rw keys.
func (a *Authenticator) KeyScope(ctx context.Context, token string) (domain.Scope, error) {
	key, err := a.svc.VerifyAPIKey(ctx, token)
	if err != nil {
		return domain.Scope{}, err
	}
	role := domain.RoleViewer
	if key.Access == domain.AccessRW {
		role = domain.RoleAdmin
	}
	if key.IsOrg() {
		// An org key: bound to the org, no project. Routes decide what
		// it may do (read across the projects, export and apply).
		return domain.Scope{OrgID: key.OrgID, Role: role, Actor: "key:" + key.Prefix, KeyID: key.ID, KeyName: key.Name, KeyAccess: key.Access}, nil
	}
	project, err := a.svc.ProjectByID(ctx, key.ProjectID)
	if err != nil {
		return domain.Scope{}, domain.ErrUnauthorized
	}
	return domain.Scope{
		OrgID: project.OrgID, ProjectID: project.ID, Role: role, Actor: "key:" + key.Prefix, KeyID: key.ID, KeyName: key.Name, KeyAccess: key.Access,
	}, nil
}

// UserScope binds a principal to a project. A principal without a role in
// the project or its org gets ErrNotFound, never ErrForbidden, so other
// tenants' projects are indistinguishable from missing ones.
func (a *Authenticator) UserScope(p *Principal, project *domain.Project) (domain.Scope, error) {
	if p == nil {
		return domain.Scope{}, domain.ErrUnauthorized
	}
	role, projectRole, ok := p.RoleInProject(project)
	if !ok {
		return domain.Scope{}, domain.NotFound("project")
	}
	return domain.Scope{
		OrgID: project.OrgID, ProjectID: project.ID, UserID: p.User.ID, Role: role, ProjectRole: projectRole, InstanceAdmin: p.InstanceAdmin,
		Actor: "user:" + p.User.Subject,
	}, nil
}

// OrgScope binds a principal to an org without a project, for org-level
// pages and project creation.
func (a *Authenticator) OrgScope(p *Principal, org *domain.Org) (domain.Scope, error) {
	if p == nil {
		return domain.Scope{}, domain.ErrUnauthorized
	}
	role, ok := p.RoleIn(org.ID)
	if !ok {
		return domain.Scope{}, domain.NotFound("org")
	}
	return domain.Scope{OrgID: org.ID, UserID: p.User.ID, Role: role, InstanceAdmin: p.InstanceAdmin, Actor: "user:" + p.User.Subject}, nil
}

type ctxKey int

const (
	keyPrincipal ctxKey = iota
	keyScope
)

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, keyPrincipal, p)
}

// PrincipalFrom returns the stored principal or nil.
func PrincipalFrom(ctx context.Context) *Principal {
	p, _ := ctx.Value(keyPrincipal).(*Principal)
	return p
}

// WithScope stores sc in ctx and tags the request log line.
func WithScope(ctx context.Context, sc domain.Scope) context.Context {
	middleware.AddLogFields(ctx, slog.String("org_id", sc.OrgID), slog.String("project_id", sc.ProjectID), slog.String("actor", sc.Actor))
	return context.WithValue(ctx, keyScope, sc)
}

// ScopeFrom returns the stored scope.
func ScopeFrom(ctx context.Context) (domain.Scope, bool) {
	sc, ok := ctx.Value(keyScope).(domain.Scope)
	return sc, ok
}

// Identity is middleware that resolves the principal for UI routes and
// stores it (possibly nil) in the context. Deciding what anonymous means
// is the handler's job: redirect to /login in local mode, 403 in proxy
// mode.
func (a *Authenticator) Identity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := a.Identify(r)
		var ref *RefusedError
		if errors.As(err, &ref) {
			// the handler says why; go on without a principal
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), refusalKey{}, ref)))
			return
		}
		if err != nil {
			a.log.Error("identify", "err", err, "req_id", middleware.GetRequestID(r.Context()))
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		if p != nil {
			middleware.AddLogFields(r.Context(), slog.String("user", p.User.Subject))
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}

// BearerToken extracts a bearer token from the Authorization header.
func BearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || strings.TrimSpace(tok) == "" {
		return "", false
	}
	return strings.TrimSpace(tok), true
}
