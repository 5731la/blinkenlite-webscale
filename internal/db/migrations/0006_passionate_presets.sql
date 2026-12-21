-- 0006_passionate_presets: Redesign barry-white, john-lennon, george-michael,
-- dolly-parton with per-LED individuality and genuine emotional character.
--
-- Each preset treats the strip as N independent lights, each with its own
-- phase/hue/brightness derived deterministically from x. No two adjacent LEDs
-- are identical. The result is texture and depth, not flat gradients.
--
-- Technical notes:
--   * `(x * K) % M` creates per-LED pseudo-random offsets (K is irrational-ish
--     prime to avoid aliasing with the 56-column grid)
--   * Multiple overlapping sine waves at incommensurate frequencies create
--     non-repeating visual richness without noise
--   * All channels masked & 255 to prevent f32→u8 wraparound
--   * TIME variable governs temporal evolution (slider-controlled)

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('barry-white', 'Barry White', 'velvet,soul,deep', 'shimmy', 56,
$prog$
// barry white: thick velvet drapes in deep wine and midnight plum,
// each LED a separate fold catching dim golden stage light. Rich,
// heavy, sensual. Occasionally a fold flares warmly as if brushed by
// a passing hand. Individual LEDs breathe independently like the
// fabric itself is alive.
fold_phase = (x * 7.3) % 6.283;
depth_wave = sin(fold_phase + TIME * 0.15);
golden_caress = sin(TIME * 0.08 + (x * 3.7) % 6.283) ** 6;
velvet_base = 40 + depth_wave * 25;
wine_red = velvet_base + abs(sin(x * 2.1 + TIME * 0.1)) * 50;
plum_shadow = (velvet_base * 0.6 + golden_caress * 80);
r = (wine_red + plum_shadow * 0.4) & 255;
g = (velvet_base * 0.3 + golden_caress * 30) & 255;
b = (plum_shadow * 0.7 + velvet_base * 0.5) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('john-lennon', 'John Lennon', 'imagine,prism,dream', 'repeat', 56,
$prog$
// imagine: each LED is a prism fragment splitting one white dream into
// its constituent colors. Every light carries a different slice of the
// spectrum, and the whole slowly rotates like sunlight through crystal.
// Pastel intensity — never harsh, always luminous. The gaps between
// colors glow softly where two prisms meet.
prism_angle = (x * 11.7) % 6.283;
hue_rot = sin(prism_angle + TIME * 0.12) * 0.5 + 0.5;
rainbow_r = sin(hue_rot * 6.283) * 0.5 + 0.5;
rainbow_g = sin(hue_rot * 6.283 + 2.094) * 0.5 + 0.5;
rainbow_b = sin(hue_rot * 6.283 + 4.189) * 0.5 + 0.5;
dream_fog = sin(TIME * 0.06 + x * 0.09) * 0.15 + 0.85;
soft_light = 160 + hue_rot * 60;
r = ((rainbow_r * 0.6 + 0.4) * soft_light * dream_fog) & 255;
g = ((rainbow_g * 0.6 + 0.4) * soft_light * dream_fog) & 255;
b = ((rainbow_b * 0.6 + 0.4) * soft_light * dream_fog) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('george-michael', 'George Michael', 'faith,flame,intense', 'scroll_right', 56,
$prog$
// faith: a single candle flame rendered across 56 independent wicks.
// Each LED burns at its own intensity — some nearly extinguished,
// others flaring brilliantly. The whole breathes together but never
// in unison. Deep crimson at the edges, white-hot at the core that
// drifts slowly. This is restraint barely containing intensity.
wick_phase = (x * 5.1) % 6.283;
burn_intensity = sin(wick_phase + TIME * 0.2) * 0.5 + 0.5;
flare = sin(TIME * 0.15 + (x * 13.3) % 6.283) ** 10;
core_heat = (burn_intensity - 0.6) * ((burn_intensity - 0.6) > 0) * 2.5;
crimson_base = burn_intensity * 140;
white_core = flare * 100 + core_heat * 60;
r = (crimson_base + white_core) & 255;
g = (burn_intensity * 30 + white_core * 0.5) & 255;
b = (burn_intensity * 15 + white_core * 0.2) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('dolly-parton', 'Dolly Parton', 'jolene,sequin,sparkle', 'shimmy', 56,
$prog$
// jolene: a gown covered in thousands of tiny sequins, each one
// an independent LED catching the light at its own angle. Most are
// dim gold, but whenever two neighbors align their facets, they
// flash together in brilliant pink-gold fire. The shimmer travels
// down the strip like wind across water. Sweet but dangerous.
sequin_facet = (x * 9.7) % 6.283;
facet_angle = sin(sequin_facet + TIME * 0.18);
alignment_flash = sin(TIME * 0.25 + (x * 4.3) % 6.283) ** 8;
gold_dim = 100 + facet_angle * 40;
pink_flash = alignment_flash * 120;
cream_glow = sin(TIME * 0.1 + x * 0.12) * 20 + 20;
r = (gold_dim + pink_flash + cream_glow) & 255;
g = (gold_dim * 0.7 + pink_flash * 0.5 + cream_glow * 0.8) & 255;
b = (gold_dim * 0.3 + pink_flash * 0.3 + cream_glow * 0.6) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code, name = EXCLUDED.name, tags = EXCLUDED.tags, mode = EXCLUDED.mode;