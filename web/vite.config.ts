import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";

// The built UI is embedded in the Go binary (internal/ui/dist).
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
  },
  build: {
    outDir: "../internal/ui/dist",
    emptyOutDir: true,
    // Never inline assets as data: URLs: the agent's Content-Security-Policy
    // only allows fonts and scripts from its own origin.
    assetsInlineLimit: 0,
    // A single bundle is fine: the UI is served from the agent's own binary.
    chunkSizeWarningLimit: 1000,
  },
  server: {
    // During development, proxy the API to a running agent:
    //   WARD_ADDR=http://127.0.0.1:9090 npm run dev
    proxy: {
      "/api": { target: process.env.WARD_ADDR ?? "http://127.0.0.1:9090", ws: true },
    },
  },
});
