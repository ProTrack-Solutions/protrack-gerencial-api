-- name: CreateGoal :one
-- Metas de vendas (empresa e por vendedor). O realizado é calculado em
-- GetGoalSalesTotalsByUser a partir das vendas; nada de progresso é gravado.
INSERT INTO goals (company_id, user_id, metric, period_start, period_end, target_value, notes, created_by)
VALUES (@company_id, sqlc.narg(user_id), @metric, @period_start, @period_end, @target_value, sqlc.narg(notes), @created_by)
RETURNING id;

-- name: UpdateGoal :execrows
UPDATE goals
SET target_value = @target_value,
    notes = sqlc.narg(notes),
    updated_by = @updated_by,
    updated_at = CURRENT_TIMESTAMP
WHERE id = @id
    AND company_id = @company_id;

-- name: DeleteGoal :execrows
DELETE FROM goals
WHERE id = @id
    AND company_id = @company_id;

-- name: GetGoal :one
SELECT g.id,
    g.user_id,
    COALESCE(u.name, '')::TEXT AS user_name,
    g.metric::TEXT AS metric,
    g.period_start,
    g.period_end,
    g.target_value::FLOAT AS target_value,
    g.notes,
    g.created_at,
    g.updated_at
FROM goals g
    LEFT JOIN users u ON u.id = g.user_id
WHERE g.id = @id
    AND g.company_id = @company_id;

-- name: ListGoals :many
-- Metas que começam em [start_date, end_date). Filtros opcionais: escopo
-- ('company' ou 'user') e usuário.
SELECT g.id,
    g.user_id,
    COALESCE(u.name, '')::TEXT AS user_name,
    g.metric::TEXT AS metric,
    g.period_start,
    g.period_end,
    g.target_value::FLOAT AS target_value,
    g.notes,
    g.created_at,
    g.updated_at
FROM goals g
    LEFT JOIN users u ON u.id = g.user_id
WHERE g.company_id = @company_id
    AND g.period_start >= @start_date::date
    AND g.period_start < @end_date::date
    AND (
        sqlc.narg(scope)::text IS NULL
        OR (sqlc.narg(scope)::text = 'company' AND g.user_id IS NULL)
        OR (sqlc.narg(scope)::text = 'user' AND g.user_id IS NOT NULL)
    )
    AND (sqlc.narg(user_id)::uuid IS NULL OR g.user_id = sqlc.narg(user_id)::uuid)
ORDER BY g.period_start,
    (g.user_id IS NOT NULL),
    u.name,
    g.metric;

-- name: GetGoalCompanyUser :one
-- Usuário ativo (não excluído) da empresa, para validar o dono da meta
SELECT id,
    name
FROM users
WHERE id = @id
    AND company_id = @company_id
    AND deleted_at IS NULL;

-- name: ListGoalCompanyUsers :many
-- Usuários da empresa que aparecem no acompanhamento de metas
SELECT id,
    name,
    role
FROM users
WHERE company_id = @company_id
    AND deleted_at IS NULL
    AND status = 'ACTIVE'
ORDER BY name;

-- name: GetGoalCompanyTimezone :one
SELECT COALESCE(NULLIF(timezone, ''), 'America/Sao_Paulo')::TEXT AS timezone
FROM companies
WHERE id = @company_id;

-- name: GetGoalSalesTotalsByUser :many
-- Realizado por vendedor (sales.created_by) em [start_date, end_date) no fuso
-- da empresa. Vendas canceladas (deleted_at ou status 'canceled') não contam.
-- Devoluções entram pela data da devolução e saem do faturamento do vendedor
-- da venda original. A venda gerada numa troca entra no faturamento (o valor
-- devolvido já foi descontado), mas não conta como venda nova na quantidade.
WITH sold AS (
    SELECT s.created_by AS user_id,
        COUNT(*) FILTER (
            WHERE NOT EXISTS (
                    SELECT 1
                    FROM sale_returns x
                    WHERE x.exchange_sale_id = s.id
                )
        ) AS sales_count,
        SUM(s.total_amount) AS gross
    FROM sales s
    WHERE s.company_id = @company_id
        AND s.deleted_at IS NULL
        AND s.status <> 'canceled'
        AND s.sale_at >= (@start_date::date)::timestamp AT TIME ZONE @tz::text
        AND s.sale_at < (@end_date::date)::timestamp AT TIME ZONE @tz::text
    GROUP BY s.created_by
),
returned AS (
    SELECT os.created_by AS user_id,
        SUM(sr.returned_total) AS total
    FROM sale_returns sr
        INNER JOIN sales os ON os.id = sr.sale_id
    WHERE sr.company_id = @company_id
        AND sr.created_at >= (@start_date::date)::timestamp AT TIME ZONE @tz::text
        AND sr.created_at < (@end_date::date)::timestamp AT TIME ZONE @tz::text
    GROUP BY os.created_by
)
SELECT COALESCE(sold.user_id, returned.user_id)::uuid AS user_id,
    COALESCE(sold.sales_count, 0)::INT AS sales_count,
    COALESCE(sold.gross, 0)::FLOAT AS gross_revenue,
    COALESCE(returned.total, 0)::FLOAT AS returned_amount
FROM sold
    FULL OUTER JOIN returned ON returned.user_id = sold.user_id;
