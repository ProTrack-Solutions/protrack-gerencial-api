-- name: GetLabelTemplate :one
SELECT * FROM label_templates
WHERE company_id = $1;

-- name: UpsertLabelTemplate :exec
INSERT INTO label_templates (company_id, config, logo)
VALUES ($1, $2, $3)
ON CONFLICT (company_id)
DO UPDATE SET config = EXCLUDED.config, logo = EXCLUDED.logo, updated_at = NOW();

-- name: DeleteLabelTemplate :exec
DELETE FROM label_templates
WHERE company_id = $1;
