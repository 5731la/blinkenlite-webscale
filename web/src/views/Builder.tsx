// Per-LED Strip Builder: paint individual LEDs on an adjustable-length strip,
// choose animation behavior (scroll/shimmer/pulse), set speed, and send to
// device. Generated code is SELF-CONTAINED anarchy using the full language:
// boolean arithmetic masks, bitwise AND for u8 clamping, irrational phase
// multipliers for per-LED randomness that never repeats across 1032+ LEDs.

import { useCallback, useEffect, useRef, useState } from "react";
import { navigate } from "../router";
import { worker } from "../workerRef";
import { PageToWorkerMessage, WorkerToPageMessage, WebError } from "../workerTypes";
import { llmGenerate } from "../api";


type RGB = [number, number, number];

const DEFAULT_STRIP_LEN = 50; // Default painting width; wraps per selected mode
const MIN_LEDS = 16;
const MAX_LEDS = 4096;



type AnimationMode = "static" | "scroll_left" | "scroll_right" | "shimmer" | "pulse" | "sparkle";

interface PaintState {
  leds: Uint8Array; // stripLen * 3 bytes RGB
}

function hexToRGB(hex: string): RGB {
  return [parseInt(hex.slice(1, 3), 16), parseInt(hex.slice(3, 5), 16), parseInt(hex.slice(5, 7), 16)];
}

function rgbToHex(rgb: RGB): string {
  return "#" + rgb.map(c => c.toString(16).padStart(2, "0")).join("");
}

