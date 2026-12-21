// Editor view: Monaco split-pane with a placeholder preview canvas.
// Live wasm rendering arrives in a later step; this is the structure and
// wiring it will slot into (worker message pump + canvas already here).

import { useCallback, useEffect, useRef, useState } from "react";
import { MonacoEditor } from "../components/MonacoEditor";
import { getPreset, Preset } from "../api";
import { navigate } from "../router";
import {
  PageToWorkerMessage,
  WorkerToPageMessage,
  WebError,
  WIDTH,
  HEIGHT,
} from "../workerTypes";
import { worker } from "../workerRef";

const DEFAULT_CODE = `// rainbow cycle
r = sin(x * 0.05 + time) * 127 + 128;
g = sin(x * 0.05 + time + 2.094) * 127 + 128;
b = sin(x * 0.05 + time + 4.188) * 127 + 128;
`;

export function Editor({ slug, initialCode }: { slug: string | null; initialCode: string | null }) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const canvasContextRef = useRef<CanvasRenderingContext2D | null>(null);
  const [code, setCode] = useState(initialCode ?? DEFAULT_CODE);
  const [presetName, setPresetName] = useState<string | null>(null);
  const [runtimeError, setRuntimeError] = useState<WebError | null>(null);
  const [parseError, setParseError] = useState<WebError | null>(null);
  const [fps, setFps] = useState(0);

  // Load preset by slug when routed from the gallery (best-effort: missing
  // backend or unknown slug keeps the current code).
  useEffect(() => {
    if (!slug) return;
    let cancelled = false;
    getPreset(slug)
      .then((preset: Preset) => {
        if (cancelled) return;
        setPresetName(preset.name);
        setCode(preset.code);
      })
      .catch((err: unknown) => {
        console.warn(`preset "${slug}" unavailable:`, err);
      });
    return () => {
      cancelled = true;
    };
  }, [slug]);

  // Canvas context init (mirrors reference App.tsx effect).
  useEffect(() => {
    if (canvasRef.current) {
      canvasContextRef.current = canvasRef.current.getContext("2d");
    }
  }, [canvasRef.current]);

  // Pause rendering when the tab is backgrounded.
  useEffect(() => {
    const onBlur = () => sendMessage({ type: "renderControl", running: false });
    const onFocus = () => sendMessage({ type: "renderControl", running: true });
    window.addEventListener("blur", onBlur);
    window.addEventListener("focus", onFocus);
    return () => {
      window.removeEventListener("blur", onBlur);
      window.removeEventListener("focus", onFocus);
    };
  }, []);

  // Worker message pump with frame coalescing via requestAnimationFrame,
  // matching the reference implementation's scheduling strategy.
  useEffect(() => {
    let lastRender: ArrayBuffer | null = null;
    const spf = new Array<number>(16).fill(0);
    let spfIdx = 0;
    let lastDraw = performance.now();
    const buffer = new Uint8ClampedArray(WIDTH * HEIGHT * 4);

    const cb = (event: MessageEvent<WorkerToPageMessage>) => {
      const data = event.data;
      if (data.type === "draw") {
        const shouldSchedule = lastRender === null;
        lastRender = data.data;
        if (shouldSchedule) {
          requestAnimationFrame(() => {
            if (lastRender === null || !canvasContextRef.current) {
              return;
            }
            buffer.set(new Uint8ClampedArray(lastRender));
            canvasContextRef.current.putImageData(
              new ImageData(buffer, WIDTH, HEIGHT),
              0,
              0,
            );
            spf[spfIdx] = performance.now() - lastDraw;
            lastDraw = performance.now();
            spfIdx = (spfIdx + 1) % spf.length;
            if (spfIdx === 0) {
              setFps(spf.length / (spf.reduce((a, b) => a + b, 0) / 1000));
            }
            lastRender = null;
          });
        }
      } else if (data.type === "runtimeError") {
        setRuntimeError((prev) => prev ?? data.error);
      } else if (data.type === "parseError") {
        setParseError(data.error);
      }
    };
    worker.addEventListener("message", cb);
    return () => worker.removeEventListener("message", cb);
  }, []);

  // Initial parse kicks off the preview loop (no-op until the wasm pkg loads).
  useEffect(() => {
    sendMessage({ type: "parse", code });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const onRun = useCallback(() => {
    sendMessage({ type: "parse", code });
  }, [code]);

  const errorMessage = parseError?.message ?? runtimeError?.message ?? null;

  return (
    <div className="app">
      <div className="toolbar">
        <button onClick={() => navigate("/")}>← Gallery</button>
        <button onClick={onRun}>Run</button>
        {presetName && <span className="status-pill">{presetName}</span>}
        <span className="status-pill">{fps > 0 ? `${fps.toFixed(0)} fps` : ""}</span>
        <span className="spacer" />
        <span className="status-pill">
          preview {WIDTH}×{HEIGHT}
        </span>
      </div>
      {errorMessage && <div className="errorBanner">{errorMessage}</div>}
      <div className="editorBlock">
        <div className="editorPane">
          <MonacoEditor value={code} onChange={setCode} />
        </div>
        <div className="previewPane">
          <canvas
            ref={canvasRef}
            className="previewCanvas"
            width={WIDTH}
            height={HEIGHT}
          />
          <div className="previewNote">
            Preview renders x/y space; the real strip is 1032 px in a line.
          </div>
        </div>
      </div>
    </div>
  );
}

function sendMessage(message: PageToWorkerMessage) {
  worker.postMessage(message);
}