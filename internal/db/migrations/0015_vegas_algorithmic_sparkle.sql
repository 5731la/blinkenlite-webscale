-- 0015_vegas_algorithmic_sparkle: Replace deterministic jewel_phase with golden-angle
-- distribution for truly non-repeating per-LED variation across all 56 LEDs.
-- The golden angle (TAU * (1 - 1/φ) ≈ 2.39996 rad) is maximally equidistributed
-- per Weyl's theorem, guaranteeing no two LEDs share a phase within 56 positions.
-- Also slows TIME coefficient from 0.09 to 0.04 for longer repeat periods.
INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('vegas-showgirl', 'Vegas Showgirl', 'glitter,headlines,brilliant', 'repeat', 56,
$prog$
// vegas showgirl: fifty-six independent jewels, each flashing on its own
// schedule via golden-angle phase distribution. Every LED has a unique angle
// that never repeats across the strip — like real sequins catching light at
// different moments. A slow chase wave rolls through sections lighting whole
// groups at once. Glitz without seizures: individual lamps blink at human-
// noticeable rates (~8s cycle), never synchronized.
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
r = (white_flash_r + ember_base) & 255;
g = (white_flash_g + ember_base * 0.7) & 255;
b = (white_flash_b + ember_base * 0.9) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code;