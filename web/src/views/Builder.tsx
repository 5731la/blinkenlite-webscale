// Visual Animation Builder: grid-based UI for creating patterns without
// writing anarchy code. Users paint colors on a W×H grid, choose animation
// primitives (static, wave, pulse, gradient), and generate valid anarchy
// program text that feeds into the existing compose/send pipeline.

import { useCallback, useEffect, useRef, useState } from "react";
import { navigate } from "../router";
import { worker } from "../workerRef";
import { PageToWorkerMessage } from "../workerTypes";

// ── Types ──────────────────────────────────────────────────────────────────────

type CellColor = [number, number, number]; // R, G, B 0-255

type PatternType = "solid" | "wave" | "pulse" | "gradient" | "rainbow";

interface BuilderState {
  gridWidth: number;
  gridHeight: number;
  patternType: PatternType;
  baseColor: CellColor;
  speed: number;
  phase: number; // 0-100, for manual scrubbing
}

const DEFAULT_W = 56;
const DEFAULT_H = 19;
const PRESET_COLORS: { label: string; color: CellColor }[] = [
  { label: "Red", color: [255, 0, 0] },
  { label: "Green", color: [0, 255, 0] },
  { label: "Blue", color: [0, 0, 255] },
  { label: "Yellow", color: [255, 255, 0] },
  { label: "Cyan", color: [0, 255, 255] },
  { label: "Magenta", color: [255, 0, 255] },
  { label: "White", color: [255, 255, 255] },
  { label: "Black", color: [0, 0, 0] },
];

// ── Code generation ────────────────────────────────────────────────────────────

function generateAnarchyCode(state: BuilderState): string {
  const { gridWidth: W, patternType, baseColor: [r, g, b], speed, phase } = state;
  const p = phase / 100; // normalized phase for time offset

  switch (patternType) {
    case "solid":
      return `r = ${r};\ng = ${g};\nb = ${b};\n`;

    case "wave":
      return [
        `// wave: sin sweep along X with configurable speed`,
        `phase = (time * ${speed.toFixed(2)} + ${p.toFixed(4)} * 6.283);`,
        `t = (sin(x * 0.1 + phase) * 0.5 + 0.5);`,
        `r = ${r} * t;`,
        `g = ${g} * t;`,
        `b = ${b} * t;`,
      ].join("\n") + "\n";

    case "pulse":
      return [
        `// pulse: all LEDs breathe together`,
        `phase = (time * ${speed.toFixed(2)}) % 6.283;`,
        `t = sin(phase) * 0.5 + 0.5;`,
        `r = ${r} * t;`,
        `g = ${g} * t;`,
        `b = ${b} * t;`,
      ].join("\n") + "\n";

    case "gradient":
      return [
        `// gradient: linear RGB ramp across X`,
        `t = x / ${W}.0;`,
        `r = ${r} * t;`,
        `g = ${g} * (1.0 - t);`,
        `b = ${b} * t;`,
      ].join("\n") + "\n";

    case "rainbow":
      return [
        `// rainbow: hue wheel cycles over time`,
        `phase = (time * ${speed.toFixed(2)} + x * 0.06);`,
        `bandA = ((phase % 26) < 9) && ((phase % 26) >= 0);`,
        `bandB = ((phase % 26) >= 9) && ((phase % 26) < 17);`,
        `r = 255 * bandA + (${r} - (phase % 26)) * 32 * bandA;`,
        `g = ${g} * 32 * bandB + (phase - 17) * 32 * (1 - bandA - bandB);`,
        `b = ((phase - 9) * 32) % 256 * bandB + ${b} * (1 - bandA - bandB);`,
      ].join("\n") + "\n";

    default:
      return `r = ${r};\ng = ${g};\nb = ${b};\n`;
  }
}

// ── Component ──────────────────────────────────────────────────────────────────

