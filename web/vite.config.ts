import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: process.env.CECA_WEB_OUTDIR || "../daemon/internal/server/webdist",
    emptyOutDir: true,
    sourcemap: false,
  },
  server: {
    proxy: {
      "/api": {
        target: "http://127.0.0.1:38421",
        changeOrigin: true,
        ws: true,
      },
    },
  },
});
