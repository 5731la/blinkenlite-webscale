-- Replace Vegas Showgirl's deterministic golden-angle phase distribution with
-- per-LED-per-frame LFSR hash for genuine sequin-twinkle randomness.
-- Golden-angle gave each LED a fixed unique phase; LFSR gives each LED a 
-- different pseudo-random value every frame, like real light catching sequins
-- at unpredictable moments. Chase wave retained for group coherence.

INSERT INTO presets (slug, name, code, tags, mode, grid_width)
VALUES (
    'vegas-showgirl',
    'Vegas Showgirl',
    $prog$// vegas showgirl: fifty-six independent jewels, each flashing on its own
// schedule via per-LED-per-frame LFSR hash. Like real sequins catching light
// at unpredictable moments — never synchronized, never repeating patterns.
// A slow chase wave rolls through sections lighting whole groups at once.
// Glitz without seizures: individual lamps blink at human-noticeable rates,
// never all at once.
s = ((x * 251 + time * 253) & 16383);
s = ((s * 257 + 127) & 16383);
s = ((s * 259 + 89) & 16383);
jewel_r = (((s ^ (s >> 3)) * 131) & 255) / 255;
jewel_g = (((s ^ (s >> 5)) * 137) & 255) / 255;
jewel_b = (((s ^ (s >> 7)) * 149) & 255) / 255;
lamp_flicker_r = jewel_r ** 4;
lamp_flicker_g = jewel_g ** 4;
lamp_flicker_b = jewel_b ** 4;
chase_wave = sin(TIME * 0.05 - x * 0.15) * 0.5 + 0.5;
white_flash_r = lamp_flicker_r * (180 + chase_wave * 60);
white_flash_g = lamp_flicker_g * (150 + chase_wave * 50);
white_flash_b = lamp_flicker_b * (120 + chase_wave * 40);
ember_base = 30 + chase_wave * 50;
r = (white_flash_r + ember_base) & 255;
g = (white_flash_g + ember_base * 0.7) & 255;
b = (white_flash_b + ember_base * 0.9) & 255;$prog$,
    'glitter,luxury,sequins,twinkle',
    'repeat',
    56
) ON CONFLICT (slug) DO UPDATE SET
    code = EXCLUDED.code,
    tags = EXCLUDED.tags;

-- Delete the old "sparkle" preset — user reported it causes seizures.
DELETE FROM presets WHERE slug = 'sparkle';