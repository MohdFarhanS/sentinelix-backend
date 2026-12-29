CREATE TABLE workspace_settings (
    organization_id UUID PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    brand_name VARCHAR(80) NOT NULL DEFAULT 'SentinelIX',
    logo_url TEXT NOT NULL DEFAULT '',
    primary_color_hex VARCHAR(7) NOT NULL DEFAULT '',
    hide_powered_by BOOLEAN NOT NULL DEFAULT false,
    custom_status_domain VARCHAR(255) UNIQUE,
    default_status_project_id UUID REFERENCES projects(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Ensure every backfilled organization has a default workspace_settings row.
INSERT INTO workspace_settings (organization_id)
SELECT id FROM organizations
ON CONFLICT (organization_id) DO NOTHING;

CREATE TABLE password_reset_tokens (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash VARCHAR(64) UNIQUE NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_password_reset_tokens_user_id ON password_reset_tokens(user_id);
