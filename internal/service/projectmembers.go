package service

import (
	"context"
	"strings"

	"github.com/w4jnl/vink/internal/db"
	"github.com/w4jnl/vink/internal/domain"
)

// Roles in one project, beside the org's: the higher of the two counts
// there. Org admins and owners give them, never a project's own admins.

func projectMembershipFromRow(r db.ListProjectMembershipsForUserRow) domain.ProjectMembership {
	return domain.ProjectMembership{
		UserID: r.UserID, OrgID: r.OrgID, OrgSlug: r.OrgSlug, OrgName: r.OrgName, ProjectID: r.ProjectID, ProjectSlug: r.ProjectSlug, ProjectName: r.ProjectName,
		Role: domain.Role(r.Role), Source: r.Source,
	}
}

// ProjectMembershipsForUser lists the user's roles in single projects.
func (s *Service) ProjectMembershipsForUser(ctx context.Context, userID string) ([]domain.ProjectMembership, error) {
	rows, err := s.db.Read().ListProjectMembershipsForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ProjectMembership, 0, len(rows))
	for _, r := range rows {
		out = append(out, projectMembershipFromRow(r))
	}
	return out, nil
}

// ListProjectMembers lists who has a role in single projects of the org,
// for its admins and owners.
func (s *Service) ListProjectMembers(ctx context.Context, sc domain.Scope) ([]domain.ProjectMember, error) {
	if err := requireOrgAdmin(sc); err != nil {
		return nil, err
	}
	rows, err := s.db.Read().ListProjectMembersForOrg(ctx, sc.OrgID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ProjectMember, 0, len(rows))
	for _, r := range rows {
		m := domain.ProjectMember{
			Member: domain.Member{
				UserID: r.UserID, Subject: r.Subject, Email: r.Email, DisplayName: r.DisplayName, Role: domain.Role(r.Role), Source: r.Source,
				UserSource: r.UserSource, Disabled: r.DisabledAt != nil,
			},
			ProjectID: r.ProjectID, ProjectSlug: r.ProjectSlug, ProjectName: r.ProjectName,
		}
		if ms, ok := r.LastSeenAt.(int64); ok {
			t := domain.FromMillis(ms)
			m.LastSeenAt = &t
		}
		out = append(out, m)
	}
	return out, nil
}

// projectOfOrg finds a project of the scope's org for its admins; a
// project of another org is not found.
func (s *Service) projectOfOrg(ctx context.Context, sc domain.Scope, projectID string) (*domain.Project, error) {
	if err := requireOrgAdmin(sc); err != nil {
		return nil, err
	}
	row, err := s.db.Read().GetProject(ctx, db.GetProjectParams{OrgID: sc.OrgID, ID: projectID})
	if err != nil {
		return nil, notFoundIfNoRows(err, "project")
	}
	return projectFromRow(row), nil
}

// AddProjectMember gives someone a role in one project of the scope's org
// by sign-in name: a person who has a role in the org or one of its
// projects, or, where a provider's roles are set in vink, anyone who signs
// in through it.
func (s *Service) AddProjectMember(ctx context.Context, sc domain.Scope, projectID, subject string, role domain.Role) (*domain.User, error) {
	p, err := s.projectOfOrg(ctx, sc, projectID)
	if err != nil {
		return nil, err
	}
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return nil, validation("subject", "say who gets access")
	}
	pol := s.AuthPolicy(ctx)
	source := pol.AddSource()
	u, err := s.knownInOrg(ctx, sc.OrgID, subject)
	if err != nil {
		return nil, err
	}
	if u == nil && source != "" {
		subject = pol.For(source).Normalize(subject)
		if err := validateSubject(subject); err != nil {
			return nil, err
		}
		if u, err = s.knownInOrg(ctx, sc.OrgID, subject); err != nil {
			return nil, err
		}
	}
	switch {
	case u != nil:
		if err := s.groupsLocked(ctx, u); err != nil {
			return nil, err
		}
	case source == "":
		// the same for an unknown name and an account of another org, so
		// this never tells who has an account here
		return nil, validation("subject", "nobody in this org signs in as "+subject+"; invite them to the project instead")
	}
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		if u == nil {
			if u, err = s.providerUserByName(ctx, q, sc, source, subject); err != nil {
				return err
			}
		}
		if _, err := q.GetProjectMembership(ctx, db.GetProjectMembershipParams{UserID: u.ID, ProjectID: p.ID}); err == nil {
			return domain.Conflict(u.Subject + " has a role in " + p.Slug + " already")
		}
		return s.setProjectRole(ctx, q, sc, u, p, role)
	})
	if err != nil {
		return nil, err
	}
	return u, nil
}

