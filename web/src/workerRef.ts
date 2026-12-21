// Vite handles Worker bundling via `new URL(..., import.meta.url)`.
export const worker = new Worker(new URL("./previewWorker.ts", import.meta.url), {
  type: "module",
});