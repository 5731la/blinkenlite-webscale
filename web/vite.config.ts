import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The Go server serves the built dist via internal/web (embed.FS) and proxies
// /api requests in dev; base stays relative-friendly for embed serving.
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      "/api": "http://localhost:8080",
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    minify: false,
    sourcemap: true,
    chunkSizeWarningLimit: 1500,
    rollupOptions: {
      output: {
        manualChunks: {
          react: ["react", "react-dom"],
          monaco: ["monaco-editor"],
        },
      },
    },
  },
});