-- 0014_trans_flag_dark_pink: swap both pink bands from light (#F5A9B8) to
-- user-selected dark pink (R:180 G:40 B:40). This is a saturated wine-red
-- that reads vivid on WS2812B without washing out. Authentic Monica Helms
-- five-stripe structure preserved; only the pink channel values change.
INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('transgender-flag', 'Transgender Flag', 'pride,colors,hope', 'scroll_left', 56,
$prog$
// transgender pride: Monica Helms' five-stripe flag flowing gently.
// Top to bottom: blue, dark pink, white, dark pink, blue.
// Dark pink R:180 G:40 B:40 — saturated wine-red, never muddy.
band_pos = (x * 5 / 56) + TIME * 0.02;
band_cycle = band_pos % 5;
blue_band = band_cycle < 1;
pink1_band = (band_cycle >= 1) && (band_cycle < 2);
white_band = (band_cycle >= 2) && (band_cycle < 3);
pink2_band = (band_cycle >= 3) && (band_cycle < 4);
blue2_band = band_cycle >= 4;
soft_blend = sin(TIME * 0.025 + x * 0.05) * 0.05 + 0.95;
r = ((blue_band * 91 + pink1_band * 180 + white_band * 255 + pink2_band * 180 + blue2_band * 91) * soft_blend) & 255;
g = ((blue_band * 206 + pink1_band * 40 + white_band * 255 + pink2_band * 40 + blue2_band * 206) * soft_blend) & 255;
b = ((blue_band * 237 + pink1_band * 40 + white_band * 255 + pink2_band * 40 + blue2_band * 237) * soft_blend) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code;