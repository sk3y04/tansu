import { fileURLToPath } from "node:url";
import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vitest/config";

// The SPA is embedded by the Go binary via //go:embed all:dist in web/webapi,
// so `vite build` must write to dist/ at the web module root. Relative base:
// the SPA is served from / by the same origin, never a sub-path.
export default defineConfig({
  plugins: [vue()],
  base: "./",
  build: {
    outDir: "dist",
    emptyOutDir: true,
  },
  server: {
    proxy: {
      "/api": {
        target: "http://127.0.0.1:8791",
        changeOrigin: false,
      },
      // Legacy alias kept for older browser tabs during a rolling upgrade.
      "/v1": {
        target: "http://127.0.0.1:8791",
        changeOrigin: false,
      },
    },
  },
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.ts"],
  },
});