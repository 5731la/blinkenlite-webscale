-- 0002_seed_presets: curated gallery seeds.
-- Each code is a raw anarchy pattern authored in x ∈ [0, W), y ∈ [0, H) space
-- (the composer maps the strip index onto that grid before evaluation).
-- Patterns are infinite animations: every one consumes `time` so frames differ
-- forever. Identifiers are lowercase (runtime registers only lowercase
-- x/y/time/random); no NUL bytes; ≤64 KiB each.
--
-- Language notes: `if` is a STATEMENT, not an expression — conditionals use
-- boolean arithmetic instead: comparisons yield 1.0/0.0, combinable with
-- && / || / !, multiplied into range selectors like `a * cond + b * (1 - cond)`.

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('rainbow-cycle', 'Rainbow Cycle', 'color,rainbow,wave', 'repeat', 56,
$prog$
// rainbow cycle: hue wheel rotates with time; per-column offset spreads it.
// phase cycles 0..26; three band selectors pick r/g/b ramps via boolean math.
phase = (time * 0.02 + ((x * 4 + y * 8) % 26)) % 26;
bandA = (phase < 9) && (phase >= 0);
bandB = (phase >= 9) && (phase < 17);
r = (255 * bandA + (25 - phase) * 32 * bandB) & 255;
g = (phase * 32 * bandA + 255 * bandB + (phase - 17) * 32 * (1 - bandA - bandB)) & 255;
b = ((phase - 9) * 32 * bandB + 255 * (1 - bandA - bandB)) & 255;
$prog$)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('plasma', 'Plasma', 'classic,sin,colorful', 'repeat', 56,
$prog$
// plasma: interference of two sine fields drifting with time.
v1 = sin(x * 0.3 + time * 0.05) * 127;
v2 = sin((y * 0.4 - x * 0.2) + time * 0.03) * 127;
v = v1 + v2;
r = sin(v * 0.05) * 127 + 128;
g = sin(v * 0.05 + 2) * 127 + 128;
b = sin(v * 0.05 + 4) * 127 + 128;
$prog$)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('scanlines', 'Scanlines', 'retro,crt,sweep', 'repeat', 56,
$prog$
// scanlines: bright bar sweeps down the grid; faint shimmer elsewhere.
bar = abs(((time * 0.1) % 40) - y);
glow = (255 - bar * 40) * (bar < 4);
flicker_seed = ((x * 251 + time * 253) & 16383);
flicker = (((flicker_seed ^ (flicker_seed >> 3)) * 131) & 63) / 63 * 20;
r = glow;
g = glow;
b = glow + flicker;
$prog$)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('sparkle', 'Sparkle', 'random,twinkle,party', 'repeat', 56,
$prog$
// sparkle: rare random flashes fading out over each pulse window.
// Uses xorshift-style hash with SMALL multipliers (<256) to stay within
// exact f32 arithmetic (all intermediates < 2^24). Higher-power chains
// would lose low bits due to f32 mantissa limitation.
pulse = ((time * 0.05) % 1.0);
s = ((x * 251 + time * 253) & 16383);
s = ((s * 257 + 127) & 16383);
s = ((s * 259 + 89) & 16383);
spark = (((s ^ (s >> 3)) * 131) & 255) / 255;
twinkle = spark ** 8;
lum = twinkle * (1.0 - pulse) * 255;
r = lum;
g = lum * 0.8;
b = lum;
$prog$)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('gradient-wash', 'Gradient Wash', 'gradient,slow,ambient', 'scroll_right', 56,
$prog$
// gradient wash: slow diagonal hue drift across the grid.
hue = (x * 0.05 + y * 0.05 + time * 0.01) % 6;
segA = hue < 2;
segB = (hue >= 2) && (hue < 4);
segC = hue >= 4;
r = hue * 127 * segA + (255 - (hue - 2) * 127) * segB;
g = (hue - 2) * 127 * segB + (255 - (hue - 4) * 127) * segC;
b = (hue - 4) * 127 * segC;
$prog$)
ON CONFLICT (slug) DO NOTHING;

