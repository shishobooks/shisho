import { createHash } from "crypto";
import fs from "fs";
import { createRequire } from "module";
import path from "path";

import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

// Read version from package.json
const packageJson = JSON.parse(
  fs.readFileSync(path.resolve(__dirname, "package.json"), "utf-8"),
);
const appVersion = packageJson.version || "dev";

/**
 * Stamps index.html with an ID for this build, which the Go server reads from
 * its embedded copy and sends back on every response (pkg/frontend BuildID).
 * A tab compares it with the one in the page it loaded to learn that the
 * server was upgraded. The ID hashes the finished index.html, whose script and
 * stylesheet names are content hashes that change whenever any chunk does, so
 * rebuilding unchanged code keeps the same ID.
 */
const buildId = (): Plugin => ({
  name: "shisho-build-id",
  apply: "build",
  transformIndexHtml: {
    order: "post",
    handler: (html) => {
      const id = createHash("sha256").update(html).digest("hex").slice(0, 12);
      return [
        {
          tag: "meta",
          attrs: { name: "shisho-build", content: id },
          injectTo: "head",
        },
      ];
    },
  },
});

const require = createRequire(import.meta.url);
const tesseractRoot = path.dirname(
  require.resolve("tesseract.js/package.json"),
);

// Text recognition for chapters from a table of contents page loads tesseract.js's
// worker, a WASM core, and the English model from Shisho itself, never a
// CDN, so a server with no internet access can read pages (ADR 0030). They
// sit under assets/, which the Go server caches as immutable, in a folder
// named for a hash of their contents, so updating any of the three packages
// changes the URL. Only the LSTM cores are kept, since the model is LSTM
// only; app/libraries/textRecognition.ts picks the SIMD one when the browser
// has SIMD.
const tesseractFiles: Record<string, string> = {
  "worker.min.js": path.join(tesseractRoot, "dist/worker.min.js"),
  "tesseract-core-lstm.wasm.js": require.resolve(
    "tesseract.js-core/tesseract-core-lstm.wasm.js",
    { paths: [tesseractRoot] },
  ),
  "tesseract-core-simd-lstm.wasm.js": require.resolve(
    "tesseract.js-core/tesseract-core-simd-lstm.wasm.js",
    { paths: [tesseractRoot] },
  ),
  "eng.traineddata.gz": path.join(
    path.dirname(require.resolve("@tesseract.js-data/eng/package.json")),
    "4.0.0_best_int/eng.traineddata.gz",
  ),
};
const tesseractHash = createHash("sha256");
for (const [name, file] of Object.entries(tesseractFiles)) {
  tesseractHash.update(name).update(fs.readFileSync(file));
}
const TESSERACT_ASSETS = `assets/tesseract-${tesseractHash.digest("hex").slice(0, 12)}`;

/**
 * Serves the text recognition files at TESSERACT_ASSETS in development and
 * writes them there in a build. The model goes out as plain bytes, never
 * with a gzip Content-Encoding: tesseract.js unzips it itself.
 */
const tesseractAssets = (): Plugin => ({
  name: "shisho-tesseract-assets",
  configureServer(server) {
    server.middlewares.use((req, res, next) => {
      const prefix = `/${TESSERACT_ASSETS}/`;
      const url = req.url?.split("?")[0] ?? "";
      const file = url.startsWith(prefix)
        ? tesseractFiles[url.slice(prefix.length)]
        : undefined;
      if (!file) return next();
      res.setHeader(
        "Content-Type",
        file.endsWith(".js") ? "text/javascript" : "application/octet-stream",
      );
      fs.createReadStream(file).pipe(res);
    });
  },
  generateBundle() {
    for (const [name, file] of Object.entries(tesseractFiles)) {
      this.emitFile({
        type: "asset",
        fileName: `${TESSERACT_ASSETS}/${name}`,
        source: fs.readFileSync(file),
      });
    }
  },
});

/**
 * Gets the API port with the following priority:
 * 1. API_PORT environment variable
 * 2. tmp/api.port file (written by an API the dev launcher started)
 * 3. Default port 3689
 */
