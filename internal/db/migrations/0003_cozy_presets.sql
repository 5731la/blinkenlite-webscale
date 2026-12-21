-- 0003_cozy_presets: slow, relaxing ambient patterns optimized for the
-- individually-addressable 1032-LED strip. Each preset uses x,y coordinates
-- to create spatial variation across the strip, and TIME-based animation
-- that drifts slowly enough to be calming rather than stimulating.
--
-- Design principles:
--   • Slow temporal evolution (small coefficients on time)
--   • Spatial gradients across x (the flat LED index maps to columns)
--   • Warm color palettes where possible
--   • No strobing or rapid changes
--   • Each pattern uses per-LED variation (not uniform blocks)

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('cozy-ember', 'Cozy Ember', 'warm,slow,ambient', 'repeat', 56,
$prog$
// ember glow: deep red-orange base with gentle brightness waves rolling
// across the strip. Like watching firelight dance on a wall.
wave = sin(x * 0.08 + time * 0.015);
flicker = sin(time * 0.02 + x * 0.15) * 0.3;
base = 140 + wave * 60 + flicker * 20;
r = base;
g = base * 0.4 + wave * 20;
b = base * 0.1;
$prog$)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('midnight-ocean', 'Midnight Ocean', 'cool,calm,wave', 'scroll_right', 56,
$prog$
// ocean depths: dark blue base with luminescent waves rising and falling.
// Bioluminescence drifting across the deep.
depth = 30 + y * 2;
swell = sin(x * 0.05 + time * 0.02) * 0.5 + 0.5;
glow = swell * 80;
r = depth * 0.1 + glow * 0.2;
g = depth * 0.3 + glow * 0.6;
b = depth + glow;
$prog$)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('barry-manilow', 'Barry Manilow', 'warm,nostalgic,golden', 'shimmy', 56,
$prog$
// Can't Smile Without You: golden hour warmth drifting left and right.
// Rich ambers, soft purples in shadow, like a 70s sunset through lace curtains.
phase = sin(x * 0.04 + time * 0.018);
amber = 180 + phase * 50;
shadow = 60 - phase * 30;
r = amber;
g = amber * 0.6 + shadow * 0.3;
b = shadow * 0.8 + phase * 20;
$prog$)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('aurora-drift', 'Aurora Drift', 'green,purple,slow', 'scroll_left', 56,
$prog$
// northern lights: green-teal curtain rippling overhead, purple fringe below.
// Slow, patient movement across the sky.
curtain = sin(x * 0.03 + time * 0.012);
height = curtain * 0.5 + 0.5;
green_rise = height * 120;
purple_fall = (1 - height) * 80;
shimmer = sin(time * 0.025 + x * 0.1) * 15;
r = purple_fall * 0.5 + shimmer;
g = green_rise + shimmer;
b = purple_fall + green_rise * 0.3;
$prog$)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('hearth-fire', 'Hearth Fire', 'orange,yellow,crackle', 'repeat', 56,
$prog$
// fireplace: dancing flames with crackling embers. Warm oranges and yellows
// with occasional bright pops of white-hot coal.
flame_x = sin(x * 0.06 + time * 0.02);
flame_y = cos(y * 0.08 + time * 0.015);
core = flame_x * flame_y * 0.5 + 0.5;
heat = core ** 1.5;
pop = sin(time * 0.05 + x * 0.3) ** 8;
r = 160 + heat * 60 + pop * 35; // max 255 when heat=1, pop=1
g = 80 + heat * 100 + pop * 20;  // max 200, safe
b = 30 + heat * 40;              // max 70, safe
$prog$)
ON CONFLICT (slug) DO NOTHING;