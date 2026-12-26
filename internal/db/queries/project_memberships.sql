-- name: UpsertLocalProjectMembership :exec
-- a role set in vink: it replaces whatever the user had in the project
INSERT INTO project_memberships (user_id, project_id, role, source, created_at)
VALUES (?, ?, ?, 'local', ?)
ON CONFLICT (user_id, project_id) DO UPDATE SET role = excluded.role, source = 'local';

-- name: UpsertDerivedProjectMembership :exec
-- a role from a provider's groups: it only ever updates a row of the same
-- source, never a role set in vink or one from the other provider
INSERT INTO project_memberships (user_id, project_id, role, source, created_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (user_id, project_id) DO UPDATE SET role = excluded.role WHERE project_memberships.source = excluded.source;

-- name: GetProjectMembership :one
SELECT * FROM project_memberships WHERE user_id = ? AND project_id = ?;

-- name: DeleteProjectMembership :execrows
DELETE FROM project_memberships WHERE user_id = ? AND project_id = ?;

-- name: DeleteProjectMembershipsBySource :exec
-- tenancy: root (one user's roles from one provider, before they are written again)
DELETE FROM project_memberships WHERE user_id = ? AND source = ?;

-- name: ListProjectMembershipsForUser :many
-- tenancy: root (the user's own roles are the scope)
SELECT pm.*, p.slug AS project_slug, p.name AS project_name, p.org_id, o.slug AS org_slug, o.name AS org_name
FROM project_memberships pm JOIN projects p ON p.id = pm.project_id JOIN orgs o ON o.id = p.org_id
WHERE pm.user_id = ?
ORDER BY o.slug, p.slug;

-- name: ListProjectMembersForOrg :many
-- tenancy: org
SELECT pm.*, p.slug AS project_slug, p.name AS project_name, u.subject, u.email, u.display_name, u.source AS user_source, u.disabled_at,
  (SELECT MAX(s.last_seen_at) FROM sessions s WHERE s.user_id = pm.user_id) AS last_seen_at
FROM project_memberships pm JOIN projects p ON p.id = pm.project_id JOIN users u ON u.id = pm.user_id
WHERE p.org_id = ?
ORDER BY u.subject, p.slug;

-- name: ListAllProjectMemberships :many
-- tenancy: root (instance admin: every user's roles)
SELECT pm.*, p.slug AS project_slug, p.name AS project_name, p.org_id, o.slug AS org_slug, o.name AS org_name
FROM project_memberships pm JOIN projects p ON p.id = pm.project_id JOIN orgs o ON o.id = p.org_id
ORDER BY o.slug, p.slug;

-- name: ConvertProjectMembershipsSource :execrows
-- tenancy: root (a provider switched to roles set in vink)
UPDATE project_memberships SET source = 'local' WHERE source = ?;

-- name: CountLocalProjectMembershipsOfSource :one
-- tenancy: root (roles set in vink held by a provider's users)
SELECT COUNT(*) FROM project_memberships pm JOIN users u ON u.id = pm.user_id WHERE pm.source = 'local' AND u.source = ?;