// knownInOrg finds an account by name when it has a role in the org or in
// one of its projects, and nil otherwise.
func (s *Service) knownInOrg(ctx context.Context, orgID, subject string) (*domain.User, error) {
	row, err := s.db.Read().GetUserBySubject(ctx, subject)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Read().GetMembership(ctx, db.GetMembershipParams{UserID: row.ID, OrgID: orgID}); err == nil {
		return userFromRow(row), nil
	} else if !db.IsNotFound(err) {
		return nil, err
	}
	projects, err := s.ProjectMembershipsForUser(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	for _, m := range projects {
		if m.OrgID == orgID {
			return userFromRow(row), nil
		}
	}
	return nil, nil
}

// SetProjectRole gives an account a role in one project of the scope's
// org, or changes it.
func (s *Service) SetProjectRole(ctx context.Context, sc domain.Scope, userID, projectID string, role domain.Role) error {
	p, err := s.projectOfOrg(ctx, sc, projectID)
	if err != nil {
		return err
	}
	u, err := s.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(q *db.Queries) error { return s.setProjectRole(ctx, q, sc, u, p, role) })
}

// setProjectRole writes the role and its audit row. A role the org gives
// already is refused: it would change nothing, and look as if it did.
func (s *Service) setProjectRole(ctx context.Context, q *db.Queries, sc domain.Scope, u *domain.User, p *domain.Project, role domain.Role) error {
	if !role.ValidInProject() {
		return validation("role", "must be admin, member or viewer in one project; owner is a role in the whole org")
	}
	from := ""
	cur, err := q.GetProjectMembership(ctx, db.GetProjectMembershipParams{UserID: u.ID, ProjectID: p.ID})
	switch {
	case err == nil:
		if err := s.derivedLocked(ctx, u.Subject, p.OrgID, cur.Source); err != nil {
			return err
		}
		from = cur.Role
	case !db.IsNotFound(err):
		return err
	}
	org, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: u.ID, OrgID: p.OrgID})
	if err != nil && !db.IsNotFound(err) {
		return err
	}
	if err == nil && domain.Role(org.Role).AtLeast(role) {
		return validation("role", u.Subject+" is "+org.Role+" in the whole org already; a project role can only give more")
	}
	if err := q.UpsertLocalProjectMembership(ctx, db.UpsertLocalProjectMembershipParams{UserID: u.ID, ProjectID: p.ID, Role: string(role), CreatedAt: domain.Millis(s.now())}); err != nil {
		return err
	}
	e := orgEntry(p.OrgID, "member.role", u.Subject, u.ID)
	e.Detail = map[string]any{"from": from, "to": string(role), "project": p.Slug}
	if err := s.record(ctx, q, sc, e); err != nil {
		return err
	}
	s.log.Info("project role set", "org_id", p.OrgID, "project_id", p.ID, "user", u.Subject, "role", role, "actor", sc.Actor)
	return nil
}

// RemoveProjectRole ends an account's role in one project; a role in the
// org stays.
func (s *Service) RemoveProjectRole(ctx context.Context, sc domain.Scope, userID, projectID string) error {
	p, err := s.projectOfOrg(ctx, sc, projectID)
	if err != nil {
		return err
	}
	u, err := s.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(q *db.Queries) error {
		key := db.GetProjectMembershipParams{UserID: u.ID, ProjectID: p.ID}
		cur, err := q.GetProjectMembership(ctx, key)
		if err != nil {
			return notFoundIfNoRows(err, "project role")
		}
		if err := s.derivedLocked(ctx, u.Subject, p.OrgID, cur.Source); err != nil {
			return err
		}
		if _, err := q.DeleteProjectMembership(ctx, db.DeleteProjectMembershipParams(key)); err != nil {
			return err
		}
		e := orgEntry(p.OrgID, "member.remove", u.Subject, u.ID)
		e.Detail = map[string]any{"from": cur.Role, "project": p.Slug}
		return s.record(ctx, q, sc, e)
	})
}
