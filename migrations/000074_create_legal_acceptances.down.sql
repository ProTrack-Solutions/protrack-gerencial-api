ALTER TABLE companies DROP COLUMN IF EXISTS anonymized_at;
ALTER TABLE customers DROP COLUMN IF EXISTS anonymized_at;
ALTER TABLE users DROP COLUMN IF EXISTS anonymized_at;
DROP TABLE IF EXISTS legal_acceptances;
