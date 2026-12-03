-- Registro de uso da Bia (assistente de IA): uma linha por pergunta, com a
-- resposta, as ferramentas consultadas, números de desempenho e o feedback
-- (👍/👎) do usuário. Serve para medir qualidade e velocidade e para saber o
-- que os clientes perguntam.
CREATE TABLE IF NOT EXISTS assistant_interactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id UUID NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    user_id UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    question TEXT NOT NULL,
    answer TEXT NOT NULL DEFAULT '',
    -- [{"name": "...", "arguments": {...}, "error": "..."}]
    tools JSONB NOT NULL DEFAULT '[]'::jsonb,
    model VARCHAR(100) NOT NULL DEFAULT '',
    error TEXT NULL,
    duration_ms INT NOT NULL DEFAULT 0,
    rounds INT NOT NULL DEFAULT 0,
    prompt_tokens INT NOT NULL DEFAULT 0,
    cached_tokens INT NOT NULL DEFAULT 0,
    output_tokens INT NOT NULL DEFAULT 0,
    -- 1 = 👍, -1 = 👎, NULL = sem avaliação
    feedback SMALLINT NULL CHECK (feedback IN (-1, 1)),
    feedback_comment TEXT NULL,
    feedback_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_assistant_interactions_company
    ON assistant_interactions (company_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_assistant_interactions_feedback
    ON assistant_interactions (company_id, feedback)
    WHERE feedback IS NOT NULL;
