import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: { outDir: "../cmd/discavium/web/dist", emptyOutDir: true, license: { fileName: ".vite/license.json" } },
  server: { host: "127.0.0.1", proxy: { "/api": { target: "http://127.0.0.1:18590", changeOrigin: true } } },
});
