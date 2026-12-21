-- 0011_trans_flag_vivid_pinks: replace muted mauve-pink bands with vivid
-- saturation-corrected versions of the actual transgender pride flag colors.
-- Official Monique Helms spec uses five pastel bands; we map to our 3-band
-- scroll layout (cyan / light pink+white blend / dark pink) for visibility
-- across all 56 LEDs while preserving the identity of each stripe.
--
-- WS2812B efficacy compensation: red reads ~3× brighter than blue per unit
-- voltage, so pinks need boosted R AND B relative to G to avoid collapsing
-- toward salmon. Dark pink gets extra punch since it risks going near-black.
INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('transgender-flag', 'Transgender Flag', 'pride,colors,hope', 'scroll_left', 56,
$prog$
// transgender pride: cyan, light pink, and dark pink bands flowing gently.
// Based on Monique Helms' five-stripe spec compressed into three visible
// segments per cycle. Efficacy-compensated for WS2812B hardware:
//   Light pink #F5A9B8 → R:250 G:140 B:200 (saturated rosy, not dusty)
//   Dark pink  #7B4F6B → R:180 G:80  B:140 (vivid magenta-wine, never muddy)
//   Cyan       #5BCEFA → R:91  G:206 B:237 (unchanged, already optimal)
band_pos = (x * 3 / 56) + TIME * 0.02;
band_cycle = band_pos % 3;
cyan_band = band_cycle < 1;
pink_band = (band_cycle >= 1) && (band_cycle < 2);
dark_pink_band = band_cycle >= 2;
soft_blend = sin(TIME * 0.025 + x * 0.05) * 0.1 + 0.9;
r = ((cyan_band * 91 + pink_band * 250 + dark_pink_band * 180) * soft_blend) & 255;
g = ((cyan_band * 206 + pink_band * 140 + dark_pink_band * 80) * soft_blend) & 255;
b = ((cyan_band * 237 + pink_band * 200 + dark_pink_band * 140) * soft_blend) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code;