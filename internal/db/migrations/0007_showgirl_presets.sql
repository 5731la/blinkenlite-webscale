-- 0007_showgirl_presets: full preset overhaul with LED color calibration
-- and Vegas-glamour spatial texture.
--
-- COLOR CALIBRATION (WS2812B-class, per datasheet + EE consensus):
--   luminous efficacy ≈ green : red : blue ≈ 3 : 1 : 0.25
--   Consequences applied below:
--     * Brown/maroon is NOT reproducible (low R reads near-black);
--       "dark warmth" uses dimmed amber (R+G) instead of dark red.
--     * Purple needs green compensation to avoid reading pure blue.
--     * Whites are weighted (more G than R, more R than B).
--     * Brightness hierarchy: high values sit mostly in G/R; B is an accent.
--
-- SPATIAL TEXTURE: each LED gets a deterministic phase via (x * K) % TAU
-- so no two adjacent lights behave alike — sequins, not stripes.
--
-- TEMPO: TIME advances ~0.75/frame at speed=8 (~22.5/sec). Base motion
-- coefficients stay under 0.05 (slowest shimmer ~6s/cycle); drama comes
-- from HIGH-frequency per-LED flash envelopes (sharp peaks, long gaps),
-- which read as twinkle rather than seizure because individual lights
-- pulse independently.

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('barry-white', 'Barry White', 'velvet,soul,deep', 'shimmy', 56,
$prog$
// velvet drapes under stage light: each LED a fold of fabric catching
// warmth at its own angle. No true browns survive this hardware, so the
// depth lives in dimmed ambers and teals-shadowed plum. Occasional folds
// flare gold when the "spotlight" sweeps past — one at a time.
fold_phase = (x * 7.3) % 6.283;
fold_angle = sin(fold_phase + TIME * 0.03);
spot_sweep = sin(TIME * 0.04 + (x * 3.1) % 6.283) ** 8;
velvet_glow = fold_angle * 0.5 + 0.5;
plum_deep = 25 + velvet_glow * 45;
amber_warm = 60 + velvet_glow * 70;
r = (plum_deep * 0.9 + amber_warm + spot_sweep * 130) & 255;
g = (amber_warm * 0.55 + spot_sweep * 90) & 255;
b = (plum_deep * 0.8 + spot_sweep * 40) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('john-lennon', 'John Lennon', 'imagine,prism,dream', 'repeat', 56,
$prog$
// imagine: every LED a tiny prism splitting one white light into its
// members. Each holds a different slice of the spectrum and the whole
// wheel rotates slowly, like sunlight through crystal on a windowsill.
// Pastel and weightless — greens run bright per calibration, so cool
// slices get dimmed to keep the rotation even-handed.
prism_phase = (x * 11.7) % 6.283;
hue_turn = sin(prism_phase + TIME * 0.025) * 0.5 + 0.5;
slice_r = sin(hue_turn * 6.283) * 0.5 + 0.5;
slice_g = sin(hue_turn * 6.283 + 2.094) * 0.5 + 0.5;
slice_b = sin(hue_turn * 6.283 + 4.189) * 0.5 + 0.5;
dream_soft = sin(TIME * 0.02 + x * 0.09) * 0.1 + 0.9;
glow_base = 130;
r = ((slice_r * 0.7 + 0.3) * glow_base * dream_soft) & 255;
g = ((slice_g * 0.55 + 0.3) * glow_base * 1.3 * dream_soft) & 255;
b = ((slice_b * 0.7 + 0.3) * glow_base * 0.8 * dream_soft) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('george-michael', 'George Michael', 'faith,flame,intense', 'scroll_right', 56,
$prog$
// faith: fifty-six wicks, each burning its own height. Crimson bodies,
// occasional white-hot flares that race along the strip like wind down
// a candle row. Per-LED burn phases mean the flames never sync — some
// gutter low while neighbors blaze. Restraint barely containing heat.
wick_phase = (x * 5.1) % 6.283;
burn_height = sin(wick_phase + TIME * 0.04) * 0.5 + 0.5;
flare_run = sin(TIME * 0.05 + (x * 13.3) % 6.283) ** 10;
core_white = flare_run * 140;
crimson_body = burn_height * 150;
r = (crimson_body + core_white) & 255;
g = (burn_height * 25 + core_white * 0.45) & 255;
b = (burn_height * 12 + core_white * 0.15) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('dolly-parton', 'Dolly Parton', 'jolene,sequin,sparkle', 'shimmy', 56,
$prog$
// jolene: a gown of ten thousand independent sequins. Each LED is one
// facet, tilted at its own angle; most rest dim gold, but whenever the
// facet-angle drift aligns two neighbors the pair flashes together in
// pink-white fire that travels the length of the gown. Sweet, then
// suddenly brilliant, then sweet again.
sequin_facet = (x * 9.7) % 6.283;
facet_tilt = sin(sequin_facet + TIME * 0.035);
flash_pair = sin(TIME * 0.06 + (x * 4.3) % 6.283) ** 8;
gold_rest = 90 + facet_tilt * 35;
pink_fire = flash_pair * 150;
pearl_glow = sin(TIME * 0.025 + x * 0.11) * 15 + 25;
r = (gold_rest + pink_fire + pearl_glow) & 255;
g = (gold_rest * 0.6 + pink_fire * 0.5 + pearl_glow * 0.9) & 255;
b = (gold_rest * 0.25 + pink_fire * 0.35 + pearl_glow * 0.5) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('vegas-showgirl', 'Vegas Showgirl', 'glitter,headlines,brilliant', 'repeat', 56,
$prog$
// vegas showgirl: the strip IS the headdress. Fifty-six jewels, each
// flashing on its own schedule at its own intensity — white-hot when
// caught, dim embers between catches. A slow chase wave rolls through
// the line every few seconds lighting whole sections at once, like the
// spotlight tracker sweeping the audience. Glitz without seizures:
// individual lamps blink at human-noticeable rates, never synchronized.
jewel_phase = (x * 6.9) % 6.283;
lamp_flicker = sin(jewel_phase * 3 + TIME * 0.09) ** 6;
chase_wave = sin(TIME * 0.05 - x * 0.15) * 0.5 + 0.5;
white_flash = lamp_flicker * (180 + chase_wave * 60);
ember_base = 30 + chase_wave * 50;
r = (white_flash + ember_base) & 255;
g = (white_flash * 0.85 + ember_base * 0.7) & 255;
b = (white_flash * 0.6 + ember_base * 0.9) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('cozy-ember', 'Cozy Ember', 'warm,slow,ambient', 'repeat', 56,
$prog$
// ember glow: deep red-orange base with gentle waves rolling across the
// strip like firelight on a wall. Each LED breathes at its own tempo;
// warm ambers carry the color since true dark-red reads near-black here.
wave = sin(x * 0.08 + TIME * 0.025);
flicker = sin(TIME * 0.03 + x * 0.12) * 0.2;
base = 110 + wave * 50 + flicker * 20;
r = (base + 40) & 255;
g = (base * 0.55) & 255;
b = (base * 0.12) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('midnight-ocean', 'Midnight Ocean', 'cool,calm,wave', 'scroll_right', 56,
$prog$
// bioluminescent drift: dark water with soft luminescent swells. Blues
// are dim on this hardware, so the glow rides a teal-cyan accent with
// generous green — it reads as glowing sea-life, not dead navy.
swell = sin(x * 0.05 + TIME * 0.02) * 0.5 + 0.5;
glow = swell * 90;
depth = 18;
r = (depth * 0.25 + glow * 0.15) & 255;
g = (depth * 0.5 + glow * 0.85) & 255;
b = (depth + glow * 0.75) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('aurora-drift', 'Aurora Drift', 'green,purple,slow', 'scroll_left', 56,
$prog$
// northern lights: green-teal curtains rippling overhead with violet
// fringe beneath. Green runs bright by nature here, so the curtain is
// restrained; the purple fringe borrows green to avoid vanishing to blue.
curtain = sin(x * 0.03 + TIME * 0.02);
height = curtain * 0.5 + 0.5;
green_rise = height * 110;
violet_fringe = (1 - height) * 70;
shimmer = sin(TIME * 0.03 + x * 0.08) * 12;
r = (violet_fringe * 0.75 + shimmer) & 255;
g = (green_rise + shimmer + violet_fringe * 0.3) & 255;
b = (violet_fringe + green_rise * 0.25) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('hearth-fire', 'Hearth Fire', 'orange,yellow,crackle', 'repeat', 56,
$prog$
// fireplace: dancing flames with crackling embers. Orange-yellow carries
// the body (both channels strong per calibration); white-hot pops ride
// on top. Each LED crackles independently — no two coals same height.
flame_x = sin(x * 0.06 + TIME * 0.03);
core = flame_x * 0.5 + 0.5;
heat = core ** 1.5;
pop = sin(TIME * 0.05 + x * 0.2) ** 8;
r = (130 + heat * 70 + pop * 40) & 255;
g = (50 + heat * 90 + pop * 45) & 255;
b = (20 + heat * 30) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('sparkle', 'Sparkle', 'gentle,twinkle,ambient', 'repeat', 56,
$prog$
// starlight on water: rare glimmers, each LED breathing on its own slow
// rhythm, occasionally flaring white-bright before settling back. Sparse
// and patient — a night sky, not a disco ball.
twinkle_phase = sin(TIME * 0.03 + x * 0.06);
intensity = (twinkle_phase * 0.5 + 0.5) ** 3;
spark = ((sin(TIME * 0.07 + x * 1.5) * 0.5 + 0.5) ** 12) * intensity;
lum = spark * 220;
r = (lum * 0.85) & 255;
g = lum & 255;
b = (lum * 0.8) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('barry-manilow', 'Barry Manilow', 'golden,hour,nostalgic', 'shimmy', 56,
$prog$
// golden hour through lace curtains: rich ambers drifting side to side
// with soft lavender shadows between the folds. Everything weighted for
// how this hardware actually renders warmth — amber is king here.
phase = sin(x * 0.04 + TIME * 0.025);
amber = 150 + phase * 55;
lavender_shadow = 45 - phase * 25;
r = (amber + lavender_shadow * 0.8) & 255;
g = (amber * 0.6 + lavender_shadow * 0.4) & 255;
b = (lavender_shadow + 15) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('transgender-flag', 'Transgender Flag', 'pride,colors,hope', 'scroll_left', 56,
$prog$
// transgender pride: cyan, pink, and white bands flowing gently along
// the strip. Calibrated for real efficacy — the white band leans warm
// (more R/G than B) so it glows rather than stings, cyan gets a green
// boost to hold its brightness against the pink.
band_pos = (x * 3 / 56) + TIME * 0.02;
band_cycle = band_pos % 3;
cyan_band = band_cycle < 1;
pink_band = (band_cycle >= 1) && (band_cycle < 2);
white_band = band_cycle >= 2;
soft_blend = sin(TIME * 0.025 + x * 0.05) * 0.1 + 0.9;
r = ((cyan_band * 91 + pink_band * 245 + white_band * 235) * soft_blend) & 255;
g = ((cyan_band * 206 + pink_band * 147 + white_band * 245) * soft_blend) & 255;
b = ((cyan_band * 237 + pink_band * 198 + white_band * 215) * soft_blend) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;