// API client: fetch helpers for the JSON endpoints in docs/PLAN.md §4.1.
// Shapes mirror what the Go server returns; fields absent until the backend
// phase lands simply decode as undefined/empty — callers must degrade
// gracefully (the gallery shows an empty state, not a crash).

export type LoopMode = "repeat" | "scroll_left" | "scroll_right" | "shimmy";

export interface PresetSummary {
  slug: string;
  name: string;
  tags: string;
  mode: LoopMode;
  grid_width: number;
}

export interface Preset extends PresetSummary {
  code: string;
}

async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(path);
  if (!res.ok) {
    throw new Error(`GET ${path}: HTTP ${res.status}`);
  }
  return (await res.json()) as T;
}

export async function listPresets(): Promise<PresetSummary[]> {
  return getJSON<PresetSummary[] | { presets?: PresetSummary[] }>("/api/presets")
    .then((body) => (Array.isArray(body) ? body : body.presets ?? []));
}

export async function getPreset(slug: string): Promise<Preset> {
  return getJSON<Preset>(`/api/presets/${encodeURIComponent(slug)}`);
}

export async function llmGenerate(prompt: string, altchaPayload?: string | null): Promise<{ code?: string; messages?: any[]; error?: string }> {
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  if (altchaPayload) {
    headers["X-Altcha-Payload"] = altchaPayload;
  }
  const res = await fetch("/api/llm/generate", {
    method: "POST",
    headers,
    body: JSON.stringify({ prompt }),
  });
  const data = await res.json();
  // Normalize error: Go altcha middleware returns {"error":{"message":"..."}} (nested),
  // while other handlers return {"error":"..."} (flat). Extract string either way.
  if (data.error && typeof data.error === "object" && typeof data.error.message === "string") {
    data.error = data.error.message;
  }
  return data as { code?: string; messages?: any[]; error?: string };
}