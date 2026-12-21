// Hash-based SPA router: #/ → gallery, #/edit/:slug?code=... → editor.
// Hash routing keeps the Go spaHandler (which only knows file paths and
// index.html fallback) untouched.

import { useCallback, useEffect, useState } from "react";

export type Route =
  | { view: "gallery" }
  | { view: "builder" }
  | { view: "editor"; slug: string | null; code: string | null };

function parseHash(hash: string): Route {
  // Strip leading '#' and any query-ish suffix; hash format is intentionally
  // simple so no URL parser is needed.
  const h = hash.startsWith("#") ? hash.slice(1) : hash;
  const pathPart = h.split("?")[0];
  const segments = pathPart.split("/").filter(Boolean);
  if (segments[0] === "edit") {
    let slug: string | null = null;
    let code: string | null = null;
    if (segments.length > 1) {
      try {
        slug = decodeURIComponent(segments[1]);
      } catch {
        slug = segments[1];
      }
    }
    const qs = new URLSearchParams(h.includes("?") ? h.slice(h.indexOf("?") + 1) : "");
    const rawCode = qs.get("code");
    if (rawCode) {
      try {
        code = atob(rawCode);
      } catch {
        code = null;
      }
    }
    return { view: "editor", slug, code };
  }
  if (segments[0] === "builder") {
    return { view: "builder" };
  }
  return { view: "gallery" };
}

export function navigate(path: string) {
  if (path === "/builder" || path === "#/builder") {
    window.location.hash = "#/builder";
    return;
  }
  window.location.hash = path.startsWith("#") ? path : `#${path}`;
}

export function useRoute(): Route {
  const [route, setRoute] = useState<Route>(() => parseHash(window.location.hash));

  const onHashChange = useCallback(() => {
    setRoute(parseHash(window.location.hash));
  }, []);

  useEffect(() => {
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, [onHashChange]);

  return route;
}

// Encode code into the share-link fragment used by Copy Link (PLAN §5.2):
// base64 in a #code= parameter so sharing needs no server round-trip.
export function encodeCodeForURL(code: string): string {
  return btoa(code);
}