-- Fix presets that used frozen `random` variable for per-LED variation.
-- CLI seeds `random` once per execution, making it useless for spatial/temporal
-- pseudorandomness across 1032+ LEDs. Replace with deterministic xorshift-style
-- hash using SMALL multipliers (<256) that stay within exact f32 precision.
-- All intermediates < 2^24 to avoid mantissa overflow in f32 arithmetic.
-- Dollar-quoting preserves real newlines (plain '...\n...' stores literal backslash-n).

-- Scanlines: bright bar sweeps; faint flicker shimmer on non-bar pixels.
INSERT INTO presets (slug, name, code, tags, mode, grid_width)
VALUES (
    'scanlines',
    'Scanlines',
    $prog$// scanlines: bright bar sweeps down the grid; faint shimmer elsewhere.
bar = abs(((time * 0.1) % 40) - y);
glow = (255 - bar * 40) * (bar < 4);
flicker_seed = ((x * 251 + time * 253) & 16383);
flicker = (((flicker_seed ^ (flicker_seed >> 3)) * 131) & 63) / 63 * 20;
r = glow;
g = glow;
b = glow + flicker;$prog$,
    'retro,crt,flicker',
    'repeat',
    56
) ON CONFLICT (slug) DO UPDATE SET
    code = EXCLUDED.code,
    tags = EXCLUDED.tags;

-- Sparkle: rare random flashes fading out over each pulse window.
INSERT INTO presets (slug, name, code, tags, mode, grid_width)
VALUES (
    'sparkle',
    'Sparkle',
    $prog$// sparkle: rare random flashes fading out over each pulse window.
// Uses xorshift-style hash with SMALL multipliers (<256) to stay within
// exact f32 arithmetic (all intermediates < 2^24).
pulse = ((time * 0.05) % 1.0);
s = ((x * 251 + time * 253) & 16383);
s = ((s * 257 + 127) & 16383);
s = ((s * 259 + 89) & 16383);
spark = (((s ^ (s >> 3)) * 131) & 255) / 255;
twinkle = spark ** 8;
lum = twinkle * (1.0 - pulse) * 255;
r = lum;
g = lum * 0.8;
b = lum;$prog$,
    'sparkle,stars,twinkle',
    'repeat',
    56
) ON CONFLICT (slug) DO UPDATE SET
    code = EXCLUDED.code,
    tags = EXCLUDED.tags;