// Per-LED Strip Builder: paint individual LEDs on a 1032-pixel strip, choose
// animation behavior (scroll/shimmer/pulse), set FPS, and send to device.
// Generated anarchy code is infinite and uses TIME for continuous motion.

import { useCallback, useEffect, useRef, useState } from "react";
import { navigate } from "../router";
import { worker } from "../workerRef";
import { PageToWorkerMessage, WorkerToPageMessage } from "../workerTypes";

type RGB = [number, number, number];

const STRIP_WIDTH = 1032;
const DEFAULT_COLS = 56; // natural mapping to physical strip columns

// Common preview resolutions (cols per row). Lower = bigger clickable LEDs.
const RESOLUTION_OPTIONS = [56, 86, 104, 129, 258];

type AnimationMode = "static" | "scroll_left" | "scroll_right" | "shimmer" | "pulse" | "sparkle";

interface PaintState {
  leds: Uint8Array; // 1032 * 3 bytes RGB
}

function hexToRGB(hex: string): RGB {
  const r = parseInt(hex.slice(1, 3), 16);
  const g = parseInt(hex.slice(3, 5), 16);
  const b = parseInt(hex.slice(5, 7), 16);
  return [r, g, b];
}

function rgbToHex(rgb: RGB): string {
  return "#" + rgb.map(c => c.toString(16).padStart(2, "0")).join("");
}

// Generate anarchy code for the current painting + animation mode
// Generate anarchy code for the current painting + animation mode.
// This function produces SELF-CONTAINED code that operates directly on the
// flat x ∈ [0, STRIP_WIDTH) runtime variable. The server's ComposeProgram
// will pass it through untouched when mode="composed" is sent in the API.
// All temporal animation uses TIME = (time * SPEED) / 27.0 to match the
// device's CLI time scaling (time grows ~37 units/frame at 30fps).
function generateStripCode(leds: Uint8Array, mode: AnimationMode, speed: number): string {
  // SPEED matches compose.go: TIME = (time * SPEED) / 27.0
  const SPEED = Math.max(0.1, Math.min(30, speed));
  let code = "";

  // Shared prologue: map flat LED index to spatial coordinates and compute TIME.
  // x is the CLI-provided flat LED index ∈ [0, 1032). We use it directly for
  // addressing painted colors, and derive TIME for all temporal animation.
  code += `TIME = (time * ${SPEED}) / 27.0;\n`;

  switch (mode) {
    case "static":
      emitStaticColors(code, leds, "x", undefined);
      break;
    case "scroll_left":
      code += `OFF = (TIME % ${STRIP_WIDTH});\n`;
      code += `SRC = (x + OFF) % ${STRIP_WIDTH};\n`;
      emitStaticColors(code, leds, "SRC", undefined);
      break;
    case "scroll_right":
      code += `OFF = (TIME % ${STRIP_WIDTH});\n`;
      code += `SRC = (${STRIP_WIDTH} - x + OFF) % ${STRIP_WIDTH};\n`;
      emitStaticColors(code, leds, "SRC", undefined);
      break;
    case "shimmer":
      code += `TRI_RAW = ((TIME % (${STRIP_WIDTH} * 2));\n`;
      code += `TRI = abs(TRI_RAW - ${STRIP_WIDTH});\n`;
      code += `SRC = (x + TRI) % ${STRIP_WIDTH};\n`;
      emitStaticColors(code, leds, "SRC", undefined);
      break;
    case "pulse":
      code += `PULSE = sin(TIME * 0.3) * 0.5 + 0.5;\n`;
      code += `BRIGHT = PULSE * 255;\n`;
      emitStaticColors(code, leds, "x", "BRIGHT");
      break;
    case "sparkle": {
      // Deterministic per-LED twinkle using irrational phase multiplier.
      // random is seeded ONCE per execution in the CLI, so we cannot use it
      // for per-LED variation. Instead: each LED gets a unique sine phase
      // via (x * K) % TAU, raised to a high power for sharp flash peaks.
      code += `phase = (x * 7.6158) % 6.283;\n`;
      code += `twinkle = sin(phase + TIME * 0.5) ** 8;\n`;
      code += `fade = sin(TIME * 0.15) * 0.3 + 0.7;\n`;
      code += `LUM = twinkle * fade * 200;\n`;
      code += `BASE_LUM = 20;\n`;
      code += `TOTAL = LUM + BASE_LUM;\n`;
      emitBlendedColors(code, leds, "TOTAL");
      break;
    }
  }

  // Infinite loop guarantee: reference time and random so they stay live.
  code += `_ = time; _ = random;\n`;

  return code;
}

