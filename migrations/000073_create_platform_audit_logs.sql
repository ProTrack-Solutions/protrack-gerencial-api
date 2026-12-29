-- +goose Up
-- Painel da plataforma (protrack-adm-web): toda alteração feita pelo grupo
-- /platform fica registrada aqui, gravada pelo AuditMiddleware.
CREATE TABLE IF NOT EXISTS platform_audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id UUID NOT NULL,                 -- platform_admins.id (sem FK: o histórico fica se o admin sair)
    action VARCHAR(120) NOT NULL,           -- "PUT /companies/:id"
    path VARCHAR(255) NOT NULL,             -- caminho real da requisição
    target_id UUID,                         -- id do recurso alterado, quando a rota tem um
    payload TEXT,                           -- corpo da requisição, sem senhas/tokens
    status_code INT NOT NULL,
    ip VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_platform_audit_logs_created_at ON platform_audit_logs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_platform_audit_logs_target ON platform_audit_logs (target_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_platform_audit_logs_actor ON platform_audit_logs (actor_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS platform_audit_logs;
