import fs from "fs";
import net from "net";
import os from "os";
import path from "path";

import { defineConfig } from "@playwright/test";

// =============================================================================
// Browser Configuration
// =============================================================================
// Add new browsers here - each browser gets its own isolated server and database.
// Tests within a browser run serially, but different browsers run in parallel.

const BROWSERS = ["chromium", "firefox"] as const;
type BrowserName = (typeof BROWSERS)[number];

// =============================================================================
// Port Allocation
// =============================================================================

/**
 * Find an available port by briefly binding to port 0 (OS assigns a free port).
 */
function findAvailablePort(): Promise<number> {
  return new Promise((resolve) => {
    const server = net.createServer();
    server.listen(0, "127.0.0.1", () => {
      const port = (server.address() as net.AddressInfo).port;
      server.close(() => resolve(port));
    });
  });
}

// =============================================================================
// Per-Browser Configuration
// =============================================================================

interface BrowserConfig {
  browser: BrowserName;
  apiPort: number;
  frontendPort: number;
  tmpDir: string;
  dbPath: string;
  cacheDir: string;
  pluginDir: string;
  pluginDataDir: string;
}

interface E2EConfig {
  browsers: BrowserConfig[];
}

/**
 * Get or create E2E configuration for all browsers.
 * Uses a file keyed by a unique ID to ensure all Playwright workers share
 * the same ports and temp directories.
 */
async function getOrCreateE2EConfig(): Promise<E2EConfig> {
  const configKey = process.env.E2E_CONFIG_KEY || String(process.pid);
  process.env.E2E_CONFIG_KEY = configKey;

  const configFile = path.join(
    os.tmpdir(),
    `shisho-e2e-config-${configKey}.json`,
  );

  if (fs.existsSync(configFile)) {
    return JSON.parse(fs.readFileSync(configFile, "utf-8"));
  }

  // First invocation - allocate ports and create temp directories for each browser
  const browsers = await Promise.all(
    BROWSERS.map(async (browser): Promise<BrowserConfig> => {
      const apiPort = await findAvailablePort();
      const frontendPort = await findAvailablePort();
      const tmpDir = fs.mkdtempSync(
        path.join(os.tmpdir(), `shisho-e2e-${browser}-`),
      );
      const dbPath = path.join(tmpDir, "data.sqlite");
      const cacheDir = path.join(tmpDir, "cache");
      const pluginDir = path.join(tmpDir, "plugins");
      // Plugin data defaults to /config/plugins/data, which is not writable
      // outside the container.
      const pluginDataDir = path.join(tmpDir, "plugin-data");

      // Ensure cache and plugin directories exist
      fs.mkdirSync(cacheDir, { recursive: true });
      fs.mkdirSync(pluginDir, { recursive: true });

      return {
        browser,
        apiPort,
        frontendPort,
        tmpDir,
        dbPath,
        cacheDir,
        pluginDir,
        pluginDataDir,
      };
    }),
  );

  const config: E2EConfig = { browsers };
  fs.writeFileSync(configFile, JSON.stringify(config));
  return config;
}

// =============================================================================
// Generate Playwright Configuration
// =============================================================================

const e2eConfig = await getOrCreateE2EConfig();

// Store all browser configs in environment for test access
// Tests will look up their browser's API port using testInfo.project.name
process.env.E2E_BROWSER_CONFIGS = JSON.stringify(
  Object.fromEntries(
    e2eConfig.browsers.map((b) => [b.browser, { apiPort: b.apiPort }]),
  ),
);

interface WebServerConfig {
  command: string;
  url: string;
  reuseExistingServer: boolean;
  timeout: number;
  env: Record<string, string>;
}

/**
 * Generate webServer entries for a browser (API + frontend).
 */
