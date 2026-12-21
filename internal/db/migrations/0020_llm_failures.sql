-- 0020: Store failed LLM generation attempts for investigation.
-- Each row captures the original prompt and all intermediate outputs/errors
-- from a single request that exhausted its retry budget.

CREATE TABLE IF NOT EXISTS llm_failures (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    prompt      TEXT NOT NULL,
    attempts    JSONB NOT NULL DEFAULT '[]'::jsonb,
    final_error TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS llm_failures_created_at_idx ON llm_failures (created_at DESC);