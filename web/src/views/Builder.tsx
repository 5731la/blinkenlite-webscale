// Visual Animation Builder: grid-based UI for creating patterns without
// writing anarchy code. Users pick a pattern primitive, adjust speed/color/phase,
// and see a live preview rendered through the shared WASM worker. Generated
// anarchy code feeds into the existing compose/send pipeline.

import { useCallback, useEffect, useRef, useState } from "react";
import { navigate } from "../router";
import { worker } from "../workerRef";
import { PageToWorkerMessage, WorkerToPageMessage } from "../workerTypes";

type CellColor = [number, number, number]; // R, G, B 0-255

type PatternType = "solid" | "wave" | "pulse" | "gradient" | "rainbow";

interface BuilderState {
  gridWidth: number;
  gridHeight: number;
  patternType: PatternType;
  baseColor: CellColor;
  speed: number;
  phase: number;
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

function generateAnarchyCode(state: BuilderState): string {
  const { gridWidth: W, patternType, baseColor: [r, g, b], speed, phase } = state;
  const p = phase / 100;

  switch (patternType) {
    case "solid":
      return `r = ${r};\ng = ${g};\nb = ${b};\n`;

    case "wave":
      return [
        `phase = (time * ${speed.toFixed(2)} + ${p.toFixed(4)} * 6.283);`,
        `t = (sin(x * 0.1 + phase) * 0.5 + 0.5);`,
        `r = ${r} * t;`,
        `g = ${g} * t;`,
        `b = ${b} * t;`,
      ].join("\n") + "\n";

    case "pulse":
      return [
        `phase = (time * ${speed.toFixed(2)}) % 6.283;`,
        `t = sin(phase) * 0.5 + 0.5;`,
        `r = ${r} * t;`,
        `g = ${g} * t;`,
        `b = ${b} * t;`,
      ].join("\n") + "\n";

    case "gradient":
      return [
        `t = x / ${W}.0;`,
        `r = ${r} * t;`,
        `g = ${g} * (1.0 - t);`,
        `b = ${b} * t;`,
      ].join("\n") + "\n";

    case "rainbow":
      return [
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

export function Builder() {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const ctxRef = useRef<CanvasRenderingContext2D | null>(null);

  const [gridWidth] = useState(DEFAULT_W);
  const [gridHeight] = useState(DEFAULT_H);
  const [patternType, setPatternType] = useState<PatternType>("wave");
  const [baseColor, setBaseColor] = useState<CellColor>([255, 100, 50]);
  const [speed, setSpeed] = useState(8);
  const [phase, setPhase] = useState(0);
  const [generatedCode, setGeneratedCode] = useState("");
  const [sendStatus, setSendStatus] = useState("");
  const [parseError, setParseError] = useState<string | null>(null);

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

  // Canvas context init
  useEffect(() => {
    if (canvasRef.current) {
      ctxRef.current = canvasRef.current.getContext("2d");
    }
  }, []);

  // Worker message pump: listen for draw frames and paint them to canvas
  useEffect(() => {
    let rafId: number | null = null;
    let pendingFrame: { data: ArrayBuffer; width: number; height: number } | null = null;

    const flush = () => {
      rafId = null;
      const msg = pendingFrame;
      pendingFrame = null;
      if (!msg || !ctxRef.current) return;
      const imgData = new ImageData(new Uint8ClampedArray(msg.data), msg.width, msg.height);
      ctxRef.current.putImageData(imgData, 0, 0);
    };

    const onMessage = (event: MessageEvent<WorkerToPageMessage>) => {
      const msg = event.data;
      switch (msg.type) {
        case "draw":
          pendingFrame = {
            data: msg.data,
            width: msg.width,
            height: msg.height,
          };
          if (rafId === null) rafId = requestAnimationFrame(flush);
          break;
        case "parsed":
          setParseError(null);
          break;
        case "parseError":
          setParseError(msg.error?.message ?? "unknown error");
          break;
        case "runtimeError":
          setParseError(msg.error?.message ?? "runtime error");
          break;
      }
    };

    worker.addEventListener("message", onMessage);
    return () => {
      worker.removeEventListener("message", onMessage);
      if (rafId !== null) cancelAnimationFrame(rafId);
    };
  }, []);

  // Send current generated code to worker for preview
  const renderPreview = useCallback(() => {
    const msg: PageToWorkerMessage = { type: "parse", code: generatedCode };
    worker.postMessage(msg);
    // Also start the render loop (worker auto-starts on parse)
    const ctrlMsg: PageToWorkerMessage = { type: "renderControl", running: true };
    worker.postMessage(ctrlMsg);
  }, [generatedCode]);

  // Auto-preview on mount and when code changes
  useEffect(() => {
    if (generatedCode) {
      renderPreview();
    }
  }, [generatedCode]);

  // Paint handler: click/drag adjusts base color based on position
  const handlePaint = useCallback((e: React.MouseEvent<HTMLCanvasElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const nx = (e.clientX - rect.left) / rect.width;  // 0-1
    const ny = (e.clientY - rect.top) / rect.height;  // 0-1

    // Map position to a color shift: X controls red/green balance, Y controls blue
    const r = Math.round(nx * 255);
    const g = Math.round((1 - nx) * 180);
    const b = Math.round(ny * 255);
    setBaseColor([r, g, b]);
    // Trigger immediate re-render so the user sees feedback on click/drag.
    // The generatedCode effect will fire because baseColor changed, but we
    // also force it here for instant response without waiting for React batching.
    setTimeout(() => {
      const msg: PageToWorkerMessage = { type: "parse", code: generateAnarchyCode({ gridWidth: DEFAULT_W, gridHeight: DEFAULT_H, patternType: patternType, baseColor: [r, g, b], speed, phase }) };
      worker.postMessage(msg);
    }, 0);
  }, [patternType, speed, phase]);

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
        <button onClick={renderPreview}>Re-Preview</button>
        <button onClick={onSend} disabled={!!sendStatus}>
          Send to Device
        </button>
        {sendStatus && <span className="status-pill">{sendStatus}</span>}
        {parseError && <span className="status-pill" style={{ color: "#f66" }}>⚠ {parseError}</span>}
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

      {parseError && (
        <div className="errorBanner">
          <span>Parse error: </span>
          <span>{parseError}</span>
        </div>
      )}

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