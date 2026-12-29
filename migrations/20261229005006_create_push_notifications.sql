-- +goose Up
-- Notificações push do app. Um token por usuário: o app só aceita uma sessão
-- por usuário, então o aparelho do último login substitui o anterior.
CREATE TABLE IF NOT EXISTS user_push_tokens (
    user_id    UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    token      VARCHAR(255) NOT NULL UNIQUE,
    platform   VARCHAR(16) NOT NULL CHECK (platform IN ('ios', 'android')),
    -- Sessão do app (sid do JWT) que registrou o aparelho: o push só sai
    -- enquanto ela for a sessão ativa.
    session_id VARCHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Quando o aviso foi enviado por push; NULL = ainda não enviado.
ALTER TABLE announcements ADD COLUMN IF NOT EXISTS push_sent_at TIMESTAMPTZ NULL;

-- Avisos que já estavam no ar não viram notificação; os agendados, sim.
UPDATE announcements SET push_sent_at = NOW() WHERE starts_at <= NOW() AND push_sent_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_announcements_push_pending ON announcements (starts_at)
    WHERE push_sent_at IS NULL AND is_active AND deleted_at IS NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_announcements_push_pending;
ALTER TABLE announcements DROP COLUMN IF EXISTS push_sent_at;
DROP TABLE IF EXISTS user_push_tokens;
