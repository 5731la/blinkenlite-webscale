-- 0010_thomas_time_fix: Thomas preset uses raw `time` instead of TIME,
-- so it won't respond to the speed slider. Fix by replacing time with TIME
-- and scaling coefficient appropriately (TIME grows ~0.75/frame at speed=8).
INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('thomas-tank-engine', 'Thomas Tank Engine', 'blue,train,classic', 'scroll_right', 56,
$prog$
// thomas the tank engine: pure cyan-blue sweep across the strip.
// Uses TIME (slider-scaled) for animation so speed control works.
base = 40;
bright_blue = 180;
shimmer = sin(x * 0.1 + TIME * 0.03) * 20;
r = ((base * 0.3 + shimmer * 0.2)) & 255;
g = ((base * 0.6 + bright_blue * 0.5 + shimmer * 0.8)) & 255;
b = ((base + bright_blue + shimmer)) & 255;
$prog$)
ON CONFLICT (slug) DO UPDATE SET code = EXCLUDED.code;
