-- name: CreateChannel :one
INSERT INTO channels (id, project_id, org_id, name, kind, config, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetChannel :one
SELECT * FROM channels WHERE project_id = ? AND id = ?;

-- name: GetChannelByName :one
SELECT * FROM channels WHERE project_id = ? AND name = ?;

-- name: ListChannels :many
SELECT * FROM channels WHERE project_id = ? ORDER BY name;

-- name: UpdateChannel :one
UPDATE channels
SET name = ?, kind = ?, config = ?, enabled = ?, updated_at = ?
WHERE project_id = ? AND id = ?
RETURNING *;

-- name: SetChannelEnabled :one
UPDATE channels
SET enabled = ?, updated_at = ?
WHERE project_id = ? AND id = ?
RETURNING *;

-- name: DeleteChannel :execrows
DELETE FROM channels WHERE project_id = ? AND id = ?;

-- name: GetOrgChannel :one
-- tenancy: org (a channel of the org itself, project_id NULL)
SELECT * FROM channels WHERE org_id = ? AND project_id IS NULL AND id = ?;

-- name: ListOrgChannels :many
-- tenancy: org
SELECT * FROM channels WHERE org_id = ? AND project_id IS NULL ORDER BY name;

-- name: UpdateOrgChannel :one
-- tenancy: org
UPDATE channels
SET name = ?, kind = ?, config = ?, enabled = ?, updated_at = ?
WHERE org_id = ? AND project_id IS NULL AND id = ?
RETURNING *;

-- name: SetOrgChannelEnabled :one
-- tenancy: org
UPDATE channels
SET enabled = ?, updated_at = ?
WHERE org_id = ? AND project_id IS NULL AND id = ?
RETURNING *;

-- name: DeleteOrgChannel :execrows
-- tenancy: org
DELETE FROM channels WHERE org_id = ? AND project_id IS NULL AND id = ?;

-- name: SetChannelTestedOk :exec
-- tenancy: org (a project's channel, or with project_id NULL one of the org)
UPDATE channels SET tested_ok_at = sqlc.arg(tested_ok_at) WHERE org_id = sqlc.arg(org_id) AND project_id IS sqlc.narg(project_id) AND id = sqlc.arg(id);

-- name: CountFailingChannels :one
-- Channels that are on and gave up an alert after the last one that arrived
-- and after the last test that worked.
SELECT COUNT(*) FROM channels c
WHERE c.project_id = ? AND c.enabled = 1
  AND (SELECT COALESCE(MAX(f.failed_at), 0) FROM deliveries f WHERE f.channel_id = c.id) >
      MAX(COALESCE(c.tested_ok_at, 0), (SELECT COALESCE(MAX(o.delivered_at), 0) FROM deliveries o WHERE o.channel_id = c.id));
