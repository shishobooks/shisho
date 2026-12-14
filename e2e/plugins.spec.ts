/**
 * E2E tests for the redesigned Plugins admin UI (/admin/plugins).
 *
 * This file covers UI-structural behavior that does not require plugin
 * seeding: routing, tab selection, legacy redirects, empty-state copy.
 *
 * Flows that require plugin seeding live in:
 *   - e2e/plugin-install.spec.ts   (install)
 *   - e2e/plugin-lifecycle.spec.ts (uninstall, enable/disable, update)
 *   - e2e/plugin-config.spec.ts    (config save)
 *
 * Running:
 *   pnpm test:e2e                        # Run all E2E tests
 *   pnpm test:e2e e2e/plugins.spec.ts    # Run only this file
 */

import type { Page } from "@playwright/test";

import { expect, getApiBaseURL, request, test } from "./fixtures";

async function loginAsAdmin(page: Page) {
  await page.goto("/login");
  await page.getByLabel("Username").fill("plugintest");
  await page.getByLabel("Password").fill("password123");
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page).toHaveURL("/admin/libraries");
}

test.describe("Plugins UI (redesigned)", () => {
  test.beforeAll(async ({ browser }) => {
    const apiBaseURL = getApiBaseURL(browser.browserType().name());
    const apiContext = await request.newContext({ baseURL: apiBaseURL });
    // Wipe plugin state left behind by any preceding plugin-lifecycle / -config
    // specs so the "no plugins installed" empty-state test is independent.
    await apiContext.delete("/api/test/plugins?include_official=true");
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    await apiContext.post("/api/test/users", {
      data: { username: "plugintest", password: "password123" },
    });
    await apiContext.dispose();
  });

  test("redirects unauthenticated users to /login", async ({ page }) => {
    await page.goto("/admin/plugins");
    await expect(page).toHaveURL(/\/login/);
  });

  test("lands on Discover when no plugins are installed", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/plugins", { waitUntil: "domcontentloaded" });

    await expect(page).toHaveURL(/\/admin\/plugins\/discover$/);
    await expect(
      page.getByRole("heading", { name: "Plugins", exact: true }),
    ).toBeVisible();
    await expect(page.getByRole("tab", { name: "Discover" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  test("clicking Discover updates URL and selected tab", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/plugins/discover", {
      waitUntil: "domcontentloaded",
    });
    await page.getByRole("tab", { name: /Installed/ }).click();
    await expect(page).toHaveURL(/\/admin\/plugins$/);

    await page.getByRole("tab", { name: "Discover" }).click();

    await expect(page).toHaveURL(/\/admin\/plugins\/discover$/);
    await expect(page.getByRole("tab", { name: "Discover" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  test("clicking Installed from Discover returns to clean URL", async ({
    page,
  }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/plugins/discover");

    await page.getByRole("tab", { name: /Installed/ }).click();

    await expect(page).toHaveURL(/\/admin\/plugins$/);
    await expect(page.getByRole("tab", { name: /Installed/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  test("legacy /browse redirects to /discover", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/plugins/browse");

    await expect(page).toHaveURL(/\/admin\/plugins\/discover$/);
  });

  test("legacy /order opens Advanced dialog with Order tab active", async ({
    page,
  }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/plugins/order");

    const dialog = page.getByRole("dialog", {
      name: "Advanced plugin settings",
    });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole("tab", { name: "Order" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    await expect(page).toHaveURL(/\/admin\/plugins\/discover\?advanced=order$/);
  });

  test("legacy /repositories opens Advanced dialog with Repositories tab active", async ({
    page,
  }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/plugins/repositories");

    const dialog = page.getByRole("dialog", {
      name: "Advanced plugin settings",
    });
    await expect(dialog).toBeVisible();
    await expect(
      dialog.getByRole("tab", { name: "Repositories" }),
    ).toHaveAttribute("aria-selected", "true");
    await expect(page).toHaveURL(
      /\/admin\/plugins\/discover\?advanced=repositories$/,
    );

    // The section stays in the URL, so a reload reopens the same tab.
    await page.reload();
    await expect(dialog).toBeVisible();
    await expect(
      dialog.getByRole("tab", { name: "Repositories" }),
    ).toHaveAttribute("aria-selected", "true");
  });

  test("gear button opens Advanced dialog with Order and Repositories tabs", async ({
    page,
  }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/plugins/discover", {
      waitUntil: "domcontentloaded",
    });

    await page
      .getByRole("button", { name: "Advanced plugin settings" })
      .click();

    const dialog = page.getByRole("dialog", {
      name: "Advanced plugin settings",
    });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole("tab", { name: "Order" })).toBeVisible();
    await expect(
      dialog.getByRole("tab", { name: "Repositories" }),
    ).toBeVisible();
    await expect(page).toHaveURL(/\/admin\/plugins\/discover\?advanced=order$/);

    await dialog.getByRole("tab", { name: "Repositories" }).click();
    await expect(page).toHaveURL(
      /\/admin\/plugins\/discover\?advanced=repositories$/,
    );

    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await expect(page).toHaveURL(/\/admin\/plugins\/discover$/);
  });

  test("Installed tab shows empty state when no plugins installed", async ({
    page,
  }) => {
    await loginAsAdmin(page);
    await page.goto("/admin/plugins/discover", {
      waitUntil: "domcontentloaded",
    });
    await page.getByRole("tab", { name: /Installed/ }).click();

    await expect(
      page.getByRole("heading", { name: "No plugins installed" }),
    ).toBeVisible();
  });
});
