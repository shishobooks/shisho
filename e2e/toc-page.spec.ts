/**
 * E2E test for chapters from a table of contents page. It runs real tesseract.js, so
 * it's the one test that sees the worker, the WASM core, and the English
 * model load from Shisho's own assets.
 *
 * Running:
 *   pnpm e2e:chromium e2e/toc-page.spec.ts
 */

import type { Browser, Page } from "@playwright/test";

import { expect, getApiBaseURL, request, test } from "./fixtures";

const USERNAME = "tocpage";
const PASSWORD = "password123";

// The table of contents page lists six chapters in two columns, under a heading
// across both. Read in column order they are these, on these pages.
const CHAPTERS = [
  ["The Storm", 1],
  ["Ashes", 9],
  ["Smoke", 17],
  ["Embers", 25],
  ["Fire", 33],
  ["Rain", 41],
] as const;

let libraryId: number;
let bookId: number;
let fileId: number;

/** Renders the table of contents page as printed text and returns it as a PNG. */
const renderTOCPage = async (browser: Browser): Promise<string> => {
  const page = await browser.newPage({
    viewport: { width: 1200, height: 1600 },
  });
  const column = (rows: (typeof CHAPTERS)[number][]) =>
    rows
      .map(
        ([title, printed]) =>
          `<div class="row"><span>${title}</span><span>${printed}</span></div>`,
      )
      .join("");
  await page.setContent(`
    <style>
      body { margin: 0; background: #fff; color: #000; font: 48px Georgia, serif; }
      h1 { text-align: center; font-size: 64px; margin: 120px 0 80px; letter-spacing: 8px; }
      .columns { display: flex; justify-content: space-between; padding: 0 100px; }
      .column { width: 380px; }
      .row { display: flex; justify-content: space-between; margin-bottom: 60px; }
    </style>
    <h1>CONTENTS</h1>
    <div class="columns">
      <div class="column">${column([...CHAPTERS.slice(0, 3)])}</div>
      <div class="column">${column([...CHAPTERS.slice(3)])}</div>
    </div>`);
  const png = await page.screenshot({ type: "png" });
  await page.close();
  return png.toString("base64");
};

async function login(page: Page) {
  await page.goto("/login", { waitUntil: "domcontentloaded" });
  await page.getByLabel("Username").fill(USERNAME);
  await page.getByLabel("Password").fill(PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.waitForURL(/\/admin\/libraries|\/libraries\//);
}

test.describe("Chapters from a table of contents page", () => {
  test.beforeAll(async ({ browser }) => {
    const apiContext = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    await apiContext.post("/api/test/users", {
      data: { username: USERNAME, password: PASSWORD },
    });
    const libraryResp = await apiContext.post("/api/test/libraries", {
      data: { name: "Table of Contents Page Library" },
    });
    libraryId = ((await libraryResp.json()) as { id: number }).id;

    // The table of contents page is the second of 50 pages, so with Printed page 1
    // on the page after it, every chapter starts inside the File.
    const resp = await apiContext.post("/api/test/books", {
      data: {
        libraryId,
        title: "Contents Comic",
        fileType: "cbz",
        withFileOnDisk: true,
        pageCount: 50,
        pageWidth: 300,
        pageHeight: 400,
        cbzPageImages: { 1: await renderTOCPage(browser) },
      },
    });
    expect(resp.ok()).toBe(true);
    ({ id: bookId, fileId } = (await resp.json()) as {
      id: number;
      fileId: number;
    });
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

  test("reads a two-column table of contents page into chapters", async ({
    page,
  }) => {
    // The first read loads the core and the model from the dev server.
    test.setTimeout(120_000);
    await login(page);
    await page.goto(`/libraries/${libraryId}/books/${bookId}/files/${fileId}`, {
      waitUntil: "domcontentloaded",
    });

    await page
      .getByRole("button", { name: "Use table of contents page" })
      .click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "Page 2", exact: true }).click();
    await dialog.getByRole("button", { name: "Read this page" }).click();

    const rows = dialog.getByRole("list", { name: "Chapter rows" });
    await expect(rows).toBeVisible({ timeout: 90_000 });
    // The Cover and the Table of Contents come before the chapters read.
    await expect(dialog.getByLabel("Title of row 1")).toHaveValue("Cover");
    await expect(dialog.getByLabel("Title of row 2")).toHaveValue(
      "Table of Contents",
    );
    for (const [i, [title, printed]] of CHAPTERS.entries()) {
      await expect(dialog.getByLabel(`Title of row ${i + 3}`)).toHaveValue(
        title,
      );
      await expect(
        dialog.getByLabel(`Printed page of row ${i + 3}`),
      ).toHaveValue(String(printed));
    }
    await expect(dialog.getByLabel("Title of row 9")).toHaveCount(0);

    await dialog.getByRole("button", { name: "Apply", exact: true }).click();
    await expect(
      page.getByRole("heading", { name: "Editing chapters" }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(
      page.getByRole("heading", { name: "8 chapters" }),
    ).toBeVisible();

    await page.goto(
      `/libraries/${libraryId}/books/${bookId}/files/${fileId}/read`,
      { waitUntil: "domcontentloaded" },
    );
    await page.getByRole("combobox", { name: "Jump to chapter" }).click();
    await expect(page.getByRole("option")).toHaveText([
      "Cover",
      "Table of Contents",
      ...CHAPTERS.map(([title]) => title),
    ]);
  });

  test("reads only the part of the page dragged over", async ({ page }) => {
    test.setTimeout(120_000);
    await login(page);
    await page.goto(`/libraries/${libraryId}/books/${bookId}/files/${fileId}`, {
      waitUntil: "domcontentloaded",
    });

    await page
      .getByRole("button", { name: "Use table of contents page" })
      .click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "Page 2", exact: true }).click();

    // Drag a box around the right column.
    const image = dialog.getByRole("img", { name: "Page 2" });
    await expect
      .poll(() =>
        image.evaluate((img) => (img as HTMLImageElement).naturalWidth),
      )
      .toBeGreaterThan(0);
    const box = (await image.boundingBox())!;
    await page.mouse.move(box.x + box.width * 0.52, box.y + box.height * 0.15);
    await page.mouse.down();
    await page.mouse.move(box.x + box.width * 0.97, box.y + box.height * 0.6, {
      steps: 5,
    });
    await page.mouse.up();
    await dialog.getByRole("button", { name: "Read this area" }).click();

    const rows = dialog.getByRole("list", { name: "Chapter rows" });
    await expect(rows).toBeVisible({ timeout: 90_000 });
    for (const [i, [title, printed]] of CHAPTERS.slice(3).entries()) {
      await expect(dialog.getByLabel(`Title of row ${i + 3}`)).toHaveValue(
        title,
      );
      await expect(
        dialog.getByLabel(`Printed page of row ${i + 3}`),
      ).toHaveValue(String(printed));
    }
    await expect(dialog.getByLabel("Title of row 6")).toHaveCount(0);

    // The lines read in the box are outlined where they are on the page.
    const outline = dialog
      .getByTestId("toc-line-outline")
      .and(page.locator('[data-row="checked"]'))
      .first();
    const left = await outline.evaluate((el) => (el as HTMLElement).style.left);
    expect(Number(/calc\(([\d.]+)%/.exec(left)?.[1])).toBeGreaterThan(50);
  });
});
