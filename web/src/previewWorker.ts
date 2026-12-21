// Preview render worker: owns the wasm instance and the frame loop.
// Protocol mirrors anarchy_web/www/worker.ts; the wasm pkg is loaded from
// /wasm/ (copied in at container build time, per PLAN §6.1). Without a pkg
// present the worker stays idle — the editor keeps working, preview simply
// shows nothing until the real module lands.
//
// Contract with the page:
//   parse(code)               → "parsed" {code} + null "parseError", or a
//                               "parseError" message on failure. The returned
//                               ParseResult carries the same outcome for the
//                               caller inside the worker.
//   renderControl{running}    → start/stop the frame loop. While running, each
//                               tick executes ONE frame via renderFrame() and
//                               posts "draw" with the RGBA pixels. frameCount
//                               counts executed frames since the last parse so
//                               consumers can tell freshness apart.

import {
  PageToWorkerMessage,
  WorkerToPageMessage,
  ParseResult,
  WebError,
  DEFAULT_GRID_WIDTH,
  STRIP_WIDTH,
} from "./workerTypes";

const WASM_PKG_URL = "/wasm/anarchy_web.js";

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

async function start() {
  try {
    const mod = await import(/* @vite-ignore */ WASM_PKG_URL);
    anarchy = mod as unknown as AnarchyModule;
    await anarchy.init();
  } catch {
    // No wasm package available (dev without wasm-pack build yet). The UI
    // still works for editing; preview just won't render.
    return;
  }
  // Notify the page that a fresh program should be loaded (worker cannot
  // hold the authoritative code; App re-sends it via "parse").
  sendMessage({ type: "parsed", code: "" });
}

// Preview grid dimensions. Patterns are authored in W-column 2D space and the
// composed program (see compose.go / compose.ts) has ALREADY applied the mode
// transform when this worker sees the code, so executing over the plain W×H
// grid reproduces device output for every mode — no second transform here.
// H covers the full 1032-LED strip: H = ceil(STRIP_WIDTH / W).
const DEFAULT_HEIGHT = Math.ceil(STRIP_WIDTH / DEFAULT_GRID_WIDTH);

// Frame state: `timeBase` anchors elapsed-time computation (matches reference
// worker.ts: Date.now() - time), `frameCount` counts executed frames since
// the last parse.
let timeBase = Date.now();
let random = Math.random();
let frameCount = 0;
let running = false;
let timer: ReturnType<typeof setInterval> | null = null;

// Frame period ~33 ms (~30 fps), matching the reference app's interval-driven
// loop. The page-side rAF coalescing drops surplus frames anyway.
const FRAME_INTERVAL_MS = 1000 / 30;

// Reused frame buffer (no per-frame allocation). Sized once for the default
// grid; oversized inputs clamp rather than reallocating mid-flight.
const imageBuffer = new Uint8Array(DEFAULT_GRID_WIDTH * DEFAULT_HEIGHT * 4);

// Execute ONE frame: run the program over the grid and post the RGBA pixels.
// This is the worker-side "renderFrame": the page decides WHEN it fires via
// renderControl and coalesces draws into its own requestAnimationFrame pump.
function renderFrame(width: number, height: number) {
  if (!anarchy) return;
  const size = width * height * 4;
  const image = size <= imageBuffer.byteLength ? imageBuffer.subarray(0, size) : new Uint8Array(size);
  try {
    anarchy.execute(image, width, height, Date.now() - timeBase, random);
  } catch (err) {
    if (err && typeof err === "object" && (err as WebError).error_type) {
      sendMessage({ type: "runtimeError", error: err as WebError });
    }
    return;
  }
  frameCount += 1;
  sendMessage({
    type: "draw",
    data: image.slice().buffer,
  });
}

// How many frames the current parse produced. Reset on every successful parse;
// exposed through the draw protocol implicitly (monotonic while running).
export function getFrameCount(): number {
  return frameCount;
}

function run(width: number, height: number) {
  if (timer !== null) return;
  timer = setInterval(() => {
    if (!running || !anarchy) return;
    renderFrame(width, height);
  }, FRAME_INTERVAL_MS);
}

function stopLoop() {
  if (timer !== null) {
    clearInterval(timer);
    timer = null;
  }
  running = false;
}

// Current preview grid; retargetable so mode/grid-width changes resize the
// canvas without tearing down the module.
let gridWidth = DEFAULT_GRID_WIDTH;
let gridHeight = DEFAULT_HEIGHT;

function setGridSize(w: number, h: number) {
  if (w <= 0 || h <= 0 || (w === gridWidth && h === gridHeight)) return;
  gridWidth = w;
  gridHeight = h;
}

function parse(code: string): ParseResult {
  if (!anarchy) return { parseError: null, parsed: false };
  timeBase = Date.now();
  random = Math.random();
  frameCount = 0;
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
    case "parse": {
      const result = parse(data.code);
      // Auto-start the loop after a successful parse (reference worker.ts
      // kicks run() in start()).
      if (result.parsed && anarchy && !running) {
        running = true;
        run(gridWidth, gridHeight);
      }
      break;
    }
    case "renderControl": {
      if (data.running) {
        if (!running) {
          running = true;
          run(gridWidth, gridHeight);
        }
      } else {
        stopLoop();
      }
      break;
    }
  }
});

start();