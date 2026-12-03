-- Consultas do painel adm (grupo /platform, protrack-adm-web).

-- Todos os planos, inclusive desativados e privados.
-- name: PlatformListAllPlans :many
SELECT * FROM plans ORDER BY active DESC, price_cents ASC;

-- name: PlatformGetAdminByID :one
SELECT id, name, email FROM platform_admins
WHERE id = $1 AND deleted_at IS NULL;

-- name: PlatformCreatePlanFeature :one
INSERT INTO plan_features (plan_id, name, is_enabled, display_order, feature_key, limit_value)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: PlatformUpdatePlanFeature :one
UPDATE plan_features
SET name = $3, is_enabled = $4, display_order = $5, feature_key = $6, limit_value = $7, updated_at = NOW()
WHERE id = $1 AND plan_id = $2
RETURNING *;

-- name: PlatformDeletePlanFeature :execrows
DELETE FROM plan_features WHERE id = $1 AND plan_id = $2;
