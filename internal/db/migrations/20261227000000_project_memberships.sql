-- migrate:up
-- A role in one project, beside the org's memberships: the higher of the
-- two counts there. Owner is a role in an org only. The table is separate
-- so that no query on memberships can take a project's role for the org's.
CREATE TABLE project_memberships (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK (role IN ('admin', 'member', 'viewer')),
  source TEXT NOT NULL DEFAULT 'local' CHECK (source IN ('local', 'header', 'oidc')),
  created_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, project_id)
);
CREATE INDEX project_memberships_project ON project_memberships(project_id);
-- An invite into one project; it goes with the project.
ALTER TABLE invites ADD COLUMN project_id TEXT REFERENCES projects(id) ON DELETE CASCADE;

-- migrate:down
-- without the column these would be invites into the whole org
DELETE FROM invites WHERE project_id IS NOT NULL;
ALTER TABLE invites DROP COLUMN project_id;
DROP TABLE project_memberships;
