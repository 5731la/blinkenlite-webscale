// Preview render worker: owns the wasm instance and the frame loop.
// Protocol mirrors anarchy_web/www/worker.ts; the wasm pkg is loaded from
// /wasm/ (copied in at container build time, per PLAN §6.1). Without a pkg
// present the worker stays idle — the editor keeps working, preview simply
// shows nothing until the real module lands.
//
// Contract with the page:
//   parse(code)             → returns ParseResult {parseError, parsed} for
//                             direct callers; across the message boundary it
//                             posts "parsed" on success or "parseError" on
//                             failure (postMessage cannot carry return values).
//   renderControl{running}  → start/stop the frame loop. While running each
//                             tick invokes renderFrame() once and posts "draw"
//                             carrying the RGBA pixels, the grid dims they map,
//                             and frame_count (frames executed since the last
//                             parse). The page coalesces draws into its own rAF
//                             pump and pauses the loop on window blur/focus.

import {
  PageToWorkerMessage,
  WorkerToPageMessage,
  ParseResult,
  WebError,
  DEFAULT_GRID_WIDTH,
  STRIP_WIDTH,
} from "./workerTypes";

// The wasm package URL is provided by the main thread via an "init" message.
// This avoids dynamic-import resolution issues inside module workers where
// self.location.origin may not be reliable or import() may fail silently.
let wasmPkgUrl = "";

interface AnarchyModule {
  init(): Promise<unknown>;
  parse(code: string): void;
  // One execution pass over a width×height pixel grid; fills `image` with
  // RGBA bytes evaluated against the currently parsed program.
  execute(
    image: Uint8Array | Float32Array,
    width: number,
    height: number,
    time: number,
    random: number,
  ): void;
}

let anarchy: AnarchyModule | null = null;
let pendingCode: string | null = null;

async function start(url: string) {
  try {
    // Dynamic import required: wasm pkg URL is runtime-selected (served from /wasm/)
    // and cannot be statically imported because it depends on deployment topology.
    const mod = await import(/* @vite-ignore */ url);
    if (typeof mod.default === "function") {
      await mod.default();
    } else {
      await mod.init();
    }
    anarchy = mod as unknown as AnarchyModule;
    sendMessage({ type: "parsed", code: "" });
    // Auto-replay any program that arrived while we were loading.
    // Unconditional: running may already be true from a renderControl that
    // arrived during wasm load; gating on !running previously blocked replay
    // permanently, leaving the timer ticking against an unparsed program.
    if (pendingCode) {
      const code = pendingCode;
      pendingCode = null;
      stopLoop();
      const result = parse(code);
      if (result.parsed) {
        running = true;
        run();
      }
    }
  } catch (err) {
    sendMessage({
      type: "runtimeError",
      error: {
        location: "None",
        message: `wasm load failed: ${err instanceof Error ? err.message : String(err)}`,
        error_type: "Runtime",
      },
    });
  }
}

// Preview grid defaults to the W-column authoring space; H covers the full
// 1032-LED strip: H = ceil(STRIP_WIDTH / W). Patterns are authored in this
// x/y space and the composed program has ALREADY applied the mode transform,
// so executing here needs no second coordinate mapping.
const DEFAULT_HEIGHT = Math.ceil(STRIP_WIDTH / DEFAULT_GRID_WIDTH);

// Frame state: `frameCount` counts evaluated frames and drives animation time
// deterministically; `random` is re-seeded per parse for variety.
let random = Math.random();
let frameCount = 0;
let running = false;
let timer: ReturnType<typeof setInterval> | null = null;

// Base tick rate is always ~30 Hz; when user sets a lower preview FPS we
// duplicate each logical frame by skipping intermediate ticks. The dup factor
// is fractional (e.g. 25fps -> 1.2 ticks/frame) with an accumulator, so any
// fps in [1,30] renders at its true rate instead of snapping to 30/N.
const BASE_TICK_MS = 1000 / 30;

let ticksPerFrame = 1; // 30/fps, fractional allowed
let tickAccumulator = 0;

// Reused frame buffer (no per-frame allocation). Grows on demand; oversized
// grids keep their own capacity instead of reallocating every frame.
let imageBuffer = new Uint8Array(DEFAULT_GRID_WIDTH * DEFAULT_HEIGHT * 4);

