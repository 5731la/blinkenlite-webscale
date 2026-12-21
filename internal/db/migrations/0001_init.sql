-- 0001_init: base schema for blinkenlite-webscale.
-- Applied automatically at startup by internal/db; tracked in schema_migrations.

CREATE TABLE IF NOT EXISTS presets (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug       TEXT UNIQUE NOT NULL,          -- url-safe identifier used in URLs
    name       TEXT NOT NULL,                 -- display name (original casing preserved)
    code       TEXT NOT NULL,                 -- raw anarchy pattern, max 64 KiB (enforced app-side)
    tags       TEXT NOT NULL DEFAULT '',      -- comma-separated tags (simple for v1)
    mode       TEXT NOT NULL DEFAULT 'repeat',-- repeat | scroll_left | scroll_right | shimmy
    grid_width INT NOT NULL DEFAULT 56,       -- virtual grid width, 1..1024
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS presets_mode_idx ON presets (mode);
CREATE INDEX IF NOT EXISTS presets_updated_at_idx ON presets (updated_at DESC);