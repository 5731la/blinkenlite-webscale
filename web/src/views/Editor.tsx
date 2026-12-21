// Editor view: Monaco split-pane with live WASM preview and loop-mode controls.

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
import { composeProgram, LoopMode, isValidMode } from "../compose";
import { altchaFetch, initAltcha } from "../altcha";

const DEFAULT_CODE = `// rainbow cycle
r = sin(x * 0.05 + time) * 127 + 128;
g = sin(x * 0.05 + time + 2.094) * 127 + 128;
b = sin(x * 0.05 + time + 4.188) * 127 + 128;
`;

const MODE_OPTIONS: { value: LoopMode; label: string }[] = [
  { value: "repeat", label: "Repeat" },
  { value: "scroll_left", label: "Scroll ←" },
  { value: "scroll_right", label: "Scroll →" },
  { value: "shimmy", label: "Shimmy" },
];

export function Editor({ slug, initialCode }: { slug: string | null; initialCode: string | null }) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const canvasContextRef = useRef<CanvasRenderingContext2D | null>(null);
  const [code, setCode] = useState(initialCode ?? DEFAULT_CODE);
  const [presetName, setPresetName] = useState<string | null>(null);
  const [runtimeError, setRuntimeError] = useState<WebError | null>(null);
  const [parseError, setParseError] = useState<WebError | null>(null);
  const [fps] = useState(0);

  // Loop-mode controls (persisted per-slug in localStorage)
  const storageKey = slug ? `webscale:mode:${slug}` : "webscale:mode:_default";
  const [mode, setMode] = useState<LoopMode>(() => {
    const saved = localStorage.getItem(storageKey);
    return saved && isValidMode(saved) ? (saved as LoopMode) : "repeat";
  });
  const [speed, setSpeed] = useState<number>(() => {
    const saved = localStorage.getItem(storageKey + ":speed");
    const n = Number(saved);
    return !isNaN(n) && n > 0 && n <= 100 ? n : 8;
  });
  const [gridWidth, setGridWidth] = useState<number>(() => {
    const saved = localStorage.getItem(storageKey + ":gw");
    const n = Number(saved);
    return !isNaN(n) && n >= 1 && n <= 1024 ? n : 56;
  });

  // Initialize altcha on mount (no-op when disabled server-side).
  useEffect(() => { initAltcha(); }, []);
  // Persist mode choices
  useEffect(() => {
    localStorage.setItem(storageKey, mode);
  }, [mode, storageKey]);
  useEffect(() => {
    localStorage.setItem(storageKey + ":speed", String(speed));
  }, [speed, storageKey]);
  useEffect(() => {
    localStorage.setItem(storageKey + ":gw", String(gridWidth));
  }, [gridWidth, storageKey]);

  // Load preset by slug when routed from the gallery.
  useEffect(() => {
    if (!slug) return;
    let cancelled = false;
    getPreset(slug)
      .then((preset: Preset) => {
        if (cancelled) return;
        setPresetName(preset.name);
        setCode(preset.code);
        // Load persisted mode/grid for this preset
        const pk = `webscale:mode:${slug}`;
        const sm = localStorage.getItem(pk);
        if (sm && isValidMode(sm)) setMode(sm as LoopMode);
        const sg = localStorage.getItem(pk + ":gw");
        if (sg) {
          const n = Number(sg);
          if (!isNaN(n) && n >= 1 && n <= 1024) setGridWidth(n);
        }
      })
      .catch((err: unknown) => {
        console.warn(`preset "${slug}" unavailable:`, err);
      });
    return () => {
      cancelled = true;
    };
  }, [slug]);

  // Canvas context init.
  useEffect(() => {
    if (canvasRef.current) {
      canvasContextRef.current = canvasRef.current.getContext("2d");
    }
  }, [canvasRef.current]);

  // Pause rendering when tab is backgrounded.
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

  // Worker message pump with rAF coalescing.
  useEffect(() => {
    let rafId: number | null = null;
    let pendingFrame: ArrayBuffer | null = null;

    const flush = () => {
      if (pendingFrame && canvasContextRef.current) {
        const imgData = new ImageData(new Uint8ClampedArray(pendingFrame), WIDTH, HEIGHT);
        canvasContextRef.current.putImageData(imgData, 0, 0);
      }
      pendingFrame = null;
      rafId = null;
    };

    const onMessage = (event: MessageEvent<WorkerToPageMessage>) => {
      const msg = event.data;
      switch (msg.type) {
        case "draw":
          pendingFrame = msg.data;
          if (rafId === null) rafId = requestAnimationFrame(flush);
          break;
        case "parseError":
          setParseError(msg.error);
          setRuntimeError(null);
          break;
        case "runtimeError":
          setRuntimeError(msg.error);
          break;
        case "parsed":
          setParseError(null);
          setRuntimeError(null);
          break;
      }
    };

    worker.addEventListener("message", onMessage);
    return () => {
      worker.removeEventListener("message", onMessage);
      if (rafId !== null) cancelAnimationFrame(rafId);
    };
  }, []);

  // Composed code sent to worker AND backend: mirrors Go composer exactly.
  const composedCode = useCallback(
    () => composeProgram(code, { mode, gridWidth, speed }),
    [code, mode, gridWidth, speed],
  );

  // Initial parse kicks off preview.
  useEffect(() => {
    sendMessage({ type: "parse", code: composedCode() });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Re-parse when user clicks Run or changes mode/speed/grid.
  const reparse = useCallback(() => {
    sendMessage({ type: "parse", code: composedCode() });
  }, [composedCode]);

  const onRun = useCallback(() => {
    reparse();
  }, [reparse]);

  // Auto-reparse on control change (debounced via effect dependency)
  useEffect(() => {
    reparse();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, speed, gridWidth]);

  // Send to device handler
  const [sendStatus, setSendStatus] = useState<string>("");
  const onSend = useCallback(async () => {
    setSendStatus("sending…");
    try {
      const resp = await altchaFetch("/api/send", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          code: code,
          mode: mode,
          grid_width: gridWidth,
          speed: speed,
        }),
      });
      if (!resp.ok) {
        const err = await resp.json().catch(() => ({ error: { message: resp.statusText } }));
        setSendStatus(`error: ${err?.error?.message ?? resp.status}`);
        return;
      }
      const data = await resp.json();
      setSendStatus(`sent ✓ (${data.id.slice(0, 8)}…)`);
      setTimeout(() => setSendStatus(""), 4000);
    } catch (e: unknown) {
      setSendStatus(`failed: ${e instanceof Error ? e.message : String(e)}`);
    }
  }, [code, mode, gridWidth, speed]);

  const errorMessage = parseError?.message ?? runtimeError?.message ?? null;

  return (
    <div className="app">
      <div className="toolbar">
        <button onClick={() => navigate("/")}>← Gallery</button>
        <button onClick={onRun}>Run</button>
        <button onClick={onSend} disabled={!!sendStatus}>
          Send to Device
        </button>
        {presetName && <span className="status-pill">{presetName}</span>}
        <span className="status-pill">{fps > 0 ? `${fps.toFixed(0)} fps` : ""}</span>
        {sendStatus && <span className="status-pill">{sendStatus}</span>}
        <span className="spacer" />

        {/* Loop-mode selector */}
        <label className="control-label">
          Mode
          <select value={mode} onChange={(e) => setMode(e.target.value as LoopMode)}>
            {MODE_OPTIONS.map((o) => (
              <option key={o.value} value={o.value}>
                {o.label}
              </option>
            ))}
          </select>
        </label>

        {/* Speed slider */}
        <label className="control-label">
          Speed
          <input
            type="range"
            min={1}
            max={50}
            step={1}
            value={speed}
            onChange={(e) => setSpeed(Number(e.target.value))}
            style={{ width: 80 }}
          />
          <span className="control-value">{speed}</span>
        </label>

        {/* Grid width input */}
        <label className="control-label">
          Grid W
          <input
            type="number"
            min={1}
            max={1024}
            value={gridWidth}
            onChange={(e) => {
              const n = Number(e.target.value);
              if (!isNaN(n) && n >= 1 && n <= 1024) setGridWidth(n);
            }}
            style={{ width: 60 }}
          />
        </label>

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
          <canvas ref={canvasRef} className="previewCanvas" width={WIDTH} height={HEIGHT} />
          <div className="previewNote">
            Preview renders x/y space; real strip is 1032 px in a line. Mode: {mode} · W={gridWidth} · speed={speed}
          </div>
        </div>
      </div>
    </div>
  );
}

function sendMessage(message: PageToWorkerMessage) {
  worker.postMessage(message);
}