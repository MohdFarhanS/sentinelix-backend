CREATE TABLE organizations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(120) NOT NULL,
    slug VARCHAR(120) UNIQUE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE organization_members (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role VARCHAR(20) NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, user_id)
);

CREATE INDEX idx_organization_members_user_id ON organization_members(user_id);

CREATE TABLE organization_invitations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    email VARCHAR(255) NOT NULL,
    role VARCHAR(20) NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    token_hash VARCHAR(64) UNIQUE NOT NULL,
    invited_by UUID REFERENCES users(id) ON DELETE SET NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    accepted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_org_invitations_org_id ON organization_invitations(organization_id);
CREATE INDEX idx_org_invitations_org_email ON organization_invitations(organization_id, lower(email));

ALTER TABLE projects
    ADD COLUMN organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
    ADD COLUMN api_key_prefix VARCHAR(16) NOT NULL DEFAULT '';

-- Zero-data-loss backfill: create one default Personal Workspace per existing
-- user, assign them as owner, and attach all of their existing projects.
DO $$
DECLARE
    u RECORD;
    new_org_id UUID;
    fallback_org_id UUID;
BEGIN
    FOR u IN SELECT id FROM users ORDER BY created_at ASC, id ASC LOOP
        INSERT INTO organizations (name, slug)
        VALUES ('Personal Workspace', 'personal-' || replace(u.id::text, '-', ''))
        RETURNING id INTO new_org_id;

        INSERT INTO organization_members (organization_id, user_id, role)
        VALUES (new_org_id, u.id, 'owner');

        UPDATE projects
        SET organization_id = new_org_id
        WHERE user_id = u.id AND organization_id IS NULL;
    END LOOP;

    IF EXISTS (SELECT 1 FROM projects WHERE organization_id IS NULL) THEN
        INSERT INTO organizations (name, slug)
        VALUES ('Default Workspace', 'default-workspace')
        ON CONFLICT (slug) DO UPDATE SET name = EXCLUDED.name
        RETURNING id INTO fallback_org_id;

        UPDATE projects
        SET organization_id = fallback_org_id
        WHERE organization_id IS NULL;
    END IF;
END $$;

ALTER TABLE projects
    ALTER COLUMN organization_id SET NOT NULL;

CREATE INDEX idx_projects_org_id ON projects(organization_id);
