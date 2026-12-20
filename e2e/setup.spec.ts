/**
 * E2E tests for the admin account setup flow.
 *
 * These tests verify the first-time admin setup experience.
 * beforeAll clears users to ensure setup page is accessible.
 *
 * Running:
 *   pnpm test:e2e                    # Run all E2E tests
 *   pnpm test:e2e e2e/setup.spec.ts  # Run only setup tests
 */

import type { Page } from "@playwright/test";

import { expect, getApiBaseURL, request, test } from "./fixtures";

async function gotoSetup(page: Page, path = "/setup") {
  await page.goto(path, { waitUntil: "domcontentloaded" });
  await expect(page).toHaveURL("/setup");
  await expect(page.getByRole("heading", { name: "Welcome!" })).toBeVisible();
}

test.describe("Setup Flow", () => {
  test.beforeAll(async ({ browser }) => {
    const apiBaseURL = getApiBaseURL(browser.browserType().name());
    const apiContext = await request.newContext({ baseURL: apiBaseURL });
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    await apiContext.dispose();
  });

  test("redirects to setup when no users exist", async ({ page }) => {
    await gotoSetup(page, "/");
    await expect(
      page.getByText("Create your admin account to get started"),
    ).toBeVisible();
  });

  test("shows validation error for password mismatch", async ({ page }) => {
    await gotoSetup(page);
    await page.getByLabel("Username").fill("testadmin");
    await page.getByLabel("Password", { exact: true }).fill("password123");
    await page.getByLabel("Confirm Password").fill("different456");
    await page.getByRole("button", { name: "Create Admin Account" }).click();
    await expect(page.getByText("Passwords do not match")).toBeVisible();
    await expect(page).toHaveURL("/setup");
  });
});

test.describe("First run", () => {
  let mediaPath: string;

  test.beforeAll(async ({ browser }) => {
    const apiContext = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    const resp = await apiContext.post("/api/test/media-folder", {
      data: {
        books: [
          { title: "First Run Book", fileType: "epub" },
          { title: "First Run Comic", fileType: "cbz" },
        ],
      },
    });
    expect(resp.status()).toBe(201);
    mediaPath = (await resp.json()).path;
    await apiContext.dispose();
  });

  test.afterAll(async ({ browser }) => {
    const apiContext = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    await apiContext.dispose();
  });

  test("goes from the account through Setup to the scanning library", async ({
    page,
  }) => {
    // The enrichment step lists the official repository's plugins. Keep the
    // test off the network with a stand-in for it.
    await page.route(
      (url) => url.pathname === "/api/plugins/available",
      (route) =>
        route.fulfill({
          json: [
            {
              scope: "shisho",
              id: "goodreads-enricher",
              name: "Goodreads Enricher",
              overview: "Fetches book metadata and covers from Goodreads",
              description: "",
              homepage: "",
              imageUrl: "",
              is_official: true,
              compatible: true,
              versions: [
                {
                  version: "1.0.0",
                  minShishoVersion: "0.0.0",
                  manifestVersion: 1,
                  releaseDate: "2026-01-01",
                  changelog: "",
                  downloadUrl: "",
                  sha256: "",
                  compatible: true,
                  capabilities: {
                    identifierTypes: [],
                    httpAccess: {
                      description: "",
                      domains: ["*.goodreads.com"],
                    },
                  },
                },
              ],
            },
          ],
        }),
    );

    // Account
    await gotoSetup(page);
    await page.getByLabel("Username").fill("firstadmin");
    await page.getByLabel("Password", { exact: true }).fill("password123");
    await page.getByLabel("Confirm Password").fill("password123");
    await page.getByRole("button", { name: "Create Admin Account" }).click();

    // Library
    await expect(page).toHaveURL("/setup/library");
    await expect(
      page.getByRole("heading", { name: "Where are your books?" }),
    ).toBeVisible();
    await page.getByLabel("Library name").fill("First Library");
    await page
      .getByRole("textbox", { name: "Folder 1", exact: true })
      .fill(mediaPath);
    await expect(
      page.getByRole("checkbox", {
        name: "Organize file structure during scans",
      }),
    ).toBeChecked();
    await page.getByRole("button", { name: "Continue", exact: true }).click();

    // Enrichment, skipped
    await expect(page).toHaveURL("/setup/plugins");
    await expect(
      page.getByText("We found about 1 ebook and 1 comic."),
    ).toBeVisible();
    await page.getByRole("button", { name: "Skip this step" }).click();

    // The library, with its Books arriving and Getting Started in the nav
    await expect(page).toHaveURL(/\/libraries\/\d+/);
    await expect(page.getByText("First Run Book").first()).toBeVisible({
      timeout: 30_000,
    });
    await expect(
      page.getByRole("button", { name: /^Getting Started/ }),
    ).toBeVisible();
    await expect(
      page.getByRole("dialog", { name: "Getting Started" }),
    ).toHaveCount(0);
  });
});

