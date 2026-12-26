-- name: InsertDelivery :exec
INSERT INTO deliveries (id, event_id, channel_id, project_id, monitor_id, route_id, kind, repeat, attempt, next_attempt_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListDueDeliveryChannels :many
-- tenancy: root (dispatcher: each channel is drained on its own)
SELECT DISTINCT channel_id FROM deliveries
WHERE delivered_at IS NULL AND failed_at IS NULL AND next_attempt_at <= ?;

-- name: ListDueDeliveries :many
-- tenancy: root (dispatcher)
-- A row that waits for an earlier one of its monitor is left out: counted
-- in the limit, waiting rows would crowd out the row they wait for.
SELECT * FROM deliveries AS d
WHERE d.channel_id = ? AND d.delivered_at IS NULL AND d.failed_at IS NULL AND d.next_attempt_at <= ?
  AND NOT EXISTS (
    SELECT 1 FROM deliveries AS e
    WHERE e.monitor_id = d.monitor_id AND e.channel_id = d.channel_id
      AND e.delivered_at IS NULL AND e.failed_at IS NULL AND e.created_at < d.created_at)
ORDER BY d.next_attempt_at, d.created_at, d.id
LIMIT ?;

-- name: MarkDeliveryDelivered :exec
-- tenancy: root (dispatcher)
UPDATE deliveries SET delivered_at = ?, attempt = ?, error = NULL WHERE id = ?;

-- name: RescheduleDelivery :exec
-- tenancy: root (dispatcher)
UPDATE deliveries SET attempt = ?, next_attempt_at = ?, error = ? WHERE id = ?;

-- name: MarkDeliveryFailed :exec
-- tenancy: root (dispatcher)
UPDATE deliveries SET attempt = ?, failed_at = ?, error = ? WHERE id = ?;

-- name: LastDeliveryForRoute :one
-- tenancy: root (dispatcher, repeat_every)
SELECT * FROM deliveries
WHERE monitor_id = ? AND route_id = ?
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: ListDeliveriesForEvent :many
SELECT * FROM deliveries WHERE project_id = ? AND event_id = ? ORDER BY created_at, id;

-- name: DropDelivery :exec
-- tenancy: root (dispatcher: an alert for a channel that was switched off)
DELETE FROM deliveries WHERE id = ?;

-- name: LastSentForChannel :one
-- tenancy: org
-- Like the queries below it serves a project's channel (its project_id) and
-- a channel of the org itself (NULL: deliveries of any of its projects).
SELECT CAST(COALESCE(MAX(d.delivered_at), 0) AS INTEGER) AS last_sent
FROM deliveries d JOIN channels c ON c.id = d.channel_id
WHERE c.org_id = sqlc.arg(org_id) AND c.project_id IS sqlc.narg(project_id) AND d.channel_id = sqlc.arg(channel_id) AND d.delivered_at IS NOT NULL;

-- name: ChannelFailures :one
-- tenancy: org
-- The alerts given up after a moment, and when the first of them was.
SELECT COUNT(*) AS given_up, CAST(COALESCE(MIN(d.failed_at), 0) AS INTEGER) AS since
FROM deliveries d JOIN channels c ON c.id = d.channel_id
WHERE c.org_id = sqlc.arg(org_id) AND c.project_id IS sqlc.narg(project_id) AND d.channel_id = sqlc.arg(channel_id) AND d.failed_at > sqlc.arg(after);

-- name: LastFailedDelivery :one
-- tenancy: org
SELECT d.* FROM deliveries d JOIN channels c ON c.id = d.channel_id
WHERE c.org_id = sqlc.arg(org_id) AND c.project_id IS sqlc.narg(project_id) AND d.channel_id = sqlc.arg(channel_id) AND d.failed_at IS NOT NULL
ORDER BY d.failed_at DESC, d.id DESC
LIMIT 1;

-- name: ListWaitingDeliveries :many
-- tenancy: org
SELECT d.* FROM deliveries d JOIN channels c ON c.id = d.channel_id
WHERE c.org_id = sqlc.arg(org_id) AND c.project_id IS sqlc.narg(project_id) AND d.channel_id = sqlc.arg(channel_id) AND d.delivered_at IS NULL AND d.failed_at IS NULL
ORDER BY d.attempt DESC, d.next_attempt_at, d.id;

-- name: ListUndelivered :many
-- tenancy: org
SELECT d.id, d.kind, d.failed_at, d.error, c.name AS channel_name, m.name AS monitor_name, m.slug AS monitor_slug, p.slug AS project_slug, p.name AS project_name
FROM deliveries d
JOIN channels c ON c.id = d.channel_id
JOIN monitors m ON m.id = d.monitor_id AND m.project_id = d.project_id
JOIN projects p ON p.id = d.project_id
WHERE c.org_id = sqlc.arg(org_id) AND c.project_id IS sqlc.narg(project_id) AND d.failed_at >= sqlc.arg(since)
ORDER BY d.failed_at DESC, d.id DESC
LIMIT sqlc.arg(max_rows);

-- name: CountUndelivered :one
-- tenancy: org
SELECT COUNT(*) FROM deliveries d JOIN channels c ON c.id = d.channel_id
WHERE c.org_id = sqlc.arg(org_id) AND c.project_id IS sqlc.narg(project_id) AND d.failed_at >= sqlc.arg(since);

-- name: ListRecentDeliveries :many
SELECT d.*, c.name AS channel_name, c.kind AS channel_kind
FROM deliveries d JOIN channels c ON c.id = d.channel_id
WHERE d.project_id = ?
ORDER BY d.created_at DESC, d.id DESC
LIMIT ?;

-- name: CountPendingDeliveries :one
-- tenancy: root (metrics endpoint)
SELECT COUNT(*) FROM deliveries WHERE delivered_at IS NULL AND failed_at IS NULL;
