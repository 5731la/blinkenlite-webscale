-- 0009_thomas_tank_engine: a little blue line going across.
-- Simple, iconic, unmistakable. Each LED is an independent pixel;
-- we paint them all in Thomas's signature cyan-blue with subtle
-- variation to suggest motion without being distracting.

INSERT INTO presets (slug, name, tags, mode, grid_width, code) VALUES
    ('thomas-tank-engine', 'Thomas Tank Engine', 'blue,train,classic', 'scroll_right', 56,
$prog$
// thomas the tank engine: pure cyan-blue sweep across the strip.
// Bright enough to read clearly, dark enough not to sting.
// The scroll_right mode makes it feel like movement forward.
base = 40;
bright_blue = 180;
shimmer = sin(x * 0.1 + time * 0.03) * 20;
r = ((base * 0.3 + shimmer * 0.2)) & 255;
g = ((base * 0.6 + bright_blue * 0.5 + shimmer * 0.8)) & 255;
b = ((base + bright_blue + shimmer)) & 255;
$prog$)
ON CONFLICT (slug) DO NOTHING;