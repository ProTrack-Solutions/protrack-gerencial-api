-- name: CreatePlanInvite :one
INSERT INTO plan_invites (token, plan_id, max_uses, expires_at, note)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetPlanInviteByToken :one
SELECT * FROM plan_invites WHERE token = $1;

-- name: ListPlanInvites :many
SELECT * FROM plan_invites
WHERE (sqlc.narg('plan_id')::uuid IS NULL OR plan_id = sqlc.narg('plan_id')::uuid)
ORDER BY created_at DESC;

-- Reserva um uso do convite de forma atômica: só incrementa se o convite
-- ainda é válido, então dois cadastros simultâneos não passam do limite.
-- name: ReservePlanInvite :one
UPDATE plan_invites
SET used_count = used_count + 1, updated_at = NOW()
WHERE token = $1
  AND revoked_at IS NULL
  AND (expires_at IS NULL OR expires_at > NOW())
  AND used_count < max_uses
RETURNING *;

-- Devolve o uso reservado quando o cadastro falha depois da reserva.
-- name: ReleasePlanInvite :exec
UPDATE plan_invites
SET used_count = used_count - 1, updated_at = NOW()
WHERE id = $1 AND used_count > 0;

-- name: RevokePlanInvite :execrows
UPDATE plan_invites
SET revoked_at = NOW(), updated_at = NOW()
WHERE id = $1 AND revoked_at IS NULL;
