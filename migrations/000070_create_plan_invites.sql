-- +goose Up
-- Planos customizados: um plano privado não aparece na listagem pública e só
-- pode ser assinado por um convite (link de assinatura) com limite de usos.

ALTER TABLE plans ADD COLUMN IF NOT EXISTS is_private BOOLEAN NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS plan_invites (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    token VARCHAR(64) NOT NULL UNIQUE,              -- vai no link enviado ao cliente
    plan_id UUID NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
    max_uses INT NOT NULL DEFAULT 1,
    used_count INT NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ,                         -- NULL = não expira
    revoked_at TIMESTAMPTZ,                         -- preenchido ao revogar o link
    note VARCHAR(255),                              -- ex: nome do cliente
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT plan_invites_max_uses_positive CHECK (max_uses > 0),
    CONSTRAINT plan_invites_used_count_range CHECK (used_count >= 0 AND used_count <= max_uses)
);

CREATE INDEX IF NOT EXISTS idx_plan_invites_plan_id ON plan_invites (plan_id);

-- +goose Down
DROP TABLE IF EXISTS plan_invites;
ALTER TABLE plans DROP COLUMN IF EXISTS is_private;
