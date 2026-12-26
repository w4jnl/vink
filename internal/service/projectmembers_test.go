package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/w4jnl/vink/internal/domain"
)

func (f *fixture) orgAdmin() domain.Scope {
	return domain.Scope{OrgID: f.org.ID, Role: domain.RoleAdmin, Actor: "user:boss"}
}

// rolesOf writes a person's roles as "org=role org/project=role".
func (f *fixture) rolesOf(t *testing.T, userID string) string {
	t.Helper()
	var out []string
	ms, err := f.svc.MembershipsForUser(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		out = append(out, m.OrgSlug+"="+string(m.Role)+"/"+m.Source)
	}
	ps, err := f.svc.ProjectMembershipsForUser(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ps {
		out = append(out, m.OrgSlug+"/"+m.ProjectSlug+"="+string(m.Role)+"/"+m.Source)
	}
	return strings.Join(out, " ")
}

func validationText(err error) string {
	if ve, ok := domain.AsValidation(err); ok {
		return ve.Errors[0].Msg
	}
	return ""
}

func TestProjectRoles(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	boss := f.orgAdmin()
	lab, _ := f.svc.CreateProject(ctx, f.admin, f.org.ID, "lab", "Lab", "UTC")
	other, _ := f.svc.CreateOrg(ctx, f.admin, "other", "Other")
	theirs, _ := f.svc.CreateProject(ctx, f.admin, other.ID, "theirs", "Theirs", "UTC")
	anna, _ := f.svc.CreateLocalUser(ctx, f.admin, "anna", "", "", "correct horse battery", false)

	if err := f.svc.SetProjectRole(ctx, boss, anna.ID, lab.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	list, err := f.svc.ProjectsForUser(ctx, anna.ID, false)
	if err != nil || len(list) != 1 || list[0].Slug != "lab" || list[0].Role != domain.RoleViewer {
		t.Fatalf("anna sees %+v %v", list, err)
	}

	for name, tc := range map[string]struct {
		sc      domain.Scope
		project string
		role    domain.Role
		want    error
	}{
		"a project's own admin": {domain.Scope{OrgID: f.org.ID, ProjectID: lab.ID, Role: domain.RoleAdmin, ProjectRole: true}, lab.ID, domain.RoleViewer, domain.ErrForbidden},
		"an org member":         {f.member, lab.ID, domain.RoleViewer, domain.ErrForbidden},
		"another org's project": {boss, theirs.ID, domain.RoleViewer, domain.ErrNotFound},
	} {
		if err := f.svc.SetProjectRole(ctx, tc.sc, anna.ID, tc.project, tc.role); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
		if err := f.svc.RemoveProjectRole(ctx, tc.sc, anna.ID, tc.project); !errors.Is(err, tc.want) {
			t.Errorf("%s, remove: %v", name, err)
		}
	}
	if err := f.svc.SetProjectRole(ctx, boss, anna.ID, lab.ID, domain.RoleOwner); !strings.Contains(validationText(err), "owner is a role in the whole org") {
		t.Errorf("owner of a project: %v", err)
	}

	// the higher role counts in the project, and the org's elsewhere
	if err := f.svc.SetMembership(ctx, boss, anna.ID, f.org.ID, domain.RoleMember); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetProjectRole(ctx, boss, anna.ID, lab.ID, domain.RoleMember); !strings.Contains(validationText(err), "anna is member in the whole org already") {
		t.Errorf("a role the org gives: %v", err)
	}
	if err := f.svc.SetProjectRole(ctx, boss, anna.ID, lab.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	got := map[string]domain.Role{}
	list, _ = f.svc.ProjectsForUser(ctx, anna.ID, false)
	for _, p := range list {
		got[p.Slug] = p.Role
	}
	if len(got) != 2 || got["lab"] != domain.RoleAdmin || got["prod"] != domain.RoleMember {
		t.Errorf("roles by project: %v", got)
	}

	// each role ends on its own
	if err := f.svc.RemoveMembership(ctx, boss, anna.ID, f.org.ID); err != nil {
		t.Fatal(err)
	}
	if r := f.rolesOf(t, anna.ID); r != "homelab/lab=admin/local" {
		t.Errorf("after leaving the org: %s", r)
	}
	if err := f.svc.RemoveProjectRole(ctx, boss, anna.ID, lab.ID); err != nil {
		t.Fatal(err)
	}
	if r := f.rolesOf(t, anna.ID); r != "" {
		t.Errorf("after losing both: %s", r)
	}
	if err := f.svc.RemoveProjectRole(ctx, boss, anna.ID, lab.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("remove twice: %v", err)
	}
}

func TestAddProjectMemberByName(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	boss := f.orgAdmin()
	_, _ = f.svc.CreateLocalUser(ctx, f.admin, "stranger", "", "", "correct horse battery", false)
	bram, _ := f.svc.CreateLocalUser(ctx, f.admin, "bram", "", "", "correct horse battery", false)
	if err := f.svc.SetMembership(ctx, boss, bram.ID, f.org.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	add := func(name string, role domain.Role) error {
		_, err := f.svc.AddProjectMember(ctx, boss, f.project.ID, name, role)
		return err
	}
	// an account of someone else's looks the same as no account
	a, b := validationText(add("stranger", domain.RoleViewer)), validationText(add("nobody", domain.RoleViewer))
	if a == "" || strings.ReplaceAll(a, "stranger", "nobody") != b {
		t.Errorf("tells accounts apart:\n%s\n%s", a, b)
	}
	if err := add("bram", domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := add("bram", domain.RoleAdmin); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("twice: %v", err)
	}

	policy := func(roles string) {
		t.Helper()
		if err := f.svc.ApplyAuthPolicy(ctx, AuthPolicy{Proxy: ProviderPolicy{Enabled: true, Roles: roles, Lowercase: true}, OIDC: ProviderPolicy{Roles: RolesGroups}}); err != nil {
			t.Fatal(err)
		}
	}
	policy(RolesVink)
	if err := add("Carol", domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	carol, err := f.svc.UserBySubject(ctx, "carol")
	if err != nil || f.rolesOf(t, carol.ID) != "homelab/prod=viewer/local" {
		t.Fatalf("carol: %v", err)
	}
	policy(RolesGroups)
	if err := add("carol", domain.RoleAdmin); !strings.Contains(validationText(err), "roles come from the groups") {
		t.Errorf("groups decide: %v", err)
	}
}

func TestProjectInvite(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	boss := f.orgAdmin()
	if _, _, err := f.svc.CreateProjectInvite(ctx, domain.Scope{OrgID: f.org.ID, Role: domain.RoleOwner}, "x", domain.RoleOwner, f.project.ID); validationText(err) == "" {
		t.Errorf("owner of one project: %v", err)
	}
	if _, _, err := f.svc.CreateProjectInvite(ctx, boss, "x", domain.RoleViewer, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown project: %v", err)
	}
	inv, token, err := f.svc.CreateProjectInvite(ctx, boss, "Lisa", domain.RoleMember, f.project.ID)
	if err != nil || inv.ProjectSlug != "prod" {
		t.Fatalf("%+v %v", inv, err)
	}
	u, err := f.svc.AcceptInvite(ctx, token, "lisa", "Lisa", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if r := f.rolesOf(t, u.ID); r != "homelab/prod=member/local" {
		t.Errorf("lisa: %s", r)
	}
}

// TestGroupSyncOfProjectRoles: groups for one project follow the same
// rules as those for the org, and never touch a role set in vink.
func TestGroupSyncOfProjectRoles(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	lab, _ := f.svc.CreateProject(ctx, f.admin, f.org.ID, "lab", "Lab", "UTC")
	u, _ := f.svc.EnsureProxyUser(ctx, "alice", "", "")
	if err := f.svc.SetProjectRole(ctx, f.orgAdmin(), u.ID, lab.ID, domain.RoleMember); err != nil {
		t.Fatal(err)
	}
	for _, st := range []struct {
		name  string
		roles map[string]domain.Role
		want  string
	}{
		{"one project, and one set in vink", map[string]domain.Role{"homelab/prod": domain.RoleViewer, "homelab/lab": domain.RoleAdmin}, "homelab/lab=member/local homelab/prod=viewer/header"},
		{"changed", map[string]domain.Role{"homelab/prod": domain.RoleAdmin}, "homelab/lab=member/local homelab/prod=admin/header"},
		{"unknown project and owner", map[string]domain.Role{"homelab/nope": domain.RoleAdmin, "nope/prod": domain.RoleAdmin, "homelab/prod": domain.RoleOwner}, "homelab/lab=member/local"},
		{"beside the org", map[string]domain.Role{"homelab": domain.RoleViewer, "homelab/prod": domain.RoleMember}, "homelab=viewer/header homelab/lab=member/local homelab/prod=member/header"},
		{"gone", nil, "homelab/lab=member/local"},
	} {
		if err := f.svc.SyncHeaderMemberships(ctx, u.ID, st.roles); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if got := f.rolesOf(t, u.ID); got != st.want {
			t.Errorf("%s:\n got %s\nwant %s", st.name, got, st.want)
		}
	}
	// a switch to roles set in vink keeps what the groups gave
	_ = f.svc.SyncHeaderMemberships(ctx, u.ID, map[string]domain.Role{"homelab/prod": domain.RoleViewer})
	if err := f.svc.ApplyAuthPolicy(ctx, AuthPolicy{Proxy: ProviderPolicy{Enabled: true, Roles: RolesVink}, OIDC: ProviderPolicy{Roles: RolesGroups}}); err != nil {
		t.Fatal(err)
	}
	if got := f.rolesOf(t, u.ID); got != "homelab/lab=member/local homelab/prod=viewer/local" {
		t.Errorf("after the switch: %s", got)
	}
}
