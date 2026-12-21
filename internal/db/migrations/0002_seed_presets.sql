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
r = 255 * bandA + (25 - phase) * 32 * bandB;
g = phase * 32 * bandA + 255 * bandB + (phase - 17) * 32 * (1 - bandA - bandB);
b = (phase - 9) * 32 * bandB + 255 * (1 - bandA - bandB);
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
// scanlines: bright bar sweeps down the grid; faint random shimmer elsewhere.
bar = abs(((time * 0.1) % 40) - y);
glow = (255 - bar * 40) * (bar < 4);
flicker = random * 20;
r = glow;
g = glow;
b = glow + flicker;
$prog$)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('sparkle', 'Sparkle', 'random,twinkle,party', 'repeat', 56,
$prog$
// sparkle: rare random flashes fading out over each pulse window.
pulse = ((time * 0.05) % 1.0);
spark = random ** 8;
lum = spark * (1.0 - pulse) * 255;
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

-- Sphere raytracer adapted from blinkenlite input.anarchy: camera ray from
-- eye, four march steps toward center, sphere shading by hit position + time.
INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('sphere-raytracer', 'Sphere Raytracer', 'raytracer,sphere,demo', 'repeat', 56,
$prog$
eye = [0, 0, 5];
radius = 1.0;
dir = [x - 28, y - 9, -28];
mag = sqrt(dir[0] ** 2 + dir[1] ** 2 + dir[2] ** 2);
dir = [dir[0] / mag, dir[1] / mag, dir[2] / mag];
p = eye;
d = sqrt((0 - p[0]) ** 2 + (0 - p[1]) ** 2 + (0 - p[2]) ** 2) - radius;
p = [p[0] + dir[0] * d, p[1] + dir[1] * d, p[2] + dir[2] * d];
d = sqrt((0 - p[0]) ** 2 + (0 - p[1]) ** 2 + (0 - p[2]) ** 2) - radius;
p = [p[0] + dir[0] * d, p[1] + dir[1] * d, p[2] + dir[2] * d];
d = sqrt((0 - p[0]) ** 2 + (0 - p[1]) ** 2 + (0 - p[2]) ** 2) - radius;
p = [p[0] + dir[0] * d, p[1] + dir[1] * d, p[2] + dir[2] * d];
d = sqrt((0 - p[0]) ** 2 + (0 - p[1]) ** 2 + (0 - p[2]) ** 2) - radius;
p = [p[0] + dir[0] * d, p[1] + dir[1] * d, p[2] + dir[2] * d];
hit = (d < 0.05) && (d > -1);
shade = abs(p[1] + p[2]) * 0.2;
r = shade * 0.6 * hit * 255;
g = shade * 0.9 * hit * 255;
b = shade * 1.0 * hit * 255;
$prog$)
ON CONFLICT (slug) DO NOTHING;