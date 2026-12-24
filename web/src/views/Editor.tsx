// Editor view: Monaco split-pane with live WASM preview and loop-mode controls.

import * as monaco from "monaco-editor";
import { useCallback, useEffect, useRef, useState } from "react";
import { MonacoEditor } from "../components/MonacoEditor";
import { getPreset, Preset } from "../api";
import { navigate } from "../router";
import { PageToWorkerMessage, WorkerToPageMessage, WebError } from "../workerTypes";
import { worker } from "../workerRef";
import { composeProgram, LoopMode, isValidMode } from "../compose";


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

// Canvas layout choice (PLAN §4.4 / §5.1):
// The real device strip is 1032 LEDs in ONE line, but patterns are authored
// in a W-column 2D space and the composed program has ALREADY applied the
// selected mode's transform (internal/sender/compose.go — mirrored by
// compose.ts). So executing the composed program over a plain W×H grid IS the
// device output: cell i of the frame maps to canvas pixel (i % W, i / W),
// row-major — exactly what the Go composer's ROW/COL prologue establishes.
// We render that authoring-grid view rather than re-laying out the 1032-cell
// line here: for every mode the two differ only by a static reshaping of the
// same buffer, and the x/y-space view is what the docs say users should see
// while editing ("preview shows x/y space; real strip is 1032 px in a line").
// An alternate line view could reuse this ImageData without re-execution.

/**
 * Strips the ComposeProgram prologue from composed output, returning just the
 * user pattern body. Matches the exact format emitted by internal/sender/compose.go:
 *   // Composed by blinkenlite-webscale
 *   // mode: ... | width: ... | speed: ...
 *   ROW  = ...;
 *   COL  = ...;
 *   TIME = ...;
 *   OFF  = ...;
 *   SHIM_RAW = ...;
 *   SHIM = ...;
 *   x = ...;
 *   y = ...;
 * <user pattern body>
 */
function stripComposePrologue(composed: string): string {
  const lines = composed.split("\n");
  let idx = 0;
  // Skip only compose-prologue comments (the generator's header), not arbitrary user comments
  while (idx < lines.length && /^\/\/\s*(Composed by|mode:)/.test(lines[idx].trim())) idx++;
  // Hoisted function definitions come BEFORE the prologue; skip them too so we
  // return just the user pattern body without double-composing on resubmit.
  while (idx < lines.length) {
    const trimmed = lines[idx].trim();
    if (trimmed.startsWith("function ")) {
      // Multi-line function def: consume until brace-balanced or next non-func line
      idx++;
      while (idx < lines.length && !lines[idx].includes("}")) idx++;
      if (idx < lines.length) idx++; // skip closing }
      continue;
    }
    break;
  }
  // Skip known transform assignments (each ends with ;)
  const transformPrefixes = ["ROW", "COL", "TIME", "OFF", "SHIM_RAW", "SHIM", "x =", "y ="];
  while (idx < lines.length) {
    const trimmed = lines[idx].trim();
    if (transformPrefixes.some(p => trimmed.startsWith(p))) {
      idx++;
    } else {
      break;
    }
  }
  return lines.slice(idx).join("\n");
}

