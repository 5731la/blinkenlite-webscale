-- 0005_time_base_presets: ALL presets now animate on TIME (the composer's
-- slider-scaled time variable) instead of raw `time`. TIME = (time * SPEED) / 27,
-- so at SPEED=1 one full cycle takes ~27 seconds — slow and relaxing. At SPEED=8
-- it's ~3.4s. The speed slider now genuinely governs perceived animation rate.
--
-- Spatial frequencies are calibrated for COL ∈ [0, W) where W=56 in repeat/scroll
-- modes. In shimmy mode x can be negative (COL - SHIM), but sin handles that fine.
--
-- All color channels masked with & 255 to prevent Rust f32→u8 wraparound.

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('cozy-ember', 'Cozy Ember', 'warm,slow,ambient', 'repeat', 56,
$prog$
// ember glow: deep red-orange base with gentle brightness waves rolling
// across the strip like firelight dancing on a wall. Pure 1D via x only.
wave = sin(x * 0.08 + TIME * 0.3);
flicker = sin(TIME * 0.2 + x * 0.12) * 0.2;
base = 140 + wave * 60 + flicker * 20;
r = base & 255;
g = (base * 0.4 + wave * 20) & 255;
b = (base * 0.1) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('midnight-ocean', 'Midnight Ocean', 'cool,calm,wave', 'scroll_right', 56,
$prog$
// bioluminescent drift: dark blue depths with soft luminescent swells.
// Waves rise and fall slowly along the length of the strip.
swell = sin(x * 0.05 + TIME * 0.25) * 0.5 + 0.5;
glow = swell * 80;
depth = 30;
r = (depth * 0.1 + glow * 0.2) & 255;
g = (depth * 0.3 + glow * 0.6) & 255;
b = (depth + glow) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('barry-manilow', 'Barry Manilow', 'warm,nostalgic,golden', 'shimmy', 56,
$prog$
// golden hour warmth drifting left and right. Rich ambers, soft purples
// in shadow, like a 70s sunset through lace curtains.
phase = sin(x * 0.04 + TIME * 0.25);
amber = 180 + phase * 50;
shadow = 60 - phase * 30;
r = amber & 255;
g = (amber * 0.6 + shadow * 0.3) & 255;
b = (shadow * 0.8 + phase * 20) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('aurora-drift', 'Aurora Drift', 'green,purple,slow', 'scroll_left', 56,
$prog$
// northern lights: green-teal curtain rippling overhead, purple fringe below.
// Slow, patient movement across the sky.
curtain = sin(x * 0.03 + TIME * 0.2);
height = curtain * 0.5 + 0.5;
green_rise = height * 120;
purple_fall = (1 - height) * 80;
shimmer = sin(TIME * 0.25 + x * 0.08) * 15;
r = (purple_fall * 0.5 + shimmer) & 255;
g = (green_rise + shimmer) & 255;
b = (purple_fall + green_rise * 0.3) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('hearth-fire', 'Hearth Fire', 'orange,yellow,crackle', 'repeat', 56,
$prog$
// fireplace: dancing flames with crackling embers. Warm oranges and yellows
// with occasional bright pops of white-hot coal.
flame_x = sin(x * 0.06 + TIME * 0.3);
core = flame_x * 0.5 + 0.5;
heat = core ** 1.5;
pop = sin(TIME * 0.5 + x * 0.2) ** 8;
r = (160 + heat * 60 + pop * 35) & 255;
g = (80 + heat * 100 + pop * 20) & 255;
b = (30 + heat * 40) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('sparkle', 'Sparkle', 'gentle,twinkle,ambient', 'repeat', 56,
$prog$
// gentle sparkle: soft random glimmers that breathe in and out slowly.
// Not a strobe — more like fireflies or starlight on water.
twinkle_phase = sin(TIME * 0.3 + x * 0.06);
intensity = (twinkle_phase * 0.5 + 0.5) ** 3;
spark = ((sin(TIME * 0.7 + x * 1.5) * 0.5 + 0.5) ** 12) * intensity;
lum = spark * 200;
r = lum & 255;
g = (lum * 0.9) & 255;
b = lum & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('barry-white', 'Barry White', 'deep,velvet,soul', 'shimmy', 56,
$prog$
// barry white: deep velvet bass tones rolling slowly. Rich burgundy,
// midnight blue, and warm plum — smooth and sensual.
roll = sin(x * 0.03 + TIME * 0.2);
velvet = roll * 0.5 + 0.5;
r = (100 + velvet * 80) & 255;
g = (30 + velvet * 40) & 255;
b = (80 + velvet * 60) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('john-lennon', 'John Lennon', 'imagine,dream,peace', 'repeat', 56,
$prog$
// imagine: dreamy floatation. Soft blues, whites, and hints of gold.
// Like imagining a world without barriers — light, airy, hopeful.
dream = sin(x * 0.04 + TIME * 0.15) * 0.5 + 0.5;
float_val = sin(TIME * 0.2 + x * 0.07) * 0.3 + 0.7;
cloud = dream * float_val;
r = (180 + cloud * 60) & 255;
g = (190 + cloud * 50) & 255;
b = (200 + cloud * 40) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('george-michael', 'George Michael', 'faith,passion,red', 'scroll_right', 56,
$prog$
// faith: passionate intensity that simmers rather than burns. Deep crimson
// rising to bright scarlet, then settling back. Soulful and restrained.
passion = sin(x * 0.05 + TIME * 0.25);
heat_level = passion * 0.5 + 0.5;
pulse_slow = sin(TIME * 0.3 + x * 0.09) * 0.2 + 0.8;
r = (120 + heat_level * 100 * pulse_slow) & 255;
g = (20 + heat_level * 30) & 255;
b = (40 + heat_level * 20) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('dolly-parton', 'Dolly Parton', 'jolene,sweet,country', 'shimmy', 56,
$prog$
// jolene: sweet yet powerful. Warm pinks, creamy whites, and soft golds.
// A country classic rendered in gentle, shimmering light.
sweetness = sin(x * 0.04 + TIME * 0.25);
cream = sweetness * 0.5 + 0.5;
gold_shimmer = sin(TIME * 0.35 + x * 0.1) * 0.3 + 0.7;
r = (220 + cream * 30) & 255;
g = (180 + cream * 50 * gold_shimmer) & 255;
b = (150 + cream * 40) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('transgender-flag', 'Transgender Flag', 'pride,colors,hope', 'scroll_left', 56,
$prog$
// transgender pride flag: soft cyan, pink, and white bands flowing gently
// across the strip. Hope and visibility rendered in light.
band_pos = (x * 3 / 56) + TIME * 0.15;
band_cycle = band_pos % 3;
cyan_band = band_cycle < 1;
pink_band = (band_cycle >= 1) && (band_cycle < 2);
white_band = band_cycle >= 2;
soft_blend = sin(TIME * 0.2 + x * 0.05) * 0.1 + 0.9;
r = ((cyan_band * 91 + pink_band * 245 + white_band * 255) * soft_blend) & 255;
g = ((cyan_band * 206 + pink_band * 147 + white_band * 255) * soft_blend) & 255;
b = ((cyan_band * 237 + pink_band * 198 + white_band * 255) * soft_blend) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;