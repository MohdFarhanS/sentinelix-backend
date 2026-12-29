DROP INDEX IF EXISTS idx_projects_org_id;

ALTER TABLE projects
    DROP COLUMN IF EXISTS api_key_prefix,
    DROP COLUMN IF EXISTS organization_id;

DROP TABLE IF EXISTS organization_invitations;
DROP TABLE IF EXISTS organization_members;
DROP TABLE IF EXISTS organizations;
