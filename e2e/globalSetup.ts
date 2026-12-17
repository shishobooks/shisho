import playwright, { type FullConfig } from "@playwright/test";

/**
 * Loads the web app once in each browser before any test starts.
 *
 * Playwright counts Vite as ready when it serves index.html, but Vite bundles
 * the dependencies and compiles the app only when a browser first asks for
 * them. During `mise check:quiet` that takes long enough to use up the first
 * test's whole timeout, and it would fail with its page just loaded.
 */
export default async function globalSetup(config: FullConfig) {
  // Only the servers playwright.config.ts started: without the others, a
  // --project run would wait for a server that never comes up.
  const started = new Set(
    (process.env.E2E_STARTED_BROWSERS ?? "").split(",").filter(Boolean),
  );
  for (const project of config.projects) {
    const { baseURL, browserName } = project.use;
    if (!baseURL || !browserName || !started.has(project.name)) continue;

    const browser = await playwright[browserName].launch();
    try {
      const page = await browser.newPage({ baseURL });
      await page.goto("/login", {
        timeout: 120_000,
        waitUntil: "domcontentloaded",
      });
      // Any screen will do: an empty server sends /login to /setup.
      await page.locator("#root > *").first().waitFor({ timeout: 120_000 });
    } finally {
      await browser.close();
    }
  }
}