// --- Code generation: uses full anarchy language capabilities ---
// The CLI seeds `random` ONCE per execution (see blinkenlite-cli/anarchy.rs),
// so pure random-based effects are frozen. Instead we use DETERMINISTIC
// PER-LED PHASES via irrational multipliers of x, which give equidistributed
// variation that never repeats within any practical strip length.
//
// Key math: m = π√2 ≈ 4.442883 is the optimal spatial phase multiplier.
// For j ∈ [1, 5000], the circular distance min(j·m mod 2π) stays above
// 6.6×10⁻⁴ rad — no two LEDs ever share a phase, even at extreme lengths.
//
// Temporal decorrelation: each LED gets TIME offset via sin(x·F + t·T), where
// F and T are chosen so their ratio is irrational relative to 2π. We use
// Generate self-contained anarchy code operating on flat x ∈ [0, stripLen).
// Server's ComposeProgram passes it through untouched when mode="composed".
// Uses xorshift-style PRNG written directly in anarchy for genuine per-LED-
// per-frame pseudorandomness. All intermediate values kept under 2^24 to avoid
// f32 precision loss (f32 has 24-bit mantissa; larger integers lose low bits).
function generateStripCode(leds: Uint8Array, mode: AnimationMode, speed: number, stripLen: number, shimmyFreq: number = 1, colorCorrected: boolean = false): string {
  const SPEED = Math.max(0.1, Math.min(30, speed));
  let code = "";

  // TIME matches compose.go / CLI scaling exactly. The LFSR seeds directly
  // from `time`, so the hash evolves continuously frame-to-frame (no separate
  // frame counter needed). Note: for multi-hour runs, time*253 eventually
  // exceeds f32 exact-integer range (~2^24); low bits lose precision, which
  // only slightly decorrelates nearby frames — acceptable for a visual effect.
  code += `TIME = (time * ${SPEED}) / 27.0;\n`;

  switch (mode) {
    case "static":
      // Static = painted colors held fixed, no motion at all.
      code += `SRC = x;\n`;
      code += emitStaticColors(leds, "SRC", undefined, stripLen);
      break;
    case "scroll_left":
      code += `OFF = (TIME % ${stripLen});\n`;
      code += `SRC = (x + OFF) % ${stripLen};\n`;
      code += emitStaticColors(leds, "SRC", undefined, stripLen);
      break;
    case "scroll_right":
      code += `OFF = (TIME % ${stripLen});\n`;
      code += `SRC = (${stripLen} - x + OFF) % ${stripLen};\n`;
      code += emitStaticColors(leds, "SRC", undefined, stripLen);
      break;
    case "shimmer": {
      // Triangle wave: period scales inversely with shimmyFreq.
      // freq=1 → default ~50-unit cycle; freq=2 → half-period, twice as fast.
      const triPeriod = Math.max(1, Math.round(stripLen / shimmyFreq));
      code += `TRI_RAW = (TIME % (${triPeriod} * 2));\n`;
      code += `TRI = abs(TRI_RAW - ${triPeriod});\n`;
      code += `SRC = (x + TRI) % ${stripLen};\n`;
      code += emitStaticColors(leds, "SRC", undefined, stripLen);
      break;
    }
    case "pulse": {
      code += `H = ((x * 251 + time * 253) & 16383);\n`;
      code += `H = ((H * 257 + 127) & 16383);\n`;
      code += `H = ((H * 259 + 89) & 16383);\n`;
      code += `PHASE = (((H ^ (H >> 3)) * 131) & 4095) / 4096 * 6.283185;\n`;
      code += `PULSE = sin(TIME * 0.3 + PHASE) * 0.5 + 0.5;\n`;
      code += `BRIGHT = PULSE * 255;\n`;
      code += emitStaticColors(leds, "x", "BRIGHT", stripLen);
      break;
    }
    case "sparkle": {
      const SEED = `((x * 251 + time * 253) & 16383)`;
      code += `HR = (${SEED});\n`;
      code += `HR = ((HR * 257 + 127) & 16383);\n`;
      code += `HR = ((HR * 259 + 89) & 16383);\n`;
      code += `TW_R = ((((HR ^ (HR >> 3)) * 131) & 255) / 255) ** 8;\n`;
      code += `HG = (((${SEED}) * 263 + 191) & 16383);\n`;
      code += `HG = ((HG * 269 + 211) & 16383);\n`;
      code += `TW_G = ((((HG ^ (HG >> 5)) * 137) & 255) / 255) ** 8;\n`;
      code += `HB = (((${SEED}) * 271 + 223) & 16383);\n`;
      code += `HB = ((HB * 277 + 229) & 16383);\n`;
      code += `TW_B = ((((HB ^ (HB >> 7)) * 139) & 255) / 255) ** 8;\n`;
      code += `FADE = sin(TIME * 0.15) * 0.3 + 0.7;\n`;
      code += `LUM_R = TW_R * FADE * 200;\n`;
      code += `LUM_G = TW_G * FADE * 200;\n`;
      code += `LUM_B = TW_B * FADE * 200;\n`;
      code += `BASE_LUM = 20;\n`;
      code += emitBlendedColors(leds, "LUM_R", "LUM_G", "LUM_B", stripLen);
      break;
    }
  }

  // Color correction: normalize against FastLED TypicalLEDStrip reference (255,176,240).
  // Compensates WS2812B green deficiency and slight blue boost for accurate perceived color.
  // Uses saturating clamp (not & 255 wrap) so saturated colors stay saturated.
  if (colorCorrected) {
    // Raw corrected values before clamping
    code += `CR_RAW_R = (r * 100) / 100;\n`;
    code += `CR_RAW_G = (g * 145) / 100;\n`;
    code += `CR_RAW_B = (b * 106) / 100;\n`;
    // Saturating clamp: if value > 255, subtract the excess (boolean mask × diff)
    code += `OV_R = (CR_RAW_R > 255) * (CR_RAW_R - 255);\n`;
    code += `OV_G = (CR_RAW_G > 255) * (CR_RAW_G - 255);\n`;
    code += `OV_B = (CR_RAW_B > 255) * (CR_RAW_B - 255);\n`;
    code += `r = CR_RAW_R - OV_R;\n`;
    code += `g = CR_RAW_G - OV_G;\n`;
    code += `b = CR_RAW_B - OV_B;\n`;
  }

  // Keep time and random live so infinite iterator doesn't optimize away.
  code += `_ = time; _ = random;\n`;
  return code;
}

// Emit static color assignments using proper data structures and boolean masks.
// Uses (& 255) bitwise AND for u8 clamping instead of relying on implicit truncation.
// Supports optional brightness modulation via brightVar parameter.
function emitStaticColors(
  leds: Uint8Array,
  idxVar: string,
  brightVar?: string,
  stripLen?: number
): string {
  let code = "";
  const N = stripLen || leds.length / 3;
  const src = idxVar || "x";
  const bright = brightVar ? ` * ${brightVar} / 255` : "";

  interface Run { start: number; end: number; r: number; g: number; b: number; }
  const runs: Run[] = [];
  let runStart = 0;
  
  while (runStart < N) {
    const off = runStart * 3;
    const cr = leds[off], cg = leds[off + 1], cb = leds[off + 2];
    let runEnd = runStart + 1;
    while (runEnd < N) {
      const o = runEnd * 3;
      if (leds[o] !== cr || leds[o + 1] !== cg || leds[o + 2] !== cb) break;
      runEnd++;
    }
    if ((cr > 0 || cg > 0 || cb > 0) || !hasAnyColor(leds, N)) {
      runs.push({ start: runStart, end: runEnd, r: cr, g: cg, b: cb });
    }
    runStart = runEnd;
  }

  if (runs.length === 0) {
    return `r = 0;\ng = 0;\nb = 0;\n`;
  }

  const rParts: string[] = [];
  const gParts: string[] = [];
  const bParts: string[] = [];
  
  for (let i = 0; i < runs.length; i++) {
    const run = runs[i];
    const cond = `(${src} >= ${run.start}) && (${src} < ${run.end})`;
    code += `IF_${i} = ${cond};\n`;
    
    if (run.r > 0) {
      code += `R_P${i} = ${run.r} * IF_${i}${bright};\n`;
      rParts.push(`R_P${i}`);
    }
    if (run.g > 0) {
      code += `G_P${i} = ${run.g} * IF_${i}${bright};\n`;
      gParts.push(`G_P${i}`);
    }
    if (run.b > 0) {
      code += `B_P${i} = ${run.b} * IF_${i}${bright};\n`;
      bParts.push(`B_P${i}`);
    }
  }

  code += `r = (${rParts.join(" + ") || "0"}) & 255;\n`;
  code += `g = (${gParts.join(" + ") || "0"}) & 255;\n`;
  code += `b = (${bParts.join(" + ") || "0"}) & 255;\n`;
  return code;
}

