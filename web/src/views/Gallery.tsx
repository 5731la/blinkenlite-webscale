// Gallery view: fetches GET /api/presets and renders preset cards.
// The backend may not exist yet (404/empty) — that degrades to an empty
// state with a hint, never an error page.

import { useEffect, useState } from "react";
import { listPresets, PresetSummary } from "../api";
import { navigate } from "../router";

type LoadState =
  | { status: "loading" }
  | { status: "ok"; presets: PresetSummary[] }
  | { status: "empty" };

export function Gallery() {
  const [state, setState] = useState<LoadState>({ status: "loading" });

  useEffect(() => {
    let cancelled = false;
    listPresets()
      .then((presets) => {
        if (cancelled) return;
        setState(presets.length > 0 ? { status: "ok", presets } : { status: "empty" });
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        // Backend not landed yet (or unreachable): show a calm empty state.
        setState({ status: "empty" });
        console.warn("preset list unavailable:", err);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  if (state.status === "loading") {
    return <div className="gallery-status">Loading presets…</div>;
  }

  if (state.status === "empty") {
    return (
      <div className="gallery-empty">
        <p>No presets yet.</p>
        <p className="hint">
          The presets API is not reachable — this is expected until the backend
          phase lands. Open the editor to try a pattern anyway.
        </p>
        <button onClick={() => navigate("/edit")}>Open Editor</button>
        <button onClick={() => navigate("/builder")} style={{ marginLeft: 8 }}>Visual Builder</button>
      </div>
    );
  }

  return (
    <div className="gallery-grid">
      <div style={{ gridColumn: "1 / -1", marginBottom: 8 }}>
        <button onClick={() => navigate("/builder")}>+ Visual Builder</button>
      </div>
      {state.presets.map((preset) => (
        <button
          key={preset.slug}
          className="preset-card"
          onClick={() => navigate(`/edit/${encodeURIComponent(preset.slug)}`)}
        >
          <span className="preset-name">{preset.name}</span>
          <span className="preset-meta">
            {preset.mode}
            {preset.tags ? ` · ${preset.tags}` : ""}
          </span>
        </button>
      ))}
    </div>
  );
}