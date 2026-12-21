// Preview render worker: owns the wasm instance and the execute loop.
// Protocol mirrors anarchy_web/www/worker.ts; the wasm pkg is loaded from
// /wasm/ (copied in at container build time, per PLAN §6.1). Without a pkg
// present the worker stays idle — the editor keeps working, preview simply
// shows nothing until the real module lands.
import { PageToWorkerMessage, WorkerToPageMessage, WebError, WIDTH, HEIGHT } from "./workerTypes";

const WASM_PKG_URL = "/wasm/anarchy_web.js";

interface AnarchyModule {
  init(): Promise<unknown>;
  parse(code: string): void;
  execute(
    buffer: Uint8Array | Float32Array,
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

const imageBuffer = new Uint8Array(WIDTH * HEIGHT * 4);

let runInterval: ReturnType<typeof setInterval> | null = null;
let time = Date.now();
let random = Math.random();

function run() {
  runInterval = setInterval(() => {
    if (!anarchy) return;
    try {
      anarchy.execute(imageBuffer, WIDTH, HEIGHT, Date.now() - time, random);
    } catch (err) {
      if (err && typeof err === "object" && (err as WebError).error_type) {
        sendMessage({ type: "runtimeError", error: err as WebError });
      }
      return;
    }
    sendMessage({
      type: "draw",
      data: imageBuffer.slice().buffer,
    });
  });
}

function parse(code: string) {
  if (!anarchy) return;
  time = Date.now();
  random = Math.random();
  sendMessage({ type: "runtimeError", error: null });
  try {
    anarchy.parse(code);
  } catch (err) {
    if (err && typeof err === "object" && (err as WebError).error_type) {
      sendMessage({ type: "parseError", error: err as WebError });
    }
    return;
  }
  sendMessage({ type: "parseError", error: null });
  sendMessage({ type: "parsed", code });
  if (!runInterval) run();
}

function sendMessage(data: WorkerToPageMessage) {
  self.postMessage(data);
}

self.addEventListener("message", (event: MessageEvent<PageToWorkerMessage>) => {
  const data = event.data;
  if (data.type === "parse") {
    parse(data.code);
  } else if (data.type === "renderControl") {
    if (data.running) {
      if (!runInterval) run();
    } else {
      if (runInterval) {
        clearInterval(runInterval);
        runInterval = null;
      }
    }
  }
});

start();