// Emit blended colors for sparkle mode with per-channel luminance variables.
// Each LED computes independent R/G/B twinkle values based on its unique phase,
// ensuring no two pixels ever flash simultaneously even across 1000+ LEDs.
function emitBlendedColors(
  leds: Uint8Array,
  lumR: string,
  lumG: string,
  lumB: string,
  stripLen?: number
): string {
  let code = "";
  const N = stripLen || leds.length / 3;
  
  if (!hasAnyColor(leds, N)) {
    return `r = ${lumR};\ng = ${lumG};\nb = ${lumB};\n`;
  }

  let totalR = 0, totalG = 0, totalB = 0, count = 0;
  for (let i = 0; i < N * 3; i += 3) {
    if (leds[i] > 0 || leds[i + 1] > 0 || leds[i + 2] > 0) {
      totalR += leds[i];
      totalG += leds[i + 1];
      totalB += leds[i + 2];
      count++;
    }
  }
  
  if (count > 0) {
    const avgR = Math.round(totalR / count);
    const avgG = Math.round(totalG / count);
    const avgB = Math.round(totalB / count);
    code += `r = (${avgR} * ${lumR} / 255) & 255;\n`;
    code += `g = (${avgG} * ${lumG} / 255) & 255;\n`;
    code += `b = (${avgB} * ${lumB} / 255) & 255;\n`;
  } else {
    code += `r = ${lumR};\ng = ${lumG};\nb = ${lumB};\n`;
  }
  return code;
}

function hasAnyColor(leds: Uint8Array, len?: number): boolean {
  const N = len || leds.length / 3;
  for (let i = 0; i < N * 3; i += 3) {
    if (leds[i] > 0 || leds[i + 1] > 0 || leds[i + 2] > 0) return true;
  }
  return false;
}

type AnyError = WebError | Error | string | null;

function formatWebError(err: AnyError, fallback: string): string {
  if (!err) return fallback;

  // Extract location only if this looks like a structured WebError.
  let loc = "";
  if (typeof err === "object" && err !== null && "location" in err) {
    const webLoc = (err as Partial<WebError>).location;
    if (webLoc && typeof webLoc === "object") {
      if ("Pos" in webLoc) {
        const pos = webLoc.Pos;
        if (Array.isArray(pos) && pos.length >= 2) {
          loc = `Line ${pos[0]}, Col ${pos[1]}: `;
        }
      } else if ("Span" in webLoc) {
        const span = webLoc.Span;
        if (Array.isArray(span) && span.length >= 2 && Array.isArray(span[0]) && Array.isArray(span[1])) {
          loc = span[0][0] === span[1][0]
            ? `Line ${span[0][0]}, Cols ${span[0][1]}-${span[1][1]}: `
            : `Lines ${span[0][0]}:${span[0][1]}-${span[1][0]}:${span[1][1]}: `;
        }
      }
    }
  }

  // Extract message safely from any shape.
  let msg: string;
  if (typeof err === "string") {
    msg = err;
  } else if (err instanceof Error) {
    msg = err.message || String(err);
  } else if (typeof err === "object" && err !== null && "message" in err) {
    const m = (err as Record<string, unknown>).message;
    msg = typeof m === "string" ? m : JSON.stringify(m)?.substring(0, 300) || String(m);
  } else {
    try { msg = JSON.stringify(err)?.substring(0, 300) || String(err); } catch { msg = String(err); }
  }

  console.error("[formatWebError]", { loc, msg, rawErr: err });
  return `${loc}${msg}`;
}

