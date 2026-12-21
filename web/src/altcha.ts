// Altcha widget integration: fetches challenge from server, solves PoW in a
// Web Worker (via the official altcha-web library), and exposes the payload
// for mutation requests. Disabled by default; activated when /api/config
// reports altchaEnabled=true.

import type { ChallengeResponse } from "./types";

const ALTCHA_CDN = "https://cdn.jsdelivr.net/npm/altcha-lib@2";

interface AltchaSolverModule {
  solve?: (challenge: unknown) => Promise<string>;
}

let cachedPayload: string | null = null;
let enabled = false;
let solverLoaded = false;
let solverFn: ((challenge: unknown) => Promise<string>) | null = null;

/** Check server config once at startup; caches result. */
export async function initAltcha(): Promise<void> {
  try {
    const resp = await fetch("/api/config");
    if (!resp.ok) return;
    const cfg: unknown = await resp.json();
    if (cfg && typeof cfg === "object" && "altchaEnabled" in cfg) {
      enabled = !!(cfg as Record<string, unknown>).altchaEnabled;
    }
  } catch {
    enabled = false;
  }
}

/** Returns true if altcha gating is active on this server instance. */
export function isAltchaEnabled(): boolean {
  return enabled;
}

/** Load the altcha-web solver module from CDN (once). */
async function loadSolver(): Promise<((challenge: unknown) => Promise<string>) | null> {
  if (solverFn) return solverFn;
  if (!solverLoaded) {
    // Dynamic import required: specifier is runtime-selected from CDN URL
    // that cannot be resolved at build time.
    try {
      const mod = (await import(/* @vite-ignore */ `${ALTCHA_CDN}/dist/altcha.web.js`)) as AltchaSolverModule;
      if (typeof mod.solve === "function") {
        solverFn = mod.solve.bind(mod);
      } else if (typeof mod === "function") {
        solverFn = mod as (challenge: unknown) => Promise<string>;
      }
    } catch (err) {
      console.warn("altcha: failed to load solver module:", err);
      return null;
    }
    solverLoaded = true;
  }
  return solverFn;
}

/**
 * Solve a fresh challenge and cache the resulting payload string.
 * Falls back gracefully if unavailable (returns null).
 */
export async function solveChallenge(): Promise<string | null> {
  if (!enabled) return null;
  try {
    const chalResp = await fetch("/api/altcha/challenge");
    if (!chalResp.ok) return null;
    const chalData: ChallengeResponse = await chalResp.json();

    const solve = await loadSolver();
    if (!solve) return null;

    const payload = await solve(chalData.challenge ?? chalData);
    if (payload) {
      cachedPayload = payload;
    }
    return cachedPayload;
  } catch (err) {
    console.warn("altcha: failed to solve challenge:", err);
    return null;
  }
}

/** Get the current cached payload, solving a new one if needed. */
export async function getAltchaPayload(): Promise<string | null> {
  if (!enabled) return null;
  if (cachedPayload) return cachedPayload;
  return solveChallenge();
}

/** Clear cached payload (e.g. after use or on error). */
export function clearAltchaPayload(): void {
  cachedPayload = null;
}

/**
 * Wrap a fetch call to automatically include the Altcha payload header
 * for mutating methods. No-op when altcha is disabled.
 */
export async function altchaFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const method = init?.method?.toUpperCase() ?? "";
  if (!enabled || method === "" || method === "GET" || method === "HEAD") {
    return fetch(input, init);
  }
  const payload = await getAltchaPayload();
  if (!payload) {
    throw new Error("altcha: unable to obtain proof-of-work payload");
  }
  const headers = new Headers(init?.headers);
  headers.set("X-Altcha-Payload", payload);
  const resp = await fetch(input, { ...init, headers });
  if (resp.status === 403) {
    clearAltchaPayload();
  }
  return resp;
}