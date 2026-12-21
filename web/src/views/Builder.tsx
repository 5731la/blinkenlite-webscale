// Per-LED Strip Builder: paint individual LEDs on a 1032-pixel strip, choose
// animation behavior (scroll/shimmer/pulse), set FPS, and send to device.
// Generated anarchy code is infinite and uses TIME for continuous motion.

import { useCallback, useEffect, useRef, useState } from "react";
import { navigate } from "../router";
import { worker } from "../workerRef";
import { PageToWorkerMessage, WorkerToPageMessage } from "../workerTypes";

type RGB = [number, number, number];

const STRIP_WIDTH = 1032;
const PREVIEW_COLS = 258; // Show 258 pixels per row in preview grid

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
function generateStripCode(leds: Uint8Array, mode: AnimationMode, fps: number): string {
  const SPEED = Math.max(0.5, Math.min(30, fps / 10));
  let code = "";

  // Map x ∈ [0,1032) to our strip index
  code += `STRIP_X = (x * ${PREVIEW_COLS}) / ${STRIP_WIDTH};\n`;
  code += `IDX = STRIP_X & 4294967295;\n`;

  // Encode painted colors: sample from the painted data at runtime via time-modulo
  // For static mode, we embed color data directly into generated expressions.
  // For animated modes, we use TIME offsets.

  switch (mode) {
    case "static":
      // Direct lookup: encode all 1032 colors as conditional chains
      // Optimized: only emit non-black segments
      emitStaticColors(code, leds);
      break;
    case "scroll_left":
      code += `OFF = (time * ${SPEED}) % ${STRIP_WIDTH};\n`;
      code += `SRC = (IDX + OFF) % ${STRIP_WIDTH};\n`;
      emitStaticColors(code, leds, "SRC");
      break;
    case "scroll_right":
      code += `OFF = (time * ${SPEED}) % ${STRIP_WIDTH};\n`;
      code += `SRC = (${STRIP_WIDTH} - IDX + OFF) % ${STRIP_WIDTH};\n`;
      emitStaticColors(code, leds, "SRC");
      break;
    case "shimmer":
      // Triangle wave oscillation
      code += `TRI_RAW = ((time * ${SPEED}) % (${STRIP_WIDTH} * 2));\n`;
      code += `TRI = abs(TRI_RAW - ${STRIP_WIDTH});\n`;
      code += `SRC = (IDX + TRI) % ${STRIP_WIDTH};\n`;
      emitStaticColors(code, leds, "SRC");
      break;
    case "pulse":
      // Brightness envelope over time
      code += `PULSE = sin(time * ${SPEED * 0.3}) * 0.5 + 0.5;\n`;
      code += `BRIGHT = PULSE * 255;\n`;
      emitStaticColors(code, leds, "IDX", "BRIGHT");
      break;
    case "sparkle":
      // Random sparkles against dark background
      code += `SPARK = random ** 6;\n`;
      code += `FADE = sin(time * ${SPEED * 0.2}) * 0.5 + 0.5;\n`;
      code += `LUM = SPARK * FADE * 255;\n`;
      code += `BASE_LUM = 30;\n`;
      code += `TOTAL = LUM + BASE_LUM;\n`;
      // Blend painted colors with sparkle luminance
      emitBlendedColors(code, leds, "TOTAL");
      break;
  }

  // Infinite loop guarantee
  code += `_ = time; _ = random;\n`;

  return code;
}

