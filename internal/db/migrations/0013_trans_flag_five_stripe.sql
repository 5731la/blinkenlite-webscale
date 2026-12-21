-- 0013_trans_flag_five_stripe: authentic Monica Helms five-stripe transgender
-- pride flag with user-approved vivid pinks. Full spec top-to-bottom:
-- blue (#5BCEFA), light pink (#F5A9B8), white, light pink, blue.
-- Five equal stripes map onto a scrolling band cycle mod 5.
-- User's tuned pink value (R:250 G:130 B:150) replaces prior dusty mauves;
-- reads as saturated rosy on WS2812B hardware. Both pink bands are identical
-- per authentic flag spec.
INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('transgender-flag', 'Transgender Flag', 'pride,colors,hope', 'scroll_left', 56,
$prog$
// transgender pride: Monica Helms' five-stripe flag flowing gently.
// Top to bottom: blue, light pink, white, light pink, blue.
// Efficacy-compensated for WS2812B hardware:
//   Blue       #5BCEFA → R:91  G:206 B:237
//   Light pink #F5A9B8 → R:250 G:130 B:150 (user-tuned vivid rosy)
//   White      #FFFFFF → R:255 G:255 B:255
band_pos = (x * 5 / 56) + TIME * 0.02;
band_cycle = band_pos % 5;
blue_band = band_cycle < 1;
pink1_band = (band_cycle >= 1) && (band_cycle < 2);
white_band = (band_cycle >= 2) && (band_cycle < 3);
pink2_band = (band_cycle >= 3) && (band_cycle < 4);
blue2_band = band_cycle >= 4;
soft_blend = sin(TIME * 0.025 + x * 0.05) * 0.05 + 0.95;
r = ((blue_band * 91 + pink1_band * 250 + white_band * 255 + pink2_band * 250 + blue2_band * 91) * soft_blend) & 255;
g = ((blue_band * 206 + pink1_band * 130 + white_band * 255 + pink2_band * 130 + blue2_band * 206) * soft_blend) & 255;
b = ((blue_band * 237 + pink1_band * 150 + white_band * 255 + pink2_band * 150 + blue2_band * 237) * soft_blend) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code;