function ensureBuffer(bytes: number): Uint8Array {
  if (bytes > imageBuffer.byteLength) {
    imageBuffer = new Uint8Array(bytes);
  }
  return imageBuffer.subarray(0, bytes);
}

// Execute ONE frame: evaluate the current program over a width×height grid.
// This is the renderFrame primitive of the protocol — the interval loop below
// invokes it, direct callers may invoke it too. Returns the independent RGBA
// copy plus the running frame counter, or null on runtime error.
function renderFrame(width: number, height: number): { pixels: Uint8Array; frameCount: number } | null {
  if (!anarchy) return null;
  const size = width * height * 4;
  const image = ensureBuffer(size);
  try {
    // Match CLI time semantics exactly: time = 1000 * frame / 27. Using the
    // evaluated-frame count (not wall-clock) keeps preview pacing identical to
    // the device regardless of timer jitter or tab throttling.
    anarchy.execute(image, width, height, frameCount * 1000 / 27, random);
  } catch (err) {
    if (err && typeof err === "object" && (err as WebError).error_type) {
      sendMessage({ type: "runtimeError", error: err as WebError });
    }
    return null;
  }
  // The Rust binding writes only r/g/b (bytes 0–2); alpha (byte 3) stays at
  // zero-initialization, making every pixel fully transparent → black canvas.
  // Force opaque before copying out.
  for (let i = 3; i < image.length; i += 4) image[i] = 255;
  frameCount += 1;
  return { pixels: image.slice(), frameCount };
}

// Current preview grid; retargetable when the grid-width control changes.
let gridWidth = DEFAULT_GRID_WIDTH;
let gridHeight = DEFAULT_HEIGHT;


// How many frames have been executed since the last successful parse.
export function getFrameCount(): number {
  return frameCount;
}

function run() {
  if (timer !== null) return;
  timer = setInterval(() => {
    if (!running || !anarchy) return;
    tickAccumulator++;
    // Only evaluate once accumulated ticks reach one full frame interval.
    // Fractional ticksPerFrame handled by carrying the remainder forward.
    if (tickAccumulator < ticksPerFrame) return;
    tickAccumulator -= ticksPerFrame;
    const result = renderFrame(gridWidth, gridHeight);
    if (!result) return;
    sendMessage({
      type: "draw",
      data: result.pixels.buffer as ArrayBuffer,
      width: gridWidth,
      height: gridHeight,
      frame_count: result.frameCount,
    });
  }, BASE_TICK_MS);
}

function stopLoop() {
  if (timer !== null) {
    clearInterval(timer);
    timer = null;
  }
  running = false;
}

function parse(code: string): ParseResult {
  if (!anarchy) return { parseError: null, parsed: false };
  random = Math.random();
  frameCount = 0;
  tickAccumulator = 0;
  try {
    anarchy.parse(code);
  } catch (err) {
    const error = err && typeof err === "object" ? (err as WebError) : null;
    if (error?.error_type) {
      sendMessage({ type: "parseError", error });
      return { parseError: error, parsed: false };
    }
    sendMessage({ type: "parseError", error: null });
    return { parseError: null, parsed: false };
  }
  sendMessage({ type: "parseError", error: null });
  sendMessage({ type: "parsed", code });
  return { parseError: null, parsed: true };
}

function sendMessage(data: WorkerToPageMessage) {
  self.postMessage(data);
}

self.addEventListener("message", (event: MessageEvent<PageToWorkerMessage>) => {
  const data = event.data;
  switch (data.type) {
    case "init": {
      wasmPkgUrl = data.wasmUrl;
      start(wasmPkgUrl);
      break;
    }
    case "parse": {
      if (!anarchy) {
        // Wasm still loading; retain code for replay after init completes.
        pendingCode = data.code;
        break;
      }
      const result = parse(data.code);
      if (result.parsed && !running) {
        running = true;
        run();
      }
      break;
    }
    case "renderControl": {
      if (data.running) {
        if (!running) {
          running = true;
          run();
        }
      } else {
        stopLoop();
      }
      break;
    }
    case "setFps": {
      const fps = Math.max(1, Math.min(60, data.fps));
      ticksPerFrame = Math.max(0.5, 30 / fps);
      tickAccumulator = 0;
      break;
    }
  }
});