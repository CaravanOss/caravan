import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

// Keep internal/ui/dist/.gitkeep intact after emptyOutDir clears dist/.
function keepGitkeep(): Plugin {
  return {
    name: "keep-gitkeep",
    closeBundle() {
      writeFileSync(resolve(fileURLToPath(new URL("../internal/ui/dist/.gitkeep", import.meta.url))), "");
    },
  };
}

// The built UI is embedded in the Go binary (internal/ui/dist).
export default defineConfig({
  plugins: [react(), tailwindcss(), keepGitkeep()],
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
    // During development, proxy the API to a running agent, or to a control
    // plane (CARAVAN_ADDR=http://127.0.0.1:9080):
    //   CARAVAN_ADDR=http://127.0.0.1:9090 npm run dev
    proxy: {
      "/api": { target: process.env.CARAVAN_ADDR ?? "http://127.0.0.1:9090", ws: true },
      "/caravan.v1.": { target: process.env.CARAVAN_ADDR ?? "http://127.0.0.1:9090" },
    },
  },
});
