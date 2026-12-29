import { defineConfig } from "vite";
import preact from "@preact/preset-vite";

// The daemon serves web/dist. In development run `vite build --watch` and start
// gitdeckd with --ui web/dist (see `make dev`), so there is no proxy to keep in sync.
export default defineConfig({
  plugins: [preact()],
  build: {
    outDir: "dist",
    emptyOutDir: false,
    target: "es2022",
    sourcemap: false,
    cssCodeSplit: false,
    chunkSizeWarningLimit: 300,
  },
});