export function Editor({ slug, initialCode }: { slug: string | null; initialCode: string | null }) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const canvasContextRef = useRef<CanvasRenderingContext2D | null>(null);
  // Monaco handle + decoration collection for error-range squiggles.
  const editorRef = useRef<monaco.editor.IStandaloneCodeEditor | null>(null);
  const decorationsRef = useRef<monaco.editor.IEditorDecorationsCollection | null>(null);
  const [code, setCode] = useState(initialCode ?? DEFAULT_CODE);
  const [presetName, setPresetName] = useState<string | null>(null);
  const [runtimeError, setRuntimeError] = useState<WebError | null>(null);
  const [parseError, setParseError] = useState<WebError | null>(null);
  const [fps, setFps] = useState(0); // measured fps display only (updated by worker draw pump)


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

  // Preview grid: W columns (user-settable), H rows covering the full strip.
  // Mirrors Go composer semantics: ROW = floor(x/W), so H = ceil(STRIP/W).
  const gridHeight = Math.ceil(1032 / gridWidth);


  // Tell worker where to find wasm so it can initialize for preview rendering.
  useEffect(() => {
    worker.postMessage({ type: "init", wasmUrl: `${window.location.origin}/wasm/anarchy_web.js` });
  }, []);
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

  // Load preset by slug when routed from the gallery. Stop any active send
  // from a previous preset before switching (device plays one stream at a time).
  useEffect(() => {
    if (!slug) return;
    // Stop any device send started from a previous preset before switching
    // (device plays one stream at a time). Guarded so merely opening the
    // editor without a slug doesn't kill unrelated sends.
    let cancelled = false;
    fetch("/api/sends", { method: "GET" })
      .then((r) => r.json())
      .then((sends: Array<{ id: string }>) => {
        if (cancelled || !Array.isArray(sends) || sends.length === 0) return;
        Promise.all(sends.map((s) => fetch(`/api/sends/${s.id}`, { method: "DELETE" })));
      })
      .catch(() => {}); // best-effort; server auto-stops on new send anyway
    return () => { cancelled = true; };
  }, [slug]);

  // Load preset by slug when routed from the gallery.
  useEffect(() => {
    if (!slug) return;
    let cancelled = false;
    getPreset(slug)
      .then((preset: Preset) => {
        if (cancelled) return;
        setPresetName(preset.name);
        // Set raw code immediately; the reactive compose-preview effect below
        // will re-compose with current mode/gridWidth/speed once they're loaded
        // from localStorage. This avoids hardcoding default params that may not match user settings.
        setCode(preset.code);
        setComposeTrigger(t => t + 1);
        // Load persisted mode/grid for this preset
        const pk = `webscale:mode:${slug}`;
        const sm = localStorage.getItem(pk);
        if (sm && isValidMode(sm)) setMode(sm as LoopMode);
        const sg = localStorage.getItem(pk + ":gw");
        if (sg) {
          const n = Number(sg);
          if (!isNaN(n) && n >= 1 && n <= 1024) setGridWidth(n);
        }
        const sp = localStorage.getItem(pk + ":speed");
        if (sp) {
          const f = Number(sp);
          if (!isNaN(f) && f > 0 && f <= 30) setSpeed(f);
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

  // Pause rendering when tab is backgrounded (reference App.tsx behavior).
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

  // Fetch composed output and use it as the primary editable code in Monaco.
  // When mode/speed/gridWidth changes, re-compose from current code (stripping
  // any existing prologue first) so users see exactly what device receives while
  // retaining full control over parameters. On send, strip prologue back to raw
  // and let server re-compose with selected settings.
  const [composeTrigger, setComposeTrigger] = useState(0);
  useEffect(() => {
    if (!code) return;
    let cancelled = false;
    const rawCode = stripComposePrologue(code);
    fetch("/api/compose-preview", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code: rawCode, mode, grid_width: gridWidth, speed }),
    })
      .then(r => r.ok ? r.json() : null)
      .then(d => {
        if (!cancelled && d?.composed_code) {
          setCode(d.composed_code);
          setComposeSettled(c => c + 1);
        }
      })
      .catch(() => { /* keep current code on failure */ });
    return () => { cancelled = true; };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [composeTrigger, mode, gridWidth, speed]);




  // Worker message pump with rAF coalescing (mirrors reference App.tsx: at
  // most one pending draw frame is queued; surplus frames overwrite it until
  // the next animation frame flushes the newest one to the canvas). Frames
  // older than the last drawn frame_count are dropped, so a re-parse can never
  // paint a stale frame over the new program's first draws.
  useEffect(() => {
    let rafId: number | null = null;
    let pendingFrame: { data: ArrayBuffer; width: number; height: number; frame_count: number } | null = null;
    let lastDrawnCount = -1;
    let lastFrameTime = performance.now();

    // Tile count: how many copies of the base W×H grid to stack vertically.
    // Shows users how their pattern repeats across multiple sections of the
    // 1032-LED strip without changing the wasm execution or device output.
    const TILE_ROWS = 4;

    const flush = () => {
      rafId = null;
      const msg = pendingFrame;
      pendingFrame = null;
      if (!msg || !canvasContextRef.current) return;
      if (msg.frame_count <= lastDrawnCount) return;
      lastDrawnCount = msg.frame_count;
      const now = performance.now();
      const dt = now - lastFrameTime;
      lastFrameTime = now;
      if (dt > 0) setFps(f => f * 0.9 + (1000 / dt) * 0.1);
      const ctx = canvasContextRef.current;
      const imgData = new ImageData(new Uint8ClampedArray(msg.data), msg.width, msg.height);
      for (let t = 0; t < TILE_ROWS; t++) {
        ctx.putImageData(imgData, 0, t * msg.height);
      }
    };

    const onMessage = (event: MessageEvent<WorkerToPageMessage>) => {
      const msg = event.data;
      switch (msg.type) {
        case "draw":
          pendingFrame = {
            data: msg.data,
            width: msg.width,
            height: msg.height,
            frame_count: msg.frame_count,
          };
          if (rafId === null) rafId = requestAnimationFrame(flush);
          break;
        case "parseError": {
          // Only store structured WebErrors for Monaco decoration; log others.
          const err = msg.error;
          if (err && typeof err === "object" && "location" in err) {
            setParseError(err as WebError);
          } else if (err) {
            console.error("[Editor] non-structured parse error:", err);
          }
          setRuntimeError(null);
          break;
        }
        case "runtimeError": {
          const err = msg.error;
          if (err && typeof err === "object" && "location" in err) {
            setRuntimeError(err as WebError);
          } else if (err) {
            console.error("[Editor] non-structured runtime error:", err);
          }
          // Non-fatal: keep the last good frame on the canvas, but stop the
          // loop so a crashing program doesn't spin forever. Run re-parses.
          sendMessage({ type: "renderControl", running: false });
          break;
        }
        case "parsed":
          setParseError(null);
          setRuntimeError(null);
          lastDrawnCount = -1;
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
  // The prologue applies the selected mode transform (OFF/SHIM/X' expressions)
  // before the pattern body runs, so the wasm preview needs NO second transform
  // — it renders the composed program over the W×H grid and matches the device.
  const composedCode = useCallback(
    () => composeProgram(code, { mode, gridWidth, speed }),
    [code, mode, gridWidth, speed],
  );

  // Explicit render trigger: re-parse whenever a preset finishes loading OR
  // the user toggles mode/speed/grid. Without this, preset auto-render relied
  // incidentally on localStorage restore changing one of those three values —
  // reopening a preset whose saved settings already matched left the canvas
  // showing the previous program. Navigation races are covered by the per-slug
  // cancellation in the preset-load effect above: a stale response can never
  // bump the settled counter or trigger a parse for the wrong slug.
  const [composeSettled, setComposeSettled] = useState(0);
  useEffect(() => {
    if (composeSettled > 0) {
      sendMessage({ type: "parse", code: composedCode() });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [composeSettled]);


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
      const resp = await fetch("/api/send", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          code: stripComposePrologue(code),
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
  // Error decoration (mirrors reference App.tsx): a parse or runtime error
  // yields a location in wasm's LineCol coords — [line, col], both 1-based.
  // Quote the offending line from the editor buffer above Monaco so the user
  // sees what broke without hunting through the code. Runtime errors are
  // non-fatal (toast-style banner); the worker stops its frame loop on them,
  // and Run re-parses to resume.
  const activeError = parseError ?? runtimeError;
  const errorLineQuote = (() => {
    if (!activeError || activeError.location === "None") return null;
    const loc = activeError.location;
    const line = "Span" in loc ? loc.Span[0][0] : loc.Pos[0];
    const lines = code.split("\n");
    if (line < 1 || line > lines.length) return null;
    return `line ${line}: ${lines[line - 1].trim()}`;
  })();
  const errorMessage = activeError?.message ?? null;

  // Error decoration (reference App.tsx): mark the offending source range
  // with a squiggle whose hover shows the message. Pos → single character;
  // Span → whole span. Both coordinate pairs are [line, col], 1-based.
  useEffect(() => {
    const editor = editorRef.current;
    if (!editor) return;
    decorationsRef.current?.clear();
    if (!activeError || activeError.location === "None") return;
    const loc = activeError.location;
    const range =
      "Span" in loc
        ? {
            startLineNumber: loc.Span[0][0],
            startColumn: loc.Span[0][1],
            endLineNumber: loc.Span[1][0],
            endColumn: loc.Span[1][1],
          }
        : {
            startLineNumber: loc.Pos[0],
            startColumn: loc.Pos[1],
            endLineNumber: loc.Pos[0],
            endColumn: loc.Pos[1] + 1,
          };
    decorationsRef.current = editor.createDecorationsCollection([
      {
        range,
        options: {
          hoverMessage: { value: activeError.message },
          className: "squiggly-error",
        },
      },
    ]);
  }, [activeError]);

  return (
    <div className="app">
      <div className="toolbar">
        <button onClick={() => navigate("/")}>← Gallery</button>
        <button onClick={onRun} title="Re-parse and restart the preview from the beginning" aria-label="Run">
          Run
        </button>
        <button onClick={onSend} disabled={!!sendStatus} title="Push this animation to the physical LED device. Replaces any stream already playing." aria-label="Send to device">
          Send to Device
        </button>
        {presetName && <span className="status-pill">{presetName}</span>}
        <span className="status-pill">{fps > 0 ? `${fps.toFixed(0)} fps` : ""}</span>
        {sendStatus && <span className="status-pill">{sendStatus}</span>}
        <span className="spacer" />

        {/* Loop-mode selector */}
        <label className="control-label">
          Mode
          <select value={mode} onChange={(e) => setMode(e.target.value as LoopMode)} title="How the pattern wraps along the strip when it reaches the end">
            {MODE_OPTIONS.map((o) => (
              <option key={o.value} value={o.value}>
                {o.label}
              </option>
            ))}
          </select>
        </label>

        {/* Speed controls how fast patterns move AND how often frames refresh
            (preview ≡ device invariant). Range slider + numeric override. */}
        <label className="control-label">
          Animation Speed
          <input
            type="range"
            min={1}
            max={60}
            step={1}
            value={speed}
            onChange={(e) => setSpeed(Number(e.target.value))}
            title="Animation speed in frames-per-second units; higher = faster motion AND faster refresh"
            style={{ width: 80 }}
          />
          <input
            type="number"
            min={1}
            max={100}
            step={1}
            value={speed}
            onChange={(e) => {
              const n = Number(e.target.value);
              if (!isNaN(n) && n >= 1 && n <= 100) setSpeed(n);
            }}
            title="Numeric speed override (1–100)"
            style={{ width: 50 }}
          />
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
            title="Preview column width; lower = wider LEDs per column, higher = finer detail"
            style={{ width: 60 }}
          />
        </label>

        <span className="status-pill">
          preview {gridWidth}×{gridHeight}
        </span>
      </div>
      {errorMessage && (
        <div className="errorBanner">
          <span>{activeError?.error_type === "Runtime" ? "Runtime" : "Parse"} error: </span>
          <span>{errorMessage}</span>
          {errorLineQuote && <span className="errorLine"> ({errorLineQuote})</span>}
        </div>
      )}
      <div className="editorBlock">
        <div className="editorPane">
          <MonacoEditor
            value={code}
            onChange={setCode}
            onEditorDidMount={(editor) => {
              editorRef.current = editor;
              editor.layout();
              editor.focus();
            }}
          />
        </div>
        <div className="previewPane">
          <canvas
            ref={canvasRef}
            className="previewCanvas"
            width={gridWidth}
            height={gridHeight * 4}
          />
          <div className="previewNote">
            Preview tiles ×4 to show repetition; real strip is 1032 px in a line. Mode: {mode} · W={gridWidth} · speed={speed}
          </div>
        </div>
      </div>
    </div>
  );
}

function sendMessage(message: PageToWorkerMessage) {
  worker.postMessage(message);
}