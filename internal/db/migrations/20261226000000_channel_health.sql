-- migrate:up
-- When a test through the saved channel last worked: like a delivered
-- alert it ends a run of failed ones.
ALTER TABLE channels ADD COLUMN tested_ok_at INTEGER;
CREATE INDEX deliveries_channel_sent ON deliveries(channel_id, delivered_at);
CREATE INDEX deliveries_channel_failed ON deliveries(channel_id, failed_at);
-- Alerts of a switched-off channel were kept as failures; they are dropped now.
DELETE FROM deliveries WHERE failed_at IS NOT NULL AND error = 'channel is disabled';
-- Errors of requests began with the address, which can be a secret (Slack).
UPDATE deliveries SET error = substr(error, instr(error, '": ') + 3)
WHERE error LIKE 'Post "http%": %' OR error LIKE 'Put "http%": %' OR error LIKE 'Patch "http%": %';

-- migrate:down
DROP INDEX deliveries_channel_failed;
DROP INDEX deliveries_channel_sent;
ALTER TABLE channels DROP COLUMN tested_ok_at;
