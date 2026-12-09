-- migrate:up
-- A short note people write on an incident: what is going on, or what it
-- was. Status pages that list incidents show it.
ALTER TABLE incidents ADD COLUMN note TEXT NOT NULL DEFAULT '';

-- migrate:down
ALTER TABLE incidents DROP COLUMN note;
