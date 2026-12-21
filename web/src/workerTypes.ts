// Worker message protocol, mirroring anarchy_web/www/workerTypes.ts minus the
// idb-keyval persistence (the server DB owns preset storage now).

export type PageToWorkerMessage =
  | {
      type: "parse";
      code: string;
    }
  // Start/stop the frame loop. The page also sends this on window blur/focus
  // so a backgrounded tab never burns CPU rendering frames nobody sees
  // (same behavior as the reference App.tsx).
  | {
      type: "renderControl";
      running: boolean;
    };

// Outcome of a wasm parse(): error set on parser failure, null on success.
export type ParseResult = {
  parseError: WebError | null;
  parsed: boolean;
};

// Result of one render pass over the W×H authoring grid: three r,g,b values
// per cell, row-major (cell i → canvas x = i % W, y = floor(i / W)) — the
// coordinate mapping the Go composer's ROW/COL prologue establishes.
export type RenderResult = {
  pixels: Float32Array;
};

export type WebError = {
  location:
    | { Span: [[number, number], [number, number]] }
    | { Pos: [number, number] }
    | "None";
  message: string;
  error_type: "Runtime" | "Parser";
};

export type WorkerToPageMessage =
  // One executed frame: RGBA bytes laid out row-major for a width×height grid,
  // ready for ImageData. Transferred by value so pages can keep their own copy.
  | {
      type: "draw";
      data: ArrayBuffer;
    }
  | {
      type: "parsed";
      code: string;
    }
  | {
      type: "parseError";
      error: WebError | null;
    }
  | {
      type: "runtimeError";
      error: WebError | null;
    };

// The real device strip is 1032 LEDs in ONE line (PLAN §4.4). Preview renders
// a W×H authoring grid: flat index x maps to (x % W, x / W), so a preview
// frame is exactly what the device sees for any loop mode, since the composed
// program has already applied the mode transform before executing.
export const STRIP_WIDTH = 1032;
export const DEFAULT_GRID_WIDTH = 56;
export const DEFAULT_SPEED = 8;