export function Builder() {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  // Canvas context for direct pixel painting (future per-cell color editing).

  const [gridWidth] = useState(DEFAULT_W);
  const [gridHeight] = useState(DEFAULT_H);
  const [patternType, setPatternType] = useState<PatternType>("wave");
  const [baseColor, setBaseColor] = useState<CellColor>([255, 100, 50]);
  const [speed, setSpeed] = useState(8);
  const [phase, setPhase] = useState(0);
  const [generatedCode, setGeneratedCode] = useState("");
  const [sendStatus, setSendStatus] = useState("");

  const state: BuilderState = {
    gridWidth,
    gridHeight,
    patternType,
    baseColor,
    speed,
    phase,
  };

  // Regenerate code when inputs change
  useEffect(() => {
    const code = generateAnarchyCode(state);
    setGeneratedCode(code);
  }, [patternType, baseColor[0], baseColor[1], baseColor[2], speed, phase]);

  // Render preview via worker
  const renderPreview = useCallback(() => {
    const composed = generatedCode; // already has r/g/b assignments
    const msg: PageToWorkerMessage = { type: "parse", code: composed };
    worker.postMessage(msg);
  }, [generatedCode]);

  // Paint handler: click/drag on canvas sets color at grid position
  const handlePaint = useCallback((e: React.MouseEvent<HTMLCanvasElement>) => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const rect = canvas.getBoundingClientRect();
    const scaleX = gridWidth / rect.width;
    const scaleY = gridHeight / rect.height;
    const px = Math.floor((e.clientX - rect.left) * scaleX);
    const py = Math.floor((e.clientY - rect.top) * scaleY);
    if (px < 0 || px >= gridWidth || py < 0 || py >= gridHeight) return;

    // For now, painting updates the baseColor used in code generation.
    // A future iteration could store per-cell colors in a 2D array.
    setBaseColor([
      Math.round(baseColor[0] * 0.7 + 255 * 0.3),
      Math.round(baseColor[1] * 0.7 + (e.clientY - rect.top) / rect.height * 255 * 0.3),
      Math.round(baseColor[2] * 0.7 + (e.clientX - rect.left) / rect.width * 255 * 0.3),
    ]);
  }, [gridWidth, gridHeight, baseColor]);

  // Send to device
  const onSend = useCallback(async () => {
    setSendStatus("sending…");
    try {
      const resp = await fetch("/api/send", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          code: generatedCode,
          mode: "repeat",
          grid_width: gridWidth,
          speed: speed,
        }),
      });
      if (!resp.ok) {
        const err = await resp.json().catch(() => ({ error: { message: resp.statusText } })) as { error?: { message?: string } };
        setSendStatus(`error: ${err?.error?.message ?? resp.status}`);
        return;
      }
      setSendStatus("sent ✓");
      setTimeout(() => setSendStatus(""), 3000);
    } catch (e) {
      setSendStatus(`failed: ${e instanceof Error ? e.message : String(e)}`);
    }
  }, [generatedCode, gridWidth, speed]);

  return (
    <div className="app">
      <div className="toolbar">
        <button onClick={() => navigate("/")}>← Gallery</button>
        <button onClick={renderPreview}>Preview</button>
        <button onClick={onSend} disabled={!!sendStatus}>
          Send to Device
        </button>
        {sendStatus && <span className="status-pill">{sendStatus}</span>}
        <span className="spacer" />

        <label className="control-label">
          Pattern
          <select value={patternType} onChange={(e) => setPatternType(e.target.value as PatternType)}>
            <option value="solid">Solid Color</option>
            <option value="wave">Wave</option>
            <option value="pulse">Pulse</option>
            <option value="gradient">Gradient</option>
            <option value="rainbow">Rainbow</option>
          </select>
        </label>

        <label className="control-label">
          Speed
          <input
            type="range"
            min={1}
            max={60}
            value={speed}
            onChange={(e) => setSpeed(Number(e.target.value))}
            style={{ width: 80 }}
          />
          <input
            type="number"
            min={1}
            max={100}
            value={speed}
            onChange={(e) => { const n = Number(e.target.value); if (!isNaN(n)) setSpeed(n); }}
            style={{ width: 50 }}
          />
        </label>

        <label className="control-label">
          Phase
          <input
            type="range"
            min={0}
            max={100}
            value={phase}
            onChange={(e) => setPhase(Number(e.target.value))}
            style={{ width: 80 }}
          />
        </label>

        <div className="color-picker-row">
          {PRESET_COLORS.map(({ label, color }) => (
            <button
              key={label}
              className="color-swatch"
              style={{ backgroundColor: `rgb(${color.join(",")})` }}
              title={label}
              onClick={() => setBaseColor(color)}
            />
          ))}
        </div>
      </div>

      <div className="editorBlock">
        <div className="editorPane" style={{ flexDirection: "column", gap: 8 }}>
          <div className="code-output" style={{ flex: 1, overflow: "auto", padding: 8, background: "#1e1e1e", borderRadius: 4 }}>
            <pre style={{ margin: 0, fontSize: 12, whiteSpace: "pre-wrap" }}>{generatedCode}</pre>
          </div>
        </div>
        <div className="previewPane">
          <canvas
            ref={canvasRef}
            className="previewCanvas"
            width={gridWidth}
            height={gridHeight}
            onMouseDown={handlePaint}
            onMouseMove={(e) => { if (e.buttons === 1) handlePaint(e); }}
          />
          <div className="previewNote">
            Click/drag to adjust colors · Pattern: {patternType} · W={gridWidth} · Speed={speed}
          </div>
        </div>
      </div>
    </div>
  );
}