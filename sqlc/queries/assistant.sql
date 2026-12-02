-- Consultas usadas pela Bia (assistente de IA). Só leitura.

-- name: AssistantSearchProducts :many
-- Busca produtos/variações por nome, modelo, cor, tamanho, categoria ou código
-- de barras e traz, por variação, o estoque, os preços e as vendas no período.
-- Todas as palavras da busca precisam casar (plainto_tsquery faz AND), sem
-- diferenciar acentos nem plural (config portuguese_unaccent, migração 000068).
WITH matched AS (
    SELECT p.id
    FROM products p
        LEFT JOIN product_categories c ON c.id = p.category_id
    WHERE p.company_id = @company_id
        AND p.deleted_at IS NULL
        AND (
            to_tsvector(
                'portuguese_unaccent',
                concat_ws(' ', p.name, p.model_name, p.color, p.size, c.name, p.description)
            ) @@ plainto_tsquery('portuguese_unaccent', @search::TEXT)
            OR p.name ILIKE '%' || @search::TEXT || '%'
            OR p.model_name ILIKE '%' || @search::TEXT || '%'
            OR p.barcode = @search::TEXT
        )
    ORDER BY lower(COALESCE(p.model_name, p.name)), p.color, p.size, p.id
    LIMIT sqlc.arg(max_results)::INT
),
sold AS (
    SELECT si.product_id,
        SUM(si.quantity)::INT AS quantity,
        SUM(si.quantity * si.unit_price - COALESCE(si.discount, 0))::FLOAT AS net,
        SUM(si.quantity * COALESCE(si.unit_cost, p.cost_price))::FLOAT AS cost
    FROM sale_items si
        INNER JOIN sales s ON s.id = si.sale_id
        INNER JOIN products p ON p.id = si.product_id
    WHERE si.product_id IN (SELECT id FROM matched)
        AND s.company_id = @company_id -- defesa em profundidade: nunca misturar empresas
        AND s.deleted_at IS NULL
        AND s.status <> 'canceled'
        AND s.sale_at >= (@start_date::date)::timestamp AT TIME ZONE @tz::text
        AND s.sale_at < (@end_date::date)::timestamp AT TIME ZONE @tz::text
    GROUP BY si.product_id
),
last_sale AS (
    SELECT si.product_id,
        MAX(s.sale_at)::TIMESTAMPTZ AS sale_at
    FROM sale_items si
        INNER JOIN sales s ON s.id = si.sale_id
    WHERE si.product_id IN (SELECT id FROM matched)
        AND s.company_id = @company_id -- defesa em profundidade: nunca misturar empresas
        AND s.deleted_at IS NULL
        AND s.status <> 'canceled'
    GROUP BY si.product_id
)
SELECT p.id,
    p.name::TEXT AS name,
    COALESCE(p.model_name, '')::TEXT AS model_name,
    COALESCE(p.color, '')::TEXT AS color,
    COALESCE(p.size, '')::TEXT AS size,
    COALESCE(p.barcode, '')::TEXT AS barcode,
    COALESCE(c.name, 'Sem categoria')::TEXT AS category_name,
    p.unit::TEXT AS unit,
    p.sell_in_bulk,
    COALESCE(p.quantity, 0)::INT AS quantity,
    COALESCE(p.cost_price, 0)::FLOAT AS cost_price,
    COALESCE(p.sale_price, 0)::FLOAT AS sale_price,
    COALESCE(sold.quantity, 0)::INT AS sold_quantity,
    COALESCE(sold.net, 0)::FLOAT AS sold_net,
    COALESCE(sold.cost, 0)::FLOAT AS sold_cost,
    last_sale.sale_at AS last_sale_at
FROM matched m
    INNER JOIN products p ON p.id = m.id
    LEFT JOIN product_categories c ON c.id = p.category_id
    LEFT JOIN sold ON sold.product_id = p.id
    LEFT JOIN last_sale ON last_sale.product_id = p.id
ORDER BY lower(COALESCE(p.model_name, p.name)), p.color, p.size, p.id;

-- name: InsertAssistantInteraction :one
INSERT INTO assistant_interactions (
    company_id, user_id, question, answer, tools, model, error,
    duration_ms, rounds, prompt_tokens, cached_tokens, output_tokens
) VALUES (
    @company_id, sqlc.narg(user_id), @question, @answer, @tools, @model, sqlc.narg(error),
    @duration_ms, @rounds, @prompt_tokens, @cached_tokens, @output_tokens
)
RETURNING id;

-- name: SetAssistantFeedback :execrows
-- Só quem fez a pergunta (na mesma empresa) avalia a resposta. Pode trocar o voto.
UPDATE assistant_interactions
SET feedback = @feedback,
    feedback_comment = sqlc.narg(feedback_comment),
    feedback_at = CURRENT_TIMESTAMP
WHERE id = @id
    AND company_id = @company_id
    AND user_id = @user_id;