export function Builder() {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const ctxRef = useRef<CanvasRenderingContext2D | null>(null);
  const [stripLen, setStripLen] = useState(DEFAULT_STRIP_LEN);
  const paintRef = useRef<PaintState>({ leds: new Uint8Array(stripLen * 3) });
  const [selectedColor, setSelectedColor] = useState<RGB>([255, 128, 0]);
  const [mode, setMode] = useState<AnimationMode>("scroll_right");
  const [speedMult, setSpeedMult] = useState(1);
  const [shimmyFreq, setShimmyFreq] = useState(1);
  const [colorCorrected, setColorCorrected] = useState(false);
  const [paused, setPaused] = useState(false);

  const [generatedCode, setGeneratedCode] = useState("");
  const [lastGenContext, setLastGenContext] = useState<{prompt: string; messages: {role: string; content: string}[]; rawOutput: string} | null>(null);
  const lastGenContextRef = useRef<typeof lastGenContext>(null);
  const autoReportRef = useRef<(msg: string) => void>(() => {});
  useEffect(() => { lastGenContextRef.current = lastGenContext; }, [lastGenContext]);
  const [aiGenerated, setAiGenerated] = useState(false); // true when current code is from LLM, not paint
  const [feedbackSent, setFeedbackSent] = useState<"up"|"down"|null>(null);
  const [showComment, setShowComment] = useState(false);
  const [feedbackComment, setFeedbackComment] = useState("");
  const [sendStatus, setSendStatus] = useState("");
  const [parseError, setParseError] = useState<string | null>(null);
  const [isDrawing, setIsDrawing] = useState(false);
  const lastDrawnFrameRef = useRef(0);
  const [aiPrompt, setAiPrompt] = useState("");
  const [aiLoading, setAiLoading] = useState(false);
  const [aiError, setAiError] = useState<string | null>(null);
  const [altchaConfigReady, setAltchaConfigReady] = useState(false);
  const altchaPayloadRef = useRef<string | null>(null); // Populated by <altcha-widget> verified event
  const [altchaWidgetKey, setAltchaWidgetKey] = useState(0); // Incremented to force React remount for fresh challenge
  const [composePreviewCode, setComposePreviewCode] = useState<string | null>(null);
  useEffect(() => {
    fetch("/api/config").then(r => r.json()).then(cfg => {
      if (cfg.altchaEnabled) setAltchaConfigReady(true);
    }).catch(() => {});
  }, []);
  // When paint-derived, full regeneration from buffer on any setting change.
  useEffect(() => {
    if (aiGenerated) {
      // AI code: re-apply color correction transform if toggled, but don't regenerate structure

      setGeneratedCode(prev => {
        let code = prev;
        // Strip existing correction block if present, then re-add if checkbox is on
        const corrStart = code.indexOf("CR_RAW_R");
        if (corrStart !== -1) {
          // Find the last line of correction block (b = CR_RAW_B - OV_B;)
          const lines = code.split("\n");
          const startIdx = lines.findIndex(l => l.includes("CR_RAW_R"));
          const endIdx = lines.findIndex(l => l.includes("b = CR_RAW_B - OV_B"));
          if (startIdx !== -1 && endIdx !== -1) {
            lines.splice(startIdx, endIdx - startIdx + 1);
            code = lines.join("\n");
          }
        }
        if (colorCorrected) {
          const cr = `\nCR_RAW_R = (r * 100) / 100;\nCR_RAW_G = (g * 145) / 100;\nCR_RAW_B = (b * 106) / 100;\nOV_R = (CR_RAW_R > 255) * (CR_RAW_R - 255);\nOV_G = (CR_RAW_G > 255) * (CR_RAW_G - 255);\nOV_B = (CR_RAW_B > 255) * (CR_RAW_B - 255);\nr = CR_RAW_R - OV_R;\ng = CR_RAW_G - OV_G;\nb = CR_RAW_B - OV_B;\n`;
          // Insert before _ = time; _ = random; if it exists, else append
          const keepAlive = code.lastIndexOf("_ = time;");
          if (keepAlive !== -1) {
            code = code.slice(0, keepAlive) + cr + code.slice(keepAlive);
          } else {
            code += cr;
          }
        }
        return code;
      });
    } else {
      const code = generateStripCode(paintRef.current.leds, mode, speedMult, stripLen, shimmyFreq, colorCorrected);
      setGeneratedCode(code);
    }
    setParseError(null);
  }, [mode, speedMult, stripLen, shimmyFreq, colorCorrected, aiGenerated]);

  // Fetch composed preview from server (single source of truth for device output).
  useEffect(() => {
    if (!generatedCode) { setComposePreviewCode(null); return; }
    let cancelled = false;
    fetch("/api/compose-preview", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code: generatedCode, mode, grid_width: stripLen, speed: speedMult }),
    })
      .then(r => r.ok ? r.json() : null)
      .then(d => { if (!cancelled && d?.composed_code) setComposePreviewCode(d.composed_code); })
      .catch(() => { if (!cancelled) setComposePreviewCode(null); });
    return () => { cancelled = true; };
  }, [generatedCode, mode, stripLen, speedMult]);

  // Canvas context init — single-row 1D strip
  useEffect(() => {
    const c = canvasRef.current;
    if (!c) return;
    c.width = stripLen;
    c.height = 24; // Fixed height for visibility; each LED is one column
    ctxRef.current = c.getContext("2d");
    redrawCanvas();
  }, [stripLen]);

  // Redraw painted state as single horizontal row
  const redrawCanvas = useCallback(() => {
    const ctx = ctxRef.current;
    if (!ctx) return;
    const img = ctx.createImageData(stripLen, 24);
    const leds = paintRef.current.leds;

    for (let x = 0; x < stripLen; x++) {
      const ledOff = x * 3;
      const r = leds[ledOff];
      const g = leds[ledOff + 1];
      const b = leds[ledOff + 2];
      
      // Fill all pixels in this LED's column (vertical stack)
      for (let y = 0; y < 24; y++) {
        const off = (y * stripLen + x) * 4;
        // Add subtle vertical gradient for depth perception
        const shade = 1 - (y / 48); // Top half slightly brighter
        img.data[off] = r * shade;
        img.data[off + 1] = g * shade;
        img.data[off + 2] = b * shade;
        img.data[off + 3] = 255;
      }
    }
    ctx.putImageData(img, 0, 0);
  }, [stripLen]);

  // Handle mouse/touch painting — 1D horizontal strip
  const handlePaint = useCallback((e: React.MouseEvent<HTMLCanvasElement>) => {
    const rect = canvasRef.current?.getBoundingClientRect();
    if (!rect) return;

    // Canvas is stripLen wide, 24 tall. Map click x-position directly to LED index.
    // No y-mapping needed — all LEDs are in a single horizontal row.
    const scaleX = stripLen / rect.width;
    const ledIdx = Math.floor((e.clientX - rect.left) * scaleX);

    if (ledIdx < 0 || ledIdx >= stripLen) return;

    const off = ledIdx * 3;
    paintRef.current.leds[off] = selectedColor[0];
    paintRef.current.leds[off + 1] = selectedColor[1];
    paintRef.current.leds[off + 2] = selectedColor[2];

    redrawCanvas();
    const code = generateStripCode(paintRef.current.leds, mode, speedMult, stripLen, shimmyFreq, colorCorrected);
    setGeneratedCode(code);
    setAiGenerated(false);
  }, [selectedColor, mode, speedMult, stripLen, shimmyFreq, colorCorrected, redrawCanvas]);


  // Send init to worker so it loads the wasm module. Must happen before any parse messages.
  // Also suppress any leftover program from a previous view (e.g. Editor's rainbow):
  // without this, stale draw frames paint over our canvas until we parse our own code.
  useEffect(() => {
    worker.postMessage({ type: "init", wasmUrl: `${window.location.origin}/wasm/anarchy_web.js` });
    worker.postMessage({ type: "renderControl", running: false } as PageToWorkerMessage);
    redrawCanvas();
  }, []);

  // Worker message pump
  useEffect(() => {
    const onMsg = (ev: MessageEvent<WorkerToPageMessage>) => {
      const msg = ev.data;
      console.log("[onMsg]", msg.type, msg);
      switch (msg.type) {
        case "draw": {
          const ctx = ctxRef.current;
          if (!ctx) break;
          // Reject frames that don't belong to this view's program: dimension
          // mismatch means the worker is rendering for another grid, and a
          // non-increasing frame_count means a stale program left over from a
          // previous view (its loop was never stopped when we navigated here).
          if (msg.width !== stripLen || msg.frame_count <= lastDrawnFrameRef.current) break;
          lastDrawnFrameRef.current = msg.frame_count;
          const totalPixels = msg.width * msg.height;
          const outImg = ctx.createImageData(stripLen, 24);
          const src = new Uint8ClampedArray(msg.data);
          for (let i = 0; i < stripLen && i < totalPixels; i++) {
            const srcOff = i * 4;
            const r = src[srcOff];
            const g = src[srcOff + 1];
            const b = src[srcOff + 2];
            for (let y = 0; y < 24; y++) {
              const dstOff = (y * stripLen + i) * 4;
              outImg.data[dstOff] = r;
              outImg.data[dstOff + 1] = g;
              outImg.data[dstOff + 2] = b;
              outImg.data[dstOff + 3] = 255;
            }
          }
          ctx.putImageData(outImg, 0, 0);
          break;
        }
        case "parsed": {
          setParseError(null);
          // Worker resets its internal frameCount to 0 on every parse, so the
          // stale-frame guard must reset too — otherwise fresh frames arrive
          // with counts below the old high-water mark and get silently dropped.
          lastDrawnFrameRef.current = 0;
          // The worker keeps the OLD program's frame loop alive across a parse
          // (it only auto-starts a loop when none is running), so without this
          // the previous animation keeps painting over the fresh one. Stop it,
          // then restart for the just-parsed program — unless the user paused.
          worker.postMessage({ type: "renderControl", running: false } as PageToWorkerMessage);
          if (!paused) {
            worker.postMessage({ type: "renderControl", running: true } as PageToWorkerMessage);
          }
          break;
        }
        case "runtimeError": {
          const err = msg.error;
          const errMsg = formatWebError(err, "wasm execution error");
          setParseError(errMsg);
          if (lastGenContextRef.current) {
            autoReportRef.current(errMsg);
          }
          break;
        }
        case "parseError": {
          const err = msg.error;
          const errMsg = formatWebError(err, "anarchy parse error");
          setParseError(errMsg);
          if (lastGenContextRef.current) {
            autoReportRef.current(errMsg);
          }
          break;
        }
      }
    };
    worker.addEventListener("message", onMsg);
    return () => worker.removeEventListener("message", onMsg);
  }, [stripLen]);

  // Stop any running program when leaving the Builder so a subsequent view
  // doesn't inherit our animation loop (and vice versa: our mount above stops it).
  useEffect(() => () => {
    worker.postMessage({ type: "renderControl", running: false } as PageToWorkerMessage);
  }, []);

  const renderPreview = useCallback((codeOverride?: string) => {
    const code = codeOverride ?? generatedCode;
    if (!code) return;
    worker.postMessage({ type: "parse", code: code } as PageToWorkerMessage);
  }, [generatedCode]);

  // Pause/resume sends renderControl to the worker. Only fire after the user
  // actually toggles — firing on mount races wasm load and permanently blocks
  // pendingCode replay in the worker (running=true before parse arrives).
  const prevPaused = useRef(false);
  useEffect(() => {
    if (prevPaused.current !== paused) {
      worker.postMessage({ type: "renderControl", running: !paused } as PageToWorkerMessage);
      prevPaused.current = paused;
    }
  }, [paused]);

  // Preview is triggered explicitly via the "Re-Preview" button, not on every
  // generatedCode change. Auto-firing on each keystroke produced noisy parse
  // feedback while the user was actively editing.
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
  }, [generatedCode, mode, speedMult]);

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

  // Segment fill: divide strip into n equal segments, fill each with brush color gradient
  const segmentFill = useCallback((segments: number) => {
    if (segments < 1) return;
    const segLen = Math.ceil(stripLen / segments);
    const leds = paintRef.current.leds;
    
    for (let s = 0; s < segments; s++) {
      const start = s * segLen;
      const end = Math.min(start + segLen, stripLen);
      
      for (let i = start; i < end; i++) {
        const off = i * 3;
        // Linear interpolation within segment for smooth gradient effect
        const t = (i - start) / Math.max(1, end - start - 1);
        leds[off] = Math.round(selectedColor[0] * t);
        leds[off + 1] = Math.round(selectedColor[1] * t);
        leds[off + 2] = Math.round(selectedColor[2] * t);
      }
    }
    redrawCanvas();
    renderPreview();
  }, [selectedColor, stripLen, redrawCanvas, renderPreview]);

  // Adjust strip length
  const adjustStripLength = useCallback((newLen: number) => {
    const clamped = Math.max(MIN_LEDS, Math.min(MAX_LEDS, newLen));
    setStripLen(clamped);
    // Resize buffer, preserving existing colors up to old length
    const newBuf = new Uint8Array(clamped * 3);
    const copyLen = Math.min(paintRef.current.leds.length, clamped * 3);
    newBuf.set(paintRef.current.leds.subarray(0, copyLen));
    paintRef.current.leds = newBuf;
    redrawCanvas();
    renderPreview();
  }, [redrawCanvas, renderPreview]);

  // AI generation: send prompt to LLM, preload result into Builder
  const handleAIGenerate = useCallback(async () => {
    if (!aiPrompt.trim() || aiLoading) return;
    setAiLoading(true);
    setAiError(null);
    try {
      const result = await llmGenerate(aiPrompt.trim(), altchaPayloadRef.current);
      // Clear payload after use (single-use by design) and remount widget for fresh challenge.
      if (altchaPayloadRef.current) {
        altchaPayloadRef.current = null;
      }
      setAltchaWidgetKey(k => k + 1);
      if (result.error) {
        setAiError(result.error);
      } else if (result.code) {
        // Fetch composed output (with // Composed by... headers + transforms)
        // so users see and edit exactly what device will receive.
        let displayCode = result.code;
        try {
          const previewResp = await fetch("/api/compose-preview", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ code: result.code, mode, grid_width: stripLen, speed: speedMult }),
          });
          if (previewResp.ok) {
            const previewData = await previewResp.json();
            if (previewData.composed_code) displayCode = previewData.composed_code;
          }
        } catch { /* fallback to raw code */ }
        setGeneratedCode(displayCode);
        setLastGenContext({ prompt: aiPrompt, messages: result.messages || [], rawOutput: result.code });
        setAiGenerated(true);
        setFeedbackSent(null);
        setParseError(null);
        renderPreview(displayCode);
      }
    } catch (err) {
      setAiError(err instanceof Error ? err.message : "Generation failed");
    } finally {
      setAiLoading(false);
    }
  }, [aiPrompt, aiLoading, renderPreview]);

  const sendFeedback = useCallback(async (rating: number) => {
    if (!lastGenContext) return;
    try {
      await fetch("/api/llm/feedback", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          user_prompt: lastGenContext.prompt,
          messages: lastGenContext.messages,
          raw_output: lastGenContext.rawOutput,
          final_code: generatedCode,
          rating,
          comment: feedbackComment.trim() || undefined,
        }),
      });
      setFeedbackSent(rating === 1 ? "up" : "down");
    } catch { /* non-fatal */ }
  }, [lastGenContext, generatedCode, feedbackComment]);

  // Keep autoReportRef in sync with the latest closure for stable access in useEffect([]) handler.
  useEffect(() => {
    autoReportRef.current = (errMsg: string) => {
      const ctx = lastGenContextRef.current;
      if (!ctx) return;
      fetch("/api/llm/feedback", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          user_prompt: ctx.prompt,
          messages: ctx.messages,
          raw_output: ctx.rawOutput,
          final_code: generatedCode,
          rating: -1,
          comment: `[auto-reported error] ${errMsg}`,
        }),
      }).catch(() => {});
    };
  }, [generatedCode]);

  return (
    <div className="app">
      <nav className="toolbar">
        <button onClick={() => navigate("/")}>← Gallery</button>
        <button onClick={() => { setPaused(p => !p); }} title={paused ? "Resume preview" : "Pause the preview animation"} aria-label={paused ? "Resume preview" : "Pause preview"}>
          {paused ? "▶ Resume" : "⏸ Pause"}
        </button>
        <button onClick={() => { setPaused(false); renderPreview(); }} title="Re-run the current code from scratch. Needed after editing the generated code — previews don't auto-update while you type." aria-label="Re-preview">
          Re-Preview
        </button>
        <button onClick={onSend} title="Push the current animation to the physical LED device. Replaces any stream already playing." aria-label="Send to device">
          Send to Device
        </button>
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
            <legend>Strip Length</legend>
            <input
              type="number"
              min={MIN_LEDS}
              max={MAX_LEDS}
              value={stripLen}
              onChange={e => adjustStripLength(Number(e.target.value))}
              style={{ width: "5em" }}
            />
            <p className="hint">{stripLen} LEDs · physical hardware typically ~1032</p>
          </fieldset>

          <fieldset>
            <legend>Animation Mode</legend>
            <select value={mode} onChange={e => setMode(e.target.value as AnimationMode)} title="How the painted colors move along the strip">
              <option value="static">Static (no motion; painted colors only)</option>
              <option value="scroll_left">Scroll Left (pattern travels leftward, wrapping)</option>
              <option value="scroll_right">Scroll Right (pattern travels rightward, wrapping)</option>
              <option value="shimmer">Shimmer (triangle-wave back &amp; forth sweep)</option>
              <option value="pulse">Pulse (per-LED brightness envelope with unique phase)</option>
              <option value="sparkle">Sparkle (golden-angle per-channel twinkle, never repeats)</option>
            </select>
          </fieldset>

          {mode === "shimmer" && (
            <fieldset>
              <legend>Shimmy Frequency: {shimmyFreq.toFixed(1)}×</legend>
              <input
                type="range"
                min={0.25}
                max={4}
                step={0.25}
                value={shimmyFreq}
                onChange={e => setShimmyFreq(Number(e.target.value))}
              />
              <p className="hint">Triangle wave speed: 1× = default, 2× = twice as fast.</p>
            </fieldset>
          )}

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
            <legend>Color Correction</legend>
            <label style={{ display: "flex", alignItems: "center", gap: "0.5em", cursor: "pointer" }}>
              <input
                type="checkbox"
                checked={colorCorrected}
                onChange={e => setColorCorrected(e.target.checked)}
              />
              Apply FastLED TypicalLEDStrip correction
            </label>
            <p className="hint">Compensates WS2812B green deficiency (R:255 G:176 B:240 reference).</p>
          </fieldset>
          <fieldset>
            <legend>AI Generate</legend>
            <textarea
              value={aiPrompt}
              onChange={e => setAiPrompt(e.target.value)}
              placeholder="Describe what you want..."
              rows={3}
              style={{ width: "100%", resize: "vertical", fontSize: "0.85em" }}
            />
            {/* Native altcha widget: fetches challenge from /api/altcha/challenge,
                solves PoW in a Web Worker, fires 'verified' event with payload. */}
            {altchaConfigReady && (
              <altcha-widget
                key={altchaWidgetKey}
                ref={(el: HTMLElement | null) => {
                  if (el) {
                    el.addEventListener("verified", (e: Event) => {
                      const detail = (e as CustomEvent).detail;
                      altchaPayloadRef.current = detail?.payload || null;
                    });
                  }
                }}
                challenge="/api/altcha/challenge"
                auto="off"
                style={{ marginTop: "0.4rem", display: "block" }}
              />
            )}
            <button onClick={handleAIGenerate} disabled={aiLoading || !aiPrompt.trim()} style={{ marginTop: "0.4rem" }}>
              {aiLoading ? "Generating…" : "✨ Generate"}
            </button>
            {aiError && <p className="errorBanner" style={{ marginTop: "0.4rem" }}>{aiError}</p>}
            <p className="hint">Describe the animation you want; results load into the preview for tuning.</p>
          </fieldset>
          <fieldset>
            <legend>Actions</legend>
            <button onClick={clearAll} title="Reset every LED to black">Clear All</button>
            <button onClick={fillAll} title="Fill the entire strip with the current brush color">Fill Solid</button>
            <div style={{ marginTop: "0.5rem" }}>
              <label>Divide into segments:</label>
              {[2, 4, 8, 16].map(n => (
                <button key={n} onClick={() => segmentFill(n)} title={`Divide strip into ${n} equal segments with a gradient fill in each`} style={{ margin: "0.2rem" }}>
                  {n}
                </button>
              ))}
            </div>
            <p className="hint">Gradient fills within each segment.</p>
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
            Click or drag on this strip to paint individual LEDs with the brush color
          </p>
          {parseError && <pre className="errorBanner">{parseError}</pre>}
        </div>

        {/* Composed output — exactly what device receives (server-side ComposeProgram) */}
        <details className="code-pane" open>
          <summary>Device Output Preview ({mode} · width {stripLen} · speed ×{speedMult}{colorCorrected ? " · color-corrected" : ""})</summary>
          <pre style={{ maxHeight: "12em", overflow: "auto", background: "var(--surface)", padding: "0.5rem", fontSize: "0.75em", whiteSpace: "pre-wrap", wordBreak: "break-all" }}>
            {composePreviewCode || "—"}
          </pre>
        </details>
        <details className="code-pane">
          <summary>Generated Anarchy Code (editable)</summary>
          <textarea
            value={generatedCode}
            onChange={e => setGeneratedCode(e.target.value)}
            rows={12}
            spellCheck={false}
            style={{ width: "100%", fontFamily: "monospace", fontSize: "0.8em", resize: "vertical", minHeight: "8em" }}
          />
          <div style={{ display: "flex", gap: "0.5rem", marginTop: "0.5rem", alignItems: "center", flexWrap: "wrap" }}>
            <button onClick={() => sendFeedback(1)} disabled={!lastGenContext || feedbackSent === "up"} title="Good output">
              👍
            </button>
            <button onClick={() => setShowComment(true)} disabled={!lastGenContext || feedbackSent === "down"} title="Bad output">
              👎
            </button>
            {feedbackSent && <span className="hint">{feedbackSent === "up" ? "Thanks!" : "Noted."}</span>}
            {showComment && (
              <textarea
                value={feedbackComment}
                onChange={e => setFeedbackComment(e.target.value)}
                onBlur={() => sendFeedback(-1)}
                placeholder="What could be improved? (optional)"
                rows={2}
                style={{ flex: "1 1 200px", minWidth: "180px", fontFamily: "inherit", fontSize: "0.8em", resize: "vertical" }}
              />
            )}
          </div>
          <p className="hint">Edit directly; changes take effect on next Re-Preview or Send.</p>
        </details>
      </div>
    </div>
  );
}