function createWebServers(config: BrowserConfig): WebServerConfig[] {
  // Allow reusing servers started by a concurrent run
  // (pnpm test:e2e runs chromium and firefox in parallel, both try to start all servers)
  const reuseExistingServer = true;

  return [
    {
      // Build the API binary and `exec` it directly. Do NOT route this through
      // `mise start:api` (which wraps `go run ./cmd/api` in the dev launcher) or any other wrapper.
      //
      // Playwright spawns the webServer with `detached: true` (its own process
      // group) and, on teardown, force-kills it with `process.kill(-pid,
      // "SIGKILL")`, a process-GROUP kill. For that to reap the API, the API
      // must live in the process group whose leader is the PID Playwright
      // spawned. Two things break that:
      //   1. `go run` spawns the real api binary as a child and does not
      //      forward signals to it, so the binary is orphaned.
      //   2. `mise <task>` (a Go program) puts the task subprocess in a
      //      separate process group on Linux, so it escapes the group kill
      //      even when the task itself execs the binary.
      // Either way the orphaned api keeps this command's stdout pipe open and
      // Playwright hangs after the tests finish, until the CI step times out.
      //
      // Inlining `sh -c "go build … && exec …"` fixes both: `exec` replaces the
      // shell with the api binary, so the binary IS the process-group leader
      // Playwright tracks. The group SIGKILL reaches it (and during the build
      // phase the kill still reaches the shell + go build in the same group).
      // Per-browser binary names avoid any concurrent-build race when chromium
      // and firefox build in parallel (local `mise test:e2e`).
      command: `go build -o ./build/api/api-e2e-${config.browser} ./cmd/api && exec ./build/api/api-e2e-${config.browser}`,
      url: `http://localhost:${config.apiPort}/health`,
      reuseExistingServer,
      timeout: 60000,
      env: {
        DATABASE_FILE_PATH: config.dbPath,
        SERVER_PORT: String(config.apiPort),
        CACHE_DIR: config.cacheDir,
        PLUGIN_DIR: config.pluginDir,
        PLUGIN_DATA_DIR: config.pluginDataDir,
        JWT_SECRET: `e2e-test-secret-at-least-32-characters-${config.browser}`,
        SHISHO_TEST_MODE: "true", // Enables test-only API endpoints
      },
    },
    {
      command: `pnpm start --port ${config.frontendPort}`,
      url: `http://localhost:${config.frontendPort}`,
      reuseExistingServer,
      timeout: 30000,
      env: {
        API_PORT: String(config.apiPort),
        // Each browser gets its own Vite cache to prevent dependency pre-bundling
        // corruption when multiple Vite instances run from the same project directory.
        VITE_CACHE_DIR: path.join(config.tmpDir, "vite-cache"),
      },
    },
  ];
}

/**
 * Generate a Playwright project for a browser.
 */
function createProject(config: BrowserConfig) {
  return {
    name: config.browser,
    // Playwright empties a project's output directory as its run starts.
    // mise check:quiet runs this suite beside the docs suite, and mise
    // test:e2e runs chromium beside firefox, so each keeps its own, or one
    // run's start would delete the traces and failure snapshots of another.
    outputDir: `test-results/${config.browser}`,
    use: {
      browserName: config.browser,
      baseURL: `http://localhost:${config.frontendPort}`,
    },
  };
}

// Check if a specific project was requested via --project flag
function getRequestedProject(): string | null {
  const projectIndex = process.argv.findIndex((arg) => arg === "--project");
  if (projectIndex !== -1 && process.argv[projectIndex + 1]) {
    return process.argv[projectIndex + 1];
  }
  const projectArg = process.argv.find((arg) => arg.startsWith("--project="));
  if (projectArg) {
    return projectArg.split("=")[1];
  }
  return null;
}

const requestedProject = getRequestedProject();

// Only start servers for the requested project, or all if none specified
const browsersToStart = requestedProject
  ? e2eConfig.browsers.filter((b) => b.browser === requestedProject)
  : e2eConfig.browsers;

// e2e/globalSetup.ts loads the app in these before the first test.
process.env.E2E_STARTED_BROWSERS = browsersToStart
  .map((b) => b.browser)
  .join(",");

const webServers = browsersToStart.flatMap(createWebServers);
const projects = e2eConfig.browsers.map(createProject);

export default defineConfig({
  testDir: "./e2e",
  // Not the default, which also takes *.test.ts: e2e/reporters has vitest
  // tests.
  testMatch: "**/*.spec.ts",
  globalSetup: "./e2e/globalSetup.ts",
  timeout: 30000,
  retries: process.env.CI ? 1 : 0,
  // A test that passes only on its retry passes the job, so CI also reports
  // it (e2e/reporters/flaky.ts). dot is Playwright's own default in CI.
  reporter: process.env.CI ? [["dot"], ["./e2e/reporters/flaky.ts"]] : "list",
  // A suite that runs this long in CI has hung. Stopping it here, under the
  // workflow's 20-minute step timeout, reports which tests were still
  // running, where the step timeout would kill it without a word.
  globalTimeout: process.env.CI ? 18 * 60_000 : undefined,
  // Single worker ensures all tests run sequentially, avoiding database
  // race conditions between test files. Browsers run one after another.
  workers: 1,
  use: {
    trace: "on-first-retry",
  },
  projects,
  webServer: webServers,
});
