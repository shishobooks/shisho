/**
 * E2E regression test for long List names running off the page.
 *
 * A List name can be 200 characters with no space to break at, which a
 * History Import can create from a long shelf name. The Lists page and the
 * Devices page must cut it short or wrap it rather than scroll sideways.
 *
 * Layout overflow cannot be asserted in jsdom (no layout engine), so this
 * lives as an E2E test where a real browser computes scrollWidth/clientWidth.
 *
 * Running:
 *   pnpm e2e:chromium e2e/list-name-overflow.spec.ts
 */

import type { Page } from "@playwright/test";

import { expect, getApiBaseURL, request, test } from "./fixtures";

const USERNAME = "listnameoverflow";
const PASSWORD = "password123";
const LONG_NAME = "L".repeat(200);

test.describe("Long List names", () => {
  test.beforeAll(async ({ browser }) => {
    const apiBaseURL = getApiBaseURL(browser.browserType().name());
    const apiContext = await request.newContext({ baseURL: apiBaseURL });
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    await apiContext.post("/api/test/users", {
      data: { username: USERNAME, password: PASSWORD },
    });
    await apiContext.post("/api/test/libraries", {
      data: { name: "List Name Library" },
    });
    await apiContext.dispose();
  });

  test.afterAll(async ({ browser }) => {
    const apiBaseURL = getApiBaseURL(browser.browserType().name());
    const apiContext = await request.newContext({ baseURL: apiBaseURL });
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    await apiContext.dispose();
  });

  async function login(page: Page) {
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByLabel("Username").fill(USERNAME);
    await page.getByLabel("Password").fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.waitForURL(/\/admin\/libraries|\/libraries\//);
  }

  const expectNoSidewaysScroll = async (page: Page) => {
    const fits = await page.evaluate(
      () =>
        document.documentElement.scrollWidth <=
        document.documentElement.clientWidth,
    );
    expect(fits).toBe(true);
  };

  test("a 200-character List name doesn't push the Lists or Devices page sideways on a phone", async ({
    page,
  }) => {
    await login(page);
    const listResp = await page.request.post("/api/lists", {
      data: { name: LONG_NAME },
    });
    expect(listResp.ok()).toBe(true);
    const list = (await listResp.json()) as { id: number };
    const deviceResp = await page.request.post("/api/user/devices", {
      data: { name: "Reader", device_type: "browser" },
    });
    expect(deviceResp.ok()).toBe(true);
    const device = (await deviceResp.json()) as { id: string };
    const scopeResp = await page.request.patch(
      `/api/user/devices/${device.id}`,
      { data: { scope: { type: "list", list_id: list.id } } },
    );
    expect(scopeResp.ok()).toBe(true);

    await page.setViewportSize({ width: 375, height: 800 });

    await page.goto("/lists", { waitUntil: "domcontentloaded" });
    // The name is cut short, with the full name as its tooltip. The closed
    // menu drawer lists it too, so leave the drawer out.
    await expect(
      page
        .getByTitle(LONG_NAME)
        .and(page.locator(':not(aside[aria-label="Mobile navigation"] *)')),
    ).toBeVisible();
    await expectNoSidewaysScroll(page);

    await page.goto("/user/devices", { waitUntil: "domcontentloaded" });
    await expect(page.getByText(`List: ${LONG_NAME}`)).toBeVisible();
    await expectNoSidewaysScroll(page);
  });
});
