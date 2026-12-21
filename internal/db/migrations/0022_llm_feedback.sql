-- Store user feedback on LLM-generated anarchy code for future prompt improvement.
-- Captures the full context needed to reconstruct what was asked and what was produced.
CREATE TABLE IF NOT EXISTS llm_feedback (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    -- User's original natural-language prompt sent to the LLM
    user_prompt     TEXT         NOT NULL,
    -- The complete system+user messages array sent to the model (JSON-serialized)
    full_messages   JSONB        NOT NULL,
    -- The raw output from the model before validation
    raw_output      TEXT         NOT NULL,
    -- Validated/corrected code that was ultimately displayed or sent
    final_code      TEXT,
    -- User's rating: thumbs up or down
    rating          SMALLINT     NOT NULL CHECK (rating IN (-1, 1)),
    -- Optional free-text comment explaining why they liked/disliked it
    comment         TEXT
);

CREATE INDEX idx_llm_feedback_created_at ON llm_feedback (created_at DESC);
CREATE INDEX idx_llm_feedback_rating ON llm_feedback (rating);