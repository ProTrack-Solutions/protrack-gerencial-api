-- +goose Up
-- Padroniza os dados já gravados com as mesmas regras do pacote
-- internal/adapters/normalize, que passou a tratar tudo antes de salvar:
--   texto  -> sem espaços nas pontas e sem espaços repetidos
--   email  -> sem espaços e minúsculo
--   CPF/CNPJ/CEP -> só dígitos
--   telefone -> só dígitos com DDI 55 (10/11 dígitos ganham o 55)
--   UF -> maiúsculo
--
-- Colunas com UNIQUE: a linha só é alterada se o valor normalizado não colidir
-- com outra linha no mesmo escopo. As que colidiriam (cadastros duplicados que
-- só diferem na formatação) ficam como estão, para revisão manual.
--
-- Campos opcionais que ficarem vazios viram NULL, igual ao que a API grava.


-- +goose StatementBegin
CREATE FUNCTION pg_temp.norm_text(v text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
    SELECT btrim(regexp_replace(v, '[\s ]+', ' ', 'g'))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION pg_temp.norm_email(v text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
    SELECT lower(regexp_replace(v, '[\s ]+', '', 'g'))
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION pg_temp.norm_digits(v text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
    SELECT regexp_replace(v, '\D', '', 'g')
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION pg_temp.norm_code(v text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
    SELECT regexp_replace(v, '[\s ]+', '', 'g')
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION pg_temp.norm_phone(v text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE
        WHEN length(d) IN (10, 11) THEN '55' || d
        ELSE d
    END
    FROM (SELECT ltrim(regexp_replace(v, '\D', '', 'g'), '0') AS d) s
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION pg_temp.norm_uf(v text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE
        WHEN char_length(t) = 2 THEN upper(t)
        ELSE t
    END
    FROM (SELECT pg_temp.norm_text(v) AS t) s
$$;
-- +goose StatementEnd

-- ─── companies ───────────────────────────────────────────────────────────────
UPDATE companies SET
    name                 = pg_temp.norm_text(name),
    trade_name           = NULLIF(pg_temp.norm_text(trade_name), ''),
    email                = NULLIF(pg_temp.norm_email(email), ''),
    phone                = NULLIF(pg_temp.norm_phone(phone), ''),
    website              = NULLIF(pg_temp.norm_code(website), ''),
    address_street       = NULLIF(pg_temp.norm_text(address_street), ''),
    address_number       = NULLIF(pg_temp.norm_text(address_number), ''),
    address_complement   = NULLIF(pg_temp.norm_text(address_complement), ''),
    address_neighborhood = NULLIF(pg_temp.norm_text(address_neighborhood), ''),
    address_city         = NULLIF(pg_temp.norm_text(address_city), ''),
    address_state        = NULLIF(pg_temp.norm_uf(address_state), ''),
    address_zipcode      = NULLIF(pg_temp.norm_digits(address_zipcode), ''),
    address_country      = NULLIF(pg_temp.norm_text(address_country), '');

-- document é UNIQUE global
WITH n AS (
    SELECT id, NULLIF(pg_temp.norm_digits(document), '') AS v,
           count(*) OVER (PARTITION BY NULLIF(pg_temp.norm_digits(document), '')) AS dup
    FROM companies
    WHERE document IS NOT NULL
)
UPDATE companies c SET document = n.v
FROM n
WHERE c.id = n.id AND n.dup = 1 AND c.document IS DISTINCT FROM n.v;

-- ─── users ───────────────────────────────────────────────────────────────────
UPDATE users SET name = pg_temp.norm_text(name);

-- email é UNIQUE global
WITH n AS (
    SELECT id, pg_temp.norm_email(email) AS v,
           count(*) OVER (PARTITION BY pg_temp.norm_email(email)) AS dup
    FROM users
)
UPDATE users u SET email = n.v
FROM n
WHERE u.id = n.id AND n.dup = 1 AND u.email IS DISTINCT FROM n.v;

-- username é UNIQUE global
WITH n AS (
    SELECT id, NULLIF(pg_temp.norm_code(username), '') AS v,
           count(*) OVER (PARTITION BY NULLIF(pg_temp.norm_code(username), '')) AS dup
    FROM users
    WHERE username IS NOT NULL
)
UPDATE users u SET username = n.v
FROM n
WHERE u.id = n.id AND n.dup = 1 AND u.username IS DISTINCT FROM n.v;

-- ─── platform_admins ─────────────────────────────────────────────────────────
UPDATE platform_admins SET name = pg_temp.norm_text(name);

WITH n AS (
    SELECT id, pg_temp.norm_email(email) AS v,
           count(*) OVER (PARTITION BY pg_temp.norm_email(email)) AS dup
    FROM platform_admins
)
UPDATE platform_admins p SET email = n.v
FROM n
WHERE p.id = n.id AND n.dup = 1 AND p.email IS DISTINCT FROM n.v;

-- ─── customers ───────────────────────────────────────────────────────────────
UPDATE customers SET
    full_name            = pg_temp.norm_text(full_name),
    rg                   = NULLIF(pg_temp.norm_text(rg), ''),
    marital_status       = NULLIF(pg_temp.norm_text(marital_status), ''),
    whatsapp             = NULLIF(pg_temp.norm_phone(whatsapp), ''),
    mobile_phone         = NULLIF(pg_temp.norm_phone(mobile_phone), ''),
    home_phone           = NULLIF(pg_temp.norm_phone(home_phone), ''),
    address_street       = NULLIF(pg_temp.norm_text(address_street), ''),
    address_number       = NULLIF(pg_temp.norm_text(address_number), ''),
    address_complement   = NULLIF(pg_temp.norm_text(address_complement), ''),
    address_neighborhood = NULLIF(pg_temp.norm_text(address_neighborhood), ''),
    address_city         = NULLIF(pg_temp.norm_text(address_city), ''),
    address_state        = NULLIF(pg_temp.norm_uf(address_state), ''),
    address_zipcode      = NULLIF(pg_temp.norm_digits(address_zipcode), ''),
    address_country      = NULLIF(pg_temp.norm_text(address_country), '');

-- UNIQUE (company_id, cpf)
WITH n AS (
    SELECT id, pg_temp.norm_digits(cpf) AS v,
           count(*) OVER (PARTITION BY company_id, pg_temp.norm_digits(cpf)) AS dup
    FROM customers
)
UPDATE customers c SET cpf = n.v
FROM n
WHERE c.id = n.id AND n.dup = 1 AND c.cpf IS DISTINCT FROM n.v;

-- UNIQUE (company_id, email)
WITH n AS (
    SELECT id, pg_temp.norm_email(email) AS v,
           count(*) OVER (PARTITION BY company_id, pg_temp.norm_email(email)) AS dup
    FROM customers
)
UPDATE customers c SET email = n.v
FROM n
WHERE c.id = n.id AND n.dup = 1 AND c.email IS DISTINCT FROM n.v;

-- ─── vendors ─────────────────────────────────────────────────────────────────
UPDATE vendors SET
    name           = pg_temp.norm_text(name),
    tax_id         = NULLIF(pg_temp.norm_digits(tax_id), ''),
    email          = NULLIF(pg_temp.norm_email(email), ''),
    phone          = NULLIF(pg_temp.norm_phone(phone), ''),
    postal_code    = NULLIF(pg_temp.norm_digits(postal_code), ''),
    address_line_1 = NULLIF(pg_temp.norm_text(address_line_1), ''),
    address_line_2 = NULLIF(pg_temp.norm_text(address_line_2), ''),
    number         = NULLIF(pg_temp.norm_text(number), ''),
    neighborhood   = NULLIF(pg_temp.norm_text(neighborhood), ''),
    city           = NULLIF(pg_temp.norm_text(city), ''),
    state          = NULLIF(pg_temp.norm_uf(state), ''),
    country        = NULLIF(pg_temp.norm_text(country), '');

-- ─── sales ───────────────────────────────────────────────────────────────────
UPDATE sales SET buyer_document = NULLIF(pg_temp.norm_digits(buyer_document), '')
WHERE buyer_document IS NOT NULL
  AND buyer_document IS DISTINCT FROM NULLIF(pg_temp.norm_digits(buyer_document), '');

-- ─── products ────────────────────────────────────────────────────────────────
UPDATE products SET
    name       = pg_temp.norm_text(name),
    model_name = NULLIF(pg_temp.norm_text(model_name), ''),
    color      = NULLIF(pg_temp.norm_text(color), ''),
    barcode    = NULLIF(pg_temp.norm_code(barcode), '')
WHERE name IS DISTINCT FROM pg_temp.norm_text(name)
   OR model_name IS DISTINCT FROM NULLIF(pg_temp.norm_text(model_name), '')
   OR color IS DISTINCT FROM NULLIF(pg_temp.norm_text(color), '')
   OR barcode IS DISTINCT FROM NULLIF(pg_temp.norm_code(barcode), '');

-- ─── nomes com UNIQUE (company_id, name) ─────────────────────────────────────
WITH n AS (
    SELECT id, pg_temp.norm_text(name) AS v,
           count(*) OVER (PARTITION BY company_id, pg_temp.norm_text(name)) AS dup
    FROM departments
)
UPDATE departments d SET name = n.v
FROM n
WHERE d.id = n.id AND n.dup = 1 AND d.name IS DISTINCT FROM n.v;

WITH n AS (
    SELECT id, pg_temp.norm_text(name) AS v,
           count(*) OVER (PARTITION BY company_id, pg_temp.norm_text(name)) AS dup
    FROM product_categories
)
UPDATE product_categories pc SET name = n.v
FROM n
WHERE pc.id = n.id AND n.dup = 1 AND pc.name IS DISTINCT FROM n.v;

WITH n AS (
    SELECT id, pg_temp.norm_text(name) AS v,
           count(*) OVER (PARTITION BY company_id, pg_temp.norm_text(name)) AS dup
    FROM bill_categories
)
UPDATE bill_categories bc SET name = n.v
FROM n
WHERE bc.id = n.id AND n.dup = 1 AND bc.name IS DISTINCT FROM n.v;

-- ─── nomes sem UNIQUE ────────────────────────────────────────────────────────
UPDATE payment_methods SET name = pg_temp.norm_text(name)
WHERE name IS DISTINCT FROM pg_temp.norm_text(name);

UPDATE cash_registers SET name = pg_temp.norm_text(name)
WHERE name IS DISTINCT FROM pg_temp.norm_text(name);

-- +goose Down
-- Irreversível: a formatação original (máscaras, espaços, maiúsculas) não foi
-- guardada. Os dados normalizados continuam válidos com a versão anterior da API.
SELECT 1;