// Emit static color assignments for each painted segment
function emitStaticColors(code: string, leds: Uint8Array, idxVar?: string, brightVar?: string) {
  const src = idxVar || "IDX";
  const bright = brightVar ? `* ${brightVar} / 255` : "";

  // Group consecutive same-color LEDs into runs
  let runStart = 0;
  while (runStart < STRIP_WIDTH) {
    const startOff = runStart * 3;
    const cr = leds[startOff], cg = leds[startOff + 1], cb = leds[startOff + 2];
    
    // Skip pure black runs unless it's the only color
    if (cr === 0 && cg === 0 && cb === 0 && !hasAnyColor(leds)) {
      runStart++;
      continue;
    }

    let runEnd = runStart + 1;
    while (runEnd < STRIP_WIDTH) {
      const off = runEnd * 3;
      if (leds[off] !== cr || leds[off + 1] !== cg || leds[off + 2] !== cb) break;
      runEnd++;
    }

    // Only emit if there's visible color OR brightness modulation
    if ((cr > 0 || cg > 0 || cb > 0) || bright) {
      code += `IF_${runStart}_${runEnd} = (${src} >= ${runStart}) && (${src} < ${runEnd});\n`;
    }

    if (runEnd - runStart > 0) {
      if (cr === 0 && cg === 0 && cb === 0) {
        // Black region — contributes nothing
      } else {
        code += `R_PART_${runStart} = ${cr} * IF_${runStart}_${runEnd} ${bright};\n`;
        code += `G_PART_${runStart} = ${cg} * IF_${runStart}_${runEnd} ${bright};\n`;
        code += `B_PART_${runStart} = ${cb} * IF_${runStart}_${runEnd} ${bright};\n`;
      }
    }

    runStart = runEnd;
  }

  // Accumulate final values
  const parts = [];
  for (let i = 0; i < STRIP_WIDTH; i++) {
    if (code.includes(`R_PART_${i}_`)) {
      parts.push(`R_PART_${i}`);
    }
  }
  if (parts.length > 0) {
    code += `r = ${parts.join(" + ")};\n`;
    code += `g = ${parts.filter((_, i) => code.includes(`G_PART_${i}_`)).map(p => p.replace("R_", "G_")).join(" + ")};\n`;
    code += `b = ${parts.filter((_, i) => code.includes(`B_PART_${i}_`)).map(p => p.replace("R_", "B_")).join(" + ")};\n`;
  } else {
    code += `r = 0; g = 0; b = 0;\n`;
  }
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
  const [fps, setFps] = useState(15);
  const [generatedCode, setGeneratedCode] = useState("");
  const [sendStatus, setSendStatus] = useState("");
  const [parseError, setParseError] = useState<string | null>(null);
  const [workerReady, setWorkerReady] = useState(false);
  const [isDrawing, setIsDrawing] = useState(false);

  // Regenerate code when inputs change
  useEffect(() => {
    const code = generateStripCode(paintRef.current.leds, mode, fps);
    setGeneratedCode(code);
    setParseError(null);
  }, [mode, fps]);

  // Canvas context init — show strip as horizontal rows
  useEffect(() => {
    const c = canvasRef.current;
    if (!c) return;
    c.width = PREVIEW_COLS;
    c.height = Math.ceil(STRIP_WIDTH / PREVIEW_COLS);
    ctxRef.current = c.getContext("2d");
    redrawCanvas();
  }, []);

  // Redraw the painted state on canvas
  const redrawCanvas = useCallback(() => {
    const ctx = ctxRef.current;
    if (!ctx) return;
    const img = ctx.createImageData(PREVIEW_COLS, Math.ceil(STRIP_WIDTH / PREVIEW_COLS));
    const leds = paintRef.current.leds;
    
    for (let y = 0; y < img.height; y++) {
      for (let x = 0; x < img.width; x++) {
        const pixIdx = y * PREVIEW_COLS + x;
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
  }, []);

  // Handle mouse/touch painting
  const handlePaint = useCallback((e: React.MouseEvent<HTMLCanvasElement>) => {
    const rect = canvasRef.current?.getBoundingClientRect();
    if (!rect) return;
    
    const scaleX = PREVIEW_COLS / rect.width;
    const scaleY = Math.ceil(STRIP_WIDTH / PREVIEW_COLS) / rect.height;
    const px = Math.floor((e.clientX - rect.left) * scaleX);
    const py = Math.floor((e.clientY - rect.top) * scaleY);
    const pixIdx = py * PREVIEW_COLS + px;
    
    if (pixIdx < 0 || pixIdx >= STRIP_WIDTH) return;
    
    const off = pixIdx * 3;
    paintRef.current.leds[off] = selectedColor[0];
    paintRef.current.leds[off + 1] = selectedColor[1];
    paintRef.current.leds[off + 2] = selectedColor[2];
    
    redrawCanvas();
    
    // Immediate re-preview feedback
    if (workerReady) {
      const code = generateStripCode(paintRef.current.leds, mode, fps);
      worker.postMessage({ type: "parse", code } as PageToWorkerMessage);
    }
  }, [selectedColor, mode, fps, redrawCanvas, workerReady]);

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
          setWorkerReady(true);
          break;
      }
    };
    worker.addEventListener("message", onMsg);
    return () => worker.removeEventListener("message", onMsg);
  }, []);

  const renderPreview = useCallback(() => {
    if (!generatedCode || !workerReady) return;
    worker.postMessage({
      type: "parse",
      code: generatedCode,
    } as PageToWorkerMessage);
  }, [generatedCode, workerReady]);

  useEffect(() => {
    if (generatedCode && workerReady) renderPreview();
  }, [generatedCode, workerReady, renderPreview]);

  // Send to device
  const onSend = useCallback(async () => {
    setSendStatus("sending…");
    try {
      const resp = await fetch("/api/send", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          code: generatedCode,
          mode: mode === "static" ? "repeat" : mode,
          grid_width: 56,
          speed: fps / 10,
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
  }, [generatedCode, mode, fps]);

  // Clear all LEDs
  const clearAll = useCallback(() => {
    paintRef.current.leds.fill(0);
    redrawCanvas();
    if (workerReady) renderPreview();
  }, [redrawCanvas, workerReady, renderPreview]);

  // Fill entire strip with current color
  const fillAll = useCallback(() => {
    const leds = paintRef.current.leds;
    for (let i = 0; i < leds.length; i += 3) {
      leds[i] = selectedColor[0];
      leds[i + 1] = selectedColor[1];
      leds[i + 2] = selectedColor[2];
    }
    redrawCanvas();
    if (workerReady) renderPreview();
  }, [selectedColor, redrawCanvas, workerReady, renderPreview]);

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
            <legend>Speed: {fps} FPS</legend>
            <input
              type="range"
              min={1}
              max={60}
              value={fps}
              onChange={e => setFps(Number(e.target.value))}
            />
            <input
              type="number"
              min={1}
              max={60}
              value={fps}
              onChange={e => setFps(Math.max(1, Math.min(60, Number(e.target.value))))}
              style={{ width: "4em" }}
            />
            <p className="hint">Lower = slower, more ambient. Backend handles LED refresh.</p>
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
            onMouseDown={(e) => { setIsDrawing(true); handlePaint(e); }}
            onMouseMove={(e) => { if (isDrawing) handlePaint(e); }}
            onMouseUp={() => setIsDrawing(false)}
            onMouseLeave={() => setIsDrawing(false)}
          />
          <p className="caption">
            Paint on the strip below · {PREVIEW_COLS}×{Math.ceil(STRIP_WIDTH / PREVIEW_COLS)} preview · 
            {mode} · {fps} FPS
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