function getApiPort(): number {
  // Check environment variable first
  if (process.env.API_PORT) {
    const port = parseInt(process.env.API_PORT, 10);
    if (!isNaN(port)) {
      return port;
    }
  }

  // Try reading from port file
  const portFilePath = path.resolve(__dirname, "tmp/api.port");
  try {
    if (fs.existsSync(portFilePath)) {
      const content = fs.readFileSync(portFilePath, "utf-8").trim();
      const port = parseInt(content, 10);
      if (!isNaN(port)) {
        return port;
      }
    }
  } catch {
    // Ignore errors, fall through to default
  }

  // Default port
  return 3689;
}

// https://vite.dev/config/
export default defineConfig({
  // Allow E2E tests to isolate Vite's dependency pre-bundling cache per browser,
  // preventing corruption when multiple Vite instances run from the same project.
  ...(process.env.VITE_CACHE_DIR
    ? { cacheDir: process.env.VITE_CACHE_DIR }
    : {}),
  server: {
    host: "0.0.0.0",
    strictPort: false, // Allow Vite to auto-increment port if busy
    watch: {
      // The iOS build (mobile/ios/build) holds thousands of files that are
      // never the web app's.
      ignored: ["**/coverage/**", "**/website/**", "**/mobile/**"],
    },
    proxy: {
      "/api": {
        target: `http://localhost:${getApiPort()}`,
      },
      // OPDS stays at its public root path in development and production.
      "/opds": {
        target: `http://localhost:${getApiPort()}`,
      },
      // eReader browser UI routes (API key auth for stock browser support)
      "/ereader": {
        target: `http://localhost:${getApiPort()}`,
      },
      // Short URL resolution for eReader setup
      "/e": {
        target: `http://localhost:${getApiPort()}`,
      },
      // The Shisho app's Device surface, so a phone can sign in at the web
      // port that `mise start` prints as the LAN URL.
      "/mobile": {
        target: `http://localhost:${getApiPort()}`,
      },
      // KOReader progress sync (Device credential auth)
      "/koreader": {
        target: `http://localhost:${getApiPort()}`,
      },
      // Kobo sync routes (API key auth for Kobo device sync)
      "/kobo": {
        target: `http://localhost:${getApiPort()}`,
        // Don't change the Host header - we want to preserve the original
        changeOrigin: false,
        configure: (proxy) => {
          // Forward the original Host header to the backend so it can build correct URLs
          // The proxyReq event fires when the proxy request is about to be sent
          proxy.on("proxyReq", (proxyReq, req) => {
            const host = req.headers.host;
            if (host) {
              proxyReq.setHeader("X-Forwarded-Host", host);
            }
            // Also send the port Vite is listening on - some clients (like Kobo)
            // don't include the port in the Host header even for non-standard ports
            const localPort = (req.socket as { localPort?: number }).localPort;
            if (localPort) {
              proxyReq.setHeader("X-Forwarded-Port", String(localPort));
            }
          });
        },
      },
    },
  },
  // Only the web app's page decides what to pre-bundle. Without this, Vite
  // scans every HTML file in the repository, including demo pages inside the
  // iOS build's package checkouts, fails on their imports, and skips
  // pre-bundling.
  optimizeDeps: {
    entries: ["index.html"],
  },
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./app"),
    },
  },
  build: {
    outDir: "./build/app",
    emptyOutDir: true, // also necessary
    // Vite inlines files under 4 KB as data URLs. The self-hosted fonts are
    // split by character range so a browser fetches only the pieces a page
    // uses; inlined, the small pieces would load on every page.
    assetsInlineLimit: (file) => (file.endsWith(".woff2") ? false : undefined),
  },
  clearScreen: false,
  plugins: [react(), tailwindcss(), buildId(), tesseractAssets()],
  define: {
    __APP_VERSION__: JSON.stringify(appVersion),
    __TESSERACT_ASSETS__: JSON.stringify(`/${TESSERACT_ASSETS}`),
  },
});