test.describe("First run with files Shisho can't open", () => {
  let mediaPath: string;

  test.beforeAll(async ({ browser }) => {
    const apiContext = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    const resp = await apiContext.post("/api/test/media-folder", {
      data: {
        books: [
          { title: "Saga 01", fileType: "cbr" },
          { title: "Saga 02", fileType: "cbr" },
        ],
      },
    });
    expect(resp.status()).toBe(201);
    mediaPath = (await resp.json()).path;
    await apiContext.dispose();
  });

  test.afterAll(async ({ browser }) => {
    const apiContext = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    await apiContext.dispose();
  });

  test("recommends the plugin that opens them and saves its deletion setting before the library", async ({
    page,
  }) => {
    const version = (capabilities: object) => ({
      version: "0.1.0",
      minShishoVersion: "0.0.0",
      manifestVersion: 1,
      releaseDate: "2026-01-01",
      changelog: "",
      downloadUrl: "",
      sha256: "",
      compatible: true,
      capabilities: { identifierTypes: [], ...capabilities },
    });
    const official = (id: string, name: string, capabilities: object) => ({
      scope: "shisho",
      id,
      name,
      overview: "",
      description: "",
      homepage: "",
      imageUrl: "",
      is_official: true,
      compatible: true,
      versions: [version(capabilities)],
    });
    // A stand-in for the official repository, which keeps the test off the
    // network: a comics enricher and a converter that opens CBRs.
    await page.route(
      (url) => url.pathname === "/api/plugins/available",
      (route) =>
        route.fulfill({
          json: [
            official("manga-enricher", "Manga Enricher", {
              httpAccess: { description: "", domains: ["*.example.com"] },
            }),
            official("cbr-converter", "CBR Converter", {
              inputConverter: {
                description: "",
                sourceTypes: ["cbr", "cbz"],
                mimeTypes: ["application/vnd.rar", "application/zip"],
                targetType: "cbz",
                replacesSource: true,
              },
            }),
          ],
        }),
    );
    // Installs and the setting are answered here, since the stand-ins can't
    // be downloaded; the library is created for real. Each write is noted
    // in the order the page sent it.
    const writes: { method: string; path: string; body: unknown }[] = [];
    page.on("request", (req) => {
      const path = new URL(req.url()).pathname;
      if (
        req.method() !== "GET" &&
        (path.startsWith("/api/plugins/installed") || path === "/api/libraries")
      ) {
        writes.push({
          method: req.method(),
          path,
          body: req.postDataJSON(),
        });
      }
    });
    await page.route(
      (url) => url.pathname === "/api/plugins/installed",
      (route) => {
        if (route.request().method() !== "POST") return route.fallback();
        const { scope, id, name, version } = route.request().postDataJSON();
        return route.fulfill({
          status: 201,
          json: { scope, id, name, version, status: 0, enabled: true },
        });
      },
    );
    await page.route(
      (url) => url.pathname === "/api/plugins/installed/shisho/cbr-converter",
      (route) => route.fulfill({ status: 204 }),
    );

    // Account
    await gotoSetup(page);
    await page.getByLabel("Username").fill("cbradmin");
    await page.getByLabel("Password", { exact: true }).fill("password123");
    await page.getByLabel("Confirm Password").fill("password123");
    await page.getByRole("button", { name: "Create Admin Account" }).click();

    // Library
    await expect(page).toHaveURL("/setup/library");
    await page.getByLabel("Library name").fill("Comics");
    await page
      .getByRole("textbox", { name: "Folder 1", exact: true })
      .fill(mediaPath);
    await page.getByRole("button", { name: "Continue", exact: true }).click();

    // Plugins: the CBRs count as comics, and the converter is ticked in its
    // own group with deletion left off.
    await expect(page).toHaveURL("/setup/plugins");
    await expect(
      page.getByRole("heading", { name: "Add plugins" }),
    ).toBeVisible();
    await expect(page.getByText("We found about 2 comics.")).toBeVisible();
    const group = page.getByRole("group", { name: "Open the files we found" });
    await expect(group).toContainText(
      "We found 2 CBR files, which need a plugin to read.",
    );
    await expect(
      group.getByRole("checkbox", { name: "Install CBR Converter" }),
    ).toBeChecked();
    await expect(
      page.getByRole("checkbox", { name: "Install Manga Enricher" }),
    ).toBeChecked();
    const deleteOriginals = group.getByRole("checkbox", {
      name: "Delete originals after converting",
    });
    await expect(deleteOriginals).not.toBeChecked();
    await deleteOriginals.check();

    await page.getByRole("button", { name: "Finish setup" }).click();

    await expect(page).toHaveURL(/\/libraries\/\d+/);
    expect(writes.map((w) => [w.method, w.path])).toEqual([
      ["POST", "/api/plugins/installed"],
      ["POST", "/api/plugins/installed"],
      ["PATCH", "/api/plugins/installed/shisho/cbr-converter"],
      ["POST", "/api/libraries"],
    ]);
    expect(writes[0].body).toMatchObject({ id: "cbr-converter" });
    expect(writes[2].body).toEqual({ delete_originals: true });
  });
});
