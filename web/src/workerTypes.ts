// Worker message protocol, mirroring anarchy_web/www/workerTypes.ts minus the
// idb-keyval persistence (the server DB owns preset storage now).

export type PageToWorkerMessage =
  | {
      type: "parse";
      code: string;
    }
  | {
      type: "renderControl";
      running: boolean;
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
  | {
      type: "draw";
      data: ArrayBuffer;
    }
  | {
      type: "parseError";
      error: WebError | null;
    }
  | {
      type: "runtimeError";
      error: WebError | null;
    }
  | { type: "parsed"; code: string };

export const WIDTH = 100;
export const HEIGHT = 100;