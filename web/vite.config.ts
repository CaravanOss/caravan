import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// The built UI is embedded in the Go binary (internal/ui/dist).
export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    outDir: "../internal/ui/dist",
    emptyOutDir: true,
  },
  server: {
    // During development, proxy the API to a running agent:
    //   WARD_ADDR=http://127.0.0.1:8080 npm run dev
    proxy: {
      "/api": process.env.WARD_ADDR ?? "http://127.0.0.1:8080",
    },
  },
});
