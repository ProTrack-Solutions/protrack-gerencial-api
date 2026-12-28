-- name: ReleasePushToken :exec
-- O aparelho trocou de usuário: o token sai da conta anterior.
DELETE FROM user_push_tokens
WHERE token = $1 AND user_id <> $2;

-- name: UpsertPushToken :exec
INSERT INTO user_push_tokens (user_id, token, platform, session_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id) DO UPDATE
SET token = EXCLUDED.token,
    platform = EXCLUDED.platform,
    session_id = EXCLUDED.session_id,
    updated_at = NOW();

-- name: DeletePushTokens :exec
DELETE FROM user_push_tokens
WHERE token = ANY(sqlc.arg(tokens)::text[]);

-- name: ListPushTokensByCompanies :many
SELECT u.company_id, t.user_id, t.token, t.session_id
FROM user_push_tokens t
JOIN users u ON u.id = t.user_id
WHERE u.company_id = ANY(sqlc.arg(company_ids)::uuid[])
    AND u.status = 'ACTIVE'
    AND u.deleted_at IS NULL;

-- name: ClaimAnnouncementsToPush :many
-- Reserva os avisos que entraram no ar e ainda não foram notificados. O SKIP
-- LOCKED impede que duas instâncias da API enviem o mesmo aviso. O limite de
-- 24h evita notificar aviso velho depois de uma parada longa.
WITH due AS (
    SELECT id
    FROM announcements
    WHERE push_sent_at IS NULL
        AND is_active
        AND deleted_at IS NULL
        AND starts_at <= NOW()
        AND (expires_at IS NULL OR expires_at > NOW())
        AND GREATEST(starts_at, created_at) > NOW() - INTERVAL '24 hours'
    ORDER BY starts_at
    LIMIT 500
    FOR UPDATE SKIP LOCKED
)
UPDATE announcements a
SET push_sent_at = NOW()
FROM due
WHERE a.id = due.id
RETURNING a.id, a.company_id, a.title, a.content, a.type;

-- name: ReleaseAnnouncementsPush :exec
-- Devolve os avisos para a fila quando nenhum envio foi aceito.
UPDATE announcements
SET push_sent_at = NULL
WHERE id = ANY(sqlc.arg(ids)::uuid[]);
