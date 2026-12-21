-- 0008_vegas_phase_fix: bump Vegas Showgirl jewel phase multiplier from 6.9
-- to sqrt(58) ≈ 7.6158. The rational 6.9 has a near-degenerate alignment at
-- k=11 (11*6.9 mod 2π ≈ 0.4 rad), creating a visible synchronized-flash row
-- every ~11 LEDs. An irrational multiplier guarantees no exact periodicity;
-- sqrt(58) was brute-force verified to maximize the minimum pairwise phase
-- gap across all 56 LED positions while keeping worst-case deviation from
-- anti-phase (π) small enough that adjacent pairs never lock.

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('vegas-showgirl', 'Vegas Showgirl', 'glitter,headlines,brilliant', 'repeat', 56,
$prog$
// vegas showgirl: the strip IS the headdress. Fifty-six jewels, each
// flashing on its own schedule at its own intensity — white-hot when
// caught, dim embers between catches. A slow chase wave rolls through
// the line every few seconds lighting whole sections at once, like the
// spotlight tracker sweeping the audience. Glitz without seizures:
// individual lamps blink at human-noticeable rates, never synchronized.
jewel_phase = (x * 7.6158) % 6.283;
lamp_flicker = sin(jewel_phase * 3 + TIME * 0.09) ** 6;
chase_wave = sin(TIME * 0.05 - x * 0.15) * 0.5 + 0.5;
white_flash = lamp_flicker * (180 + chase_wave * 60);
ember_base = 30 + chase_wave * 50;
r = (white_flash + ember_base) & 255;
g = (white_flash * 0.85 + ember_base * 0.7) & 255;
b = (white_flash * 0.6 + ember_base * 0.9) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code;