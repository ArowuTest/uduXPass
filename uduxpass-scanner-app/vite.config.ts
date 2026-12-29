import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import path from "node:path";
import { defineConfig } from "vite";

/**
 * Vite config for uduxpass-scanner-app (PWA)
 *
 * Build outputs:
 *   dist/public/          — Vite SPA (served as static files)
 *   dist/public/service-worker.js — compiled service worker (must be at root)
 *   dist/index.js         — Express server bundle (esbuild, via npm run build)
 */
// A fresh build id on every `vite build` invocation. Injected into the service worker's
// cache name so each deploy produces a byte-different SW → the browser detects the update,
// activates the new worker, and clears the old caches. Without this, an installed PWA would
// keep serving the first cached shell forever and never receive new builds.
const BUILD_ID = process.env.SOURCE_VERSION /* Render */ || process.env.VERCEL_GIT_COMMIT_SHA || String(Date.now());

export default defineConfig({
  plugins: [react(), tailwindcss(), {
    name: "scanner-offline-assets",
    apply: "build",
    enforce: "post",
    generateBundle(_, bundle) {
      const worker = bundle["service-worker.js"];
      const files = Object.keys(bundle).filter(name =>
        name.startsWith("assets/") && !name.endsWith(".map")
      ).sort().map(name => "/" + name);
      if (worker?.type !== "chunk" || !files.some(file => file.endsWith(".js")) ||
          !files.some(file => file.endsWith(".css"))) this.error("Incomplete scanner shell");
      worker.code = "const __SCANNER_FILES__=" + JSON.stringify(files) + ";\n" + worker.code;
    },
  }],

  define: {
    __SW_BUILD_ID__: JSON.stringify(BUILD_ID),
  },

  resolve: {
    alias: {
      "@": path.resolve(import.meta.dirname, "src"),
      "@shared": path.resolve(import.meta.dirname, "shared"),
    },
  },

  envDir: path.resolve(import.meta.dirname),
  root: path.resolve(import.meta.dirname),

  build: {
    outDir: path.resolve(import.meta.dirname, "dist/public"),
    emptyOutDir: true,
    rollupOptions: {
      input: {
        main: path.resolve(import.meta.dirname, "index.html"),
        sw: path.resolve(import.meta.dirname, "src", "service-worker.ts"),
      },
      output: {
        codeSplitting: {
          groups: [
            { name: "camera", test: /node_modules[\\/]html5-qrcode[\\/]/ },
            { name: "react", test: /node_modules[\\/](react|react-dom|scheduler)[\\/]/ },
          ],
        },
        entryFileNames: (chunkInfo) => {
          // Service worker MUST be named service-worker.js at the root
          // so it can claim the widest scope.
          return chunkInfo.name === "sw"
            ? "service-worker.js"
            : "assets/[name]-[hash].js";
        },
      },
    },
  },

  server: {
    port: 3001,
    strictPort: false,
    host: true,
    proxy: {
      // Forward all /v1/* API calls to the Go backend in dev
      "/v1": {
        target: "http://localhost:8080",
        changeOrigin: true,
        secure: false,
      },
    },
    fs: {
      strict: true,
      deny: ["**/.*"],
    },
  },
});
