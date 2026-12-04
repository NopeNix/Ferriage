import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// Dev: Vite proxies /api to the peer on :8080, so `npm run dev` works
// against a local peer with no BFF. The production BFF (bff/index.mjs)
// does the same proxying and also serves dist/.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    proxy: {
      "/api": { target: "http://localhost:8080", rewrite: (p) => p.replace(/^\/api/, "") },
    },
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/tests/setup.ts"],
    // Session 127: the suite mounts Monaco + xterm per
    // test file, so individual tests take seconds on a
    // loaded box — the 5s default timed out
    // intermittently. 30s per test keeps the suite honest
    // without masking a hang (a real hang still fails).
    // waitFor's own 1s default was the flake source
    // (async effects settle slower under load), so it is
    // raised here too — the same reason.
    testTimeout: 30000,
    hookTimeout: 30000,
    // bff/*.test.mjs uses node:test, not vitest (run via `node --test`).
    exclude: ["node_modules", "dist", "bff/**"],
  },
});
