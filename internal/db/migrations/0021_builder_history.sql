-- 0021_builder_history: track every anarchy program generated in the visual builder.
-- Not exposed to frontend yet; stored for future recall / analytics / debugging.

CREATE TABLE IF NOT EXISTS builder_history (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code       TEXT NOT NULL,                 -- the raw anarchy source as submitted
    prompt     TEXT NOT NULL DEFAULT '',      -- optional natural-language request that produced it
    mode       TEXT NOT NULL DEFAULT 'repeat',-- loop mode selected in Builder
    strip_len  INT  NOT NULL DEFAULT 50,      -- LED count at time of generation
    speed_mult REAL NOT NULL DEFAULT 1.0,     -- speed multiplier applied
    wrap_mode  TEXT NOT NULL DEFAULT 'repeat',-- repeat | bounce
    color_corrected BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS builder_history_created_at_idx ON builder_history (created_at DESC);