// Emit static color assignments for each painted segment using a proper
// data structure instead of fragile string-scanning (which false-matched
// partial variable names like R_PART_0_ inside R_PART_0_10).
function emitStaticColors(code: string, leds: Uint8Array, idxVar?: string, brightVar?: string) {
  const src = idxVar || "x";
  const bright = brightVar ? ` * ${brightVar} / 255` : "";

  // Build run list as data, not strings.
  interface Run { start: number; end: number; r: number; g: number; b: number; }
  const runs: Run[] = [];
  let runStart = 0;
  while (runStart < STRIP_WIDTH) {
    const off = runStart * 3;
    const cr = leds[off], cg = leds[off + 1], cb = leds[off + 2];
    let runEnd = runStart + 1;
    while (runEnd < STRIP_WIDTH) {
      const o = runEnd * 3;
      if (leds[o] !== cr || leds[o + 1] !== cg || leds[o + 2] !== cb) break;
      runEnd++;
    }
    // Skip pure-black runs unless everything is black
    if ((cr > 0 || cg > 0 || cb > 0) || !hasAnyColor(leds)) {
      runs.push({ start: runStart, end: runEnd, r: cr, g: cg, b: cb });
    }
    runStart = runEnd;
  }

  if (runs.length === 0) {
    code += `r = 0;\ng = 0;\nb = 0;\n`;
    return;
  }

  // Emit IF conditions and channel parts using unique indexed names.
  const rParts: string[] = [];
  const gParts: string[] = [];
  const bParts: string[] = [];
  for (let i = 0; i < runs.length; i++) {
    const run = runs[i];
    const cond = `(${src} >= ${run.start}) && (${src} < ${run.end})`;
    code += `IF_R${i} = ${cond};\n`;
    if (run.r > 0) {
      code += `R_P${i} = ${run.r} * IF_R${i}${bright};\n`;
      rParts.push(`R_P${i}`);
    }
    if (run.g > 0) {
      code += `G_P${i} = ${run.g} * IF_R${i}${bright};\n`;
      gParts.push(`G_P${i}`);
    }
    if (run.b > 0) {
      code += `B_P${i} = ${run.b} * IF_R${i}${bright};\n`;
      bParts.push(`B_P${i}`);
    }
  }

  code += `r = ${rParts.length ? rParts.join(" + ") : "0"};\n`;
  code += `g = ${gParts.length ? gParts.join(" + ") : "0"};\n`;
  code += `b = ${bParts.length ? bParts.join(" + ") : "0"};\n`;
}

// Emit blended colors for sparkle mode
function emitBlendedColors(code: string, leds: Uint8Array, lumVar: string) {
  let anyNonBlack = false;
  for (let i = 0; i < STRIP_WIDTH * 3; i += 3) {
    if (leds[i] > 0 || leds[i+1] > 0 || leds[i+2] > 0) {
      anyNonBlack = true;
      break;
    }
  }

  if (!anyNonBlack) {
    code += `r = ${lumVar};\ng = ${lumVar};\nb = ${lumVar};\n`;
    return;
  }

  // Simplified: average the painted colors weighted by luminance
  let totalR = 0, totalG = 0, totalB = 0, count = 0;
  for (let i = 0; i < STRIP_WIDTH * 3; i += 3) {
    if (leds[i] > 0 || leds[i+1] > 0 || leds[i+2] > 0) {
      totalR += leds[i];
      totalG += leds[i+1];
      totalB += leds[i+2];
      count++;
    }
  }
  if (count > 0) {
    const avgR = Math.round(totalR / count);
    const avgG = Math.round(totalG / count);
    const avgB = Math.round(totalB / count);
    code += `r = ${avgR} * ${lumVar} / 255;\n`;
    code += `g = ${avgG} * ${lumVar} / 255;\n`;
    code += `b = ${avgB} * ${lumVar} / 255;\n`;
  }
}

function hasAnyColor(leds: Uint8Array): boolean {
  for (let i = 0; i < leds.length; i += 3) {
    if (leds[i] > 0 || leds[i+1] > 0 || leds[i+2] > 0) return true;
  }
  return false;
}

export function Builder() {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const ctxRef = useRef<CanvasRenderingContext2D | null>(null);
  const paintRef = useRef<PaintState>({ leds: new Uint8Array(STRIP_WIDTH * 3) });
  const [selectedColor, setSelectedColor] = useState<RGB>([255, 128, 0]);

  const [mode, setMode] = useState<AnimationMode>("scroll_right");
  const [speedMult, setSpeedMult] = useState(1);
  const [previewCols, setPreviewCols] = useState(DEFAULT_COLS);
  const [generatedCode, setGeneratedCode] = useState("");
  const [sendStatus, setSendStatus] = useState("");
  const [parseError, setParseError] = useState<string | null>(null);

  const [isDrawing, setIsDrawing] = useState(false);

  // Regenerate code when inputs change
  useEffect(() => {
    const code = generateStripCode(paintRef.current.leds, mode, speedMult);
    setGeneratedCode(code);
    setParseError(null);
  }, [mode, speedMult, previewCols]);



  // Canvas context init — show strip as horizontal rows
  useEffect(() => {
    const c = canvasRef.current;
    if (!c) return;
    c.width = previewCols;
    c.height = Math.ceil(STRIP_WIDTH / previewCols);
    ctxRef.current = c.getContext("2d");
    redrawCanvas();
  }, [previewCols]);

  // Redraw the painted state on canvas
  const redrawCanvas = useCallback(() => {
    const ctx = ctxRef.current;
    if (!ctx) return;
    const img = ctx.createImageData(previewCols, Math.ceil(STRIP_WIDTH / previewCols));
    const leds = paintRef.current.leds;
    
    for (let y = 0; y < img.height; y++) {
      for (let x = 0; x < img.width; x++) {
        const pixIdx = y * previewCols + x;
        if (pixIdx >= STRIP_WIDTH) {
          // Off-strip: dark gray border
          const off = (y * img.width + x) * 4;
          img.data[off] = 20;
          img.data[off + 1] = 20;
          img.data[off + 2] = 20;
          img.data[off + 3] = 255;
          continue;
        }
        const ledOff = pixIdx * 3;
        const imgOff = (y * img.width + x) * 4;
        img.data[imgOff] = leds[ledOff];
        img.data[imgOff + 1] = leds[ledOff + 1];
        img.data[imgOff + 2] = leds[ledOff + 2];
        img.data[imgOff + 3] = 255;
      }
    }
    ctx.putImageData(img, 0, 0);
  }, [previewCols]);

  // Handle mouse/touch painting
  const handlePaint = useCallback((e: React.MouseEvent<HTMLCanvasElement>) => {
    const rect = canvasRef.current?.getBoundingClientRect();
    if (!rect) return;
    
    const scaleX = previewCols / rect.width;
    const scaleY = Math.ceil(STRIP_WIDTH / previewCols) / rect.height;
    const px = Math.floor((e.clientX - rect.left) * scaleX);
    const py = Math.floor((e.clientY - rect.top) * scaleY);
    const pixIdx = py * previewCols + px;
    
    if (pixIdx < 0 || pixIdx >= STRIP_WIDTH) return;
    
    const off = pixIdx * 3;
    paintRef.current.leds[off] = selectedColor[0];
    paintRef.current.leds[off + 1] = selectedColor[1];
    paintRef.current.leds[off + 2] = selectedColor[2];
    
    redrawCanvas();
    
    // Immediate re-preview feedback (no workerReady gate needed; worker exists immediately)
    const code = generateStripCode(paintRef.current.leds, mode, speedMult);
    worker.postMessage({ type: "parse", code } as PageToWorkerMessage);
  }, [selectedColor, mode, speedMult, redrawCanvas]);

  // Worker message pump
  useEffect(() => {
    const onMsg = (ev: MessageEvent<WorkerToPageMessage>) => {
      const msg = ev.data;
      switch (msg.type) {
        case "draw": {
          const ctx = ctxRef.current;
          if (!ctx) break;
          const img = ctx.createImageData(msg.width, msg.height);
          img.data.set(new Uint8ClampedArray(msg.data));
          ctx.putImageData(img, 0, 0);
          break;
        }
        case "parsed":
          break;
      }
    };
    worker.addEventListener("message", onMsg);
    return () => worker.removeEventListener("message", onMsg);
  }, []);

  const renderPreview = useCallback(() => {
    if (!generatedCode) return;
    worker.postMessage({
      type: "parse",
      code: generatedCode,
    } as PageToWorkerMessage);
  }, [generatedCode]);

  useEffect(() => {
    if (generatedCode) renderPreview();
  }, [generatedCode, renderPreview]);

  // Send to device
  const onSend = useCallback(async () => {
    setSendStatus("sending…");
    try {
      const resp = await fetch("/api/send", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          code: generatedCode,
          mode: "composed",
          grid_width: previewCols,
          speed: speedMult,
        }),
      });
      if (!resp.ok) {
        const err = await resp.json().catch(() => ({ error: "unknown" }));
        setSendStatus(`error: ${(err as Record<string, unknown>).error ?? resp.statusText}`);
        return;
      }
      setSendStatus("sent ✓");
    } catch (e) {
      setSendStatus(`network error: ${e instanceof Error ? e.message : String(e)}`);
    }
  }, [generatedCode, mode, speedMult, previewCols]);

  // Clear all LEDs
  const clearAll = useCallback(() => {
    paintRef.current.leds.fill(0);
    redrawCanvas();
    renderPreview();
  }, [redrawCanvas, renderPreview]);

  // Fill entire strip with current color
  const fillAll = useCallback(() => {
    const leds = paintRef.current.leds;
    for (let i = 0; i < leds.length; i += 3) {
      leds[i] = selectedColor[0];
      leds[i + 1] = selectedColor[1];
      leds[i + 2] = selectedColor[2];
    }
    redrawCanvas();
    renderPreview();
  }, [selectedColor, redrawCanvas, renderPreview]);

  return (
    <div className="app">
      <nav className="toolbar">
        <button onClick={() => navigate("/")}>← Gallery</button>
        <button onClick={renderPreview}>Re-Preview</button>
        <button onClick={onSend}>Send to Device</button>
        <span className="status">{sendStatus}</span>
      </nav>

      <div className="builder-layout">
        {/* Painting controls */}
        <div className="builder-controls">
          <fieldset>
            <legend>Brush Color</legend>
            <input
              type="color"
              value={rgbToHex(selectedColor)}
              onChange={e => setSelectedColor(hexToRGB(e.target.value))}
            />
            <span className="stop-rgb">[{selectedColor.join(", ")}]</span>
          </fieldset>

          <fieldset>
            <legend>Animation Mode</legend>
            <select value={mode} onChange={e => setMode(e.target.value as AnimationMode)}>
              <option value="static">Static (painted only)</option>
              <option value="scroll_left">Scroll Left</option>
              <option value="scroll_right">Scroll Right</option>
              <option value="shimmer">Shimmer (back & forth)</option>
              <option value="pulse">Pulse (brightness envelope)</option>
              <option value="sparkle">Sparkle (random twinkle)</option>
            </select>
          </fieldset>

          <fieldset>
            <legend>Preview Resolution</legend>
            <select value={previewCols} onChange={e => setPreviewCols(Number(e.target.value))}>
              {RESOLUTION_OPTIONS.map(cols => (
                <option key={cols} value={cols}>
                  {cols} × {Math.ceil(STRIP_WIDTH / cols)} ({(STRIP_WIDTH / cols).toFixed(0)}:1)
                </option>
              ))}
            </select>
            <p className="hint">Lower = larger clickable LEDs on screen.</p>
          </fieldset>

          <fieldset>
            <legend>Speed: {speedMult.toFixed(2)}×</legend>
            <input
              type="range"
              min={0.25}
              max={8}
              step={0.25}
              value={speedMult}
              onChange={e => setSpeedMult(Number(e.target.value))}
            />
            <input
              type="number"
              min={0.25}
              max={8}
              step={0.25}
              value={speedMult}
              onChange={e => {
                const n = Number(e.target.value);
                if (!isNaN(n) && n >= 0.25 && n <= 8) setSpeedMult(n);
              }}
              style={{ width: "4em" }}
            />
            <p className="hint">0.25× = very slow ambient · 1× = normal · 8× = fast.</p>
          </fieldset>

          <fieldset>
            <legend>Actions</legend>
            <button onClick={clearAll}>Clear All</button>
            <button onClick={fillAll}>Fill with Brush</button>
          </fieldset>
        </div>

        {/* Preview + Paint surface */}
        <div className="preview-pane">
          <canvas
            ref={canvasRef}
            className="previewCanvas"
            style={{ aspectRatio: `${STRIP_WIDTH} / ${Math.ceil(STRIP_WIDTH / previewCols)}` }}
            onMouseDown={(e) => { setIsDrawing(true); handlePaint(e); }}
            onMouseMove={(e) => { if (isDrawing) handlePaint(e); }}
            onMouseUp={() => setIsDrawing(false)}
            onMouseLeave={() => setIsDrawing(false)}
          />
          <p className="caption">
            Paint on the strip below · {previewCols}×{Math.ceil(STRIP_WIDTH / previewCols)} preview · 
            {mode} · {speedMult.toFixed(2)}× speed
          </p>
          {parseError && <pre className="errorBanner">{parseError}</pre>}
        </div>

        {/* Generated code */}
        <details className="code-pane">
          <summary>Generated Anarchy Code</summary>
          <pre>{generatedCode || "(waiting...)"}</pre>
        </details>
      </div>
    </div>
  );
}

