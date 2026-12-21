-- Restore Vegas Showgirl's gentle golden-angle shimmer as the base effect,
-- with occasional LFSR-based sequin flashes for non-repeating variation.
-- Original had smooth sin() modulation; new version keeps that but adds sparse
-- random spikes (only when hash > 0.92) to break up any visible pattern.

INSERT INTO presets (slug, name, code, tags, mode, grid_width)
VALUES (
    'vegas-showgirl',
    'Vegas Showgirl',
    $prog$// vegas showgirl: fifty-six independent jewels with gentle golden-angle shimmer.
// Each LED has a unique phase offset ensuring no two ever synchronize. A slow
// chase wave rolls through sections lighting whole groups at once. Occasional
// bright sequin flashes fire randomly (LFSR hash > 92%) just to break up any
// residual pattern — like real sequins catching light at unpredictable moments.
GOLDEN = 2.399963; // TAU * (1 - 1/phi), maximally equidistributed
jewel_r = (x * GOLDEN) % 6.283185;   // R channel phase
jewel_g = (x * GOLDEN * 1.618) % 6.283185;  // G offset by φ
jewel_b = (x * GOLDEN * 2.618) % 6.283185;  // B offset by φ²
lamp_flicker_r = sin(jewel_r + TIME * 0.04) ** 6;
lamp_flicker_g = sin(jewel_g + TIME * 0.04) ** 6;
lamp_flicker_b = sin(jewel_b + TIME * 0.04) ** 6;
chase_wave = sin(TIME * 0.05 - x * 0.15) * 0.5 + 0.5;
white_flash_r = lamp_flicker_r * (180 + chase_wave * 60);
white_flash_g = lamp_flicker_g * (150 + chase_wave * 50);
white_flash_b = lamp_flicker_b * (120 + chase_wave * 40);
ember_base = 30 + chase_wave * 50;
// Sparse random sequin flash: LFSR hash of (x, time), only fires when > 92%.
// This breaks up any residual periodicity without being constantly noisy.
s = ((x * 251 + time * 253) & 16383);
s = ((s * 257 + 127) & 16383);
s = ((s * 259 + 89) & 16383);
sequin_hash = (((s ^ (s >> 5)) * 131) & 255) / 255;
sequin_flash = (sequin_hash > 0.92) * ((sequin_hash - 0.92) / 0.08) * 120;
r = ((white_flash_r + ember_base + sequin_flash) & 255);
g = ((white_flash_g + ember_base * 0.7 + sequin_flash * 0.8) & 255);
b = ((white_flash_b + ember_base * 0.9 + sequin_flash * 0.6) & 255;$prog$,
    'glitter,luxury,sequins,twinkle',
    'repeat',
    56
) ON CONFLICT (slug) DO UPDATE SET
    code = EXCLUDED.code,
    tags = EXCLUDED.tags;