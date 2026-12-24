// Worker message protocol, mirroring anarchy_web/www/workerTypes.ts minus the
// idb-keyval persistence (the server DB owns preset storage now).

export type PageToWorkerMessage =
  | {
      type: "init";
      wasmUrl: string;
    }
  | {
      type: "parse";
      code: string;
    }
  | {
      type: "renderControl";
      running: boolean;
      frame_count?: number;
    };

// Outcome of a wasm parse(): error set on parser failure, null on success;
// parsed=true once the program is ready to execute. Returned by the worker's
// parse() entry point for direct callers/tests.
export type ParseResult = {
  parseError: WebError | null;
  parsed: boolean;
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
  // ready for ImageData, plus the frame counter so the page can discard stale
  // frames after a re-parse. Transferred by value.
  | {
      type: "draw";
      data: ArrayBuffer;
      width: number;
      height: number;
      frame_count: number;
    }
  | {
      type: "parsed";
      code: string;
    }
  | {
      type: "parseError";
      // Wasm can throw non-structured values (plain Errors, strings, etc.).
      // The UI must handle all shapes without crashing.
      error: WebError | Error | string | null;
    }
  | {
      type: "runtimeError";
      error: WebError | Error | string | null;
    };

// The real device strip is 1032 LEDs in ONE line (PLAN §4.4). Preview renders
// a W×H authoring grid: flat index x maps to (x % W, x / W), so a preview
// frame is exactly what the device sees for any loop mode, since the composed
// program has already applied the mode transform before executing.
export const STRIP_WIDTH = 1032;
export const DEFAULT_GRID_WIDTH = 56;
export const DEFAULT_SPEED = 8;