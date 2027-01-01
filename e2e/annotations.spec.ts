/**
 * E2E tests for Bookmarks and Highlights in the web ebook reader. foliate
 * renders the book inside closed shadow roots, so the tests select and tap
 * text through the frame foliate creates, and check what was saved through
 * the API.
 *
 * Running:
 *   pnpm e2e:chromium e2e/annotations.spec.ts
 */

import type { Frame, Page } from "@playwright/test";

import { expect, getApiBaseURL, request, test } from "./fixtures";

const USERNAME = "annotator";
const PASSWORD = "password123";

let libraryId: number;
let highlightBookId: number;
let bookmarkBookId: number;

interface Listed {
  annotations: Array<{
    id: number;
    kind: string;
    color: string | null;
    note: string | null;
    text: string | null;
    cfi: string | null;
  }>;
}

async function login(page: Page) {
  await page.goto("/login", { waitUntil: "domcontentloaded" });
  await page.getByLabel("Username").fill(USERNAME);
  await page.getByLabel("Password").fill(PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.waitForURL(/\/admin\/libraries|\/libraries\//);
  await page.evaluate(
    ([key, value]) => localStorage.setItem(key, value),
    ["shisho-reader-settings", JSON.stringify({ layout: "paginated" })],
  );
}

// Opens the book's reader and returns its File's id.
async function openReader(page: Page, bookId: number) {
  await page.goto(`/libraries/${libraryId}/books/${bookId}`, {
    waitUntil: "domcontentloaded",
  });
  await page.getByRole("link", { name: "Read", exact: true }).click();
  await page.waitForURL(/\/files\/\d+\/read/);
  return Number(/\/files\/(\d+)\/read/.exec(page.url())![1]);
}

// The frame showing text, once foliate has laid it out.
async function bookFrame(page: Page, text: string): Promise<Frame> {
  let found: Frame | undefined;
  await expect
    .poll(
      async () => {
        for (const frame of page.frames()) {
          const body = await frame
            .locator("body")
            .textContent({ timeout: 1000 })
            .catch(() => null);
          if (body?.includes(text)) {
            found = frame;
            return true;
          }
        }
        return false;
      },
      { timeout: 20_000 },
    )
    .toBe(true);
  return found!;
}

async function listed(page: Page, fileId: number) {
  const resp = await page.request.get(
    `/api/reading/files/${fileId}/annotations`,
  );
  expect(resp.ok()).toBe(true);
  return ((await resp.json()) as Listed).annotations;
}

test.describe("Bookmarks and Highlights", () => {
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
      data: { name: "Annotations Library" },
    });
    libraryId = ((await libraryResp.json()) as { id: number }).id;
    const seed = async (title: string) => {
      const resp = await apiContext.post("/api/test/books", {
        data: { libraryId, title, fileType: "epub", withFileOnDisk: true },
      });
      expect(resp.ok()).toBe(true);
      return ((await resp.json()) as { id: number }).id;
    };
    highlightBookId = await seed("Highlight Book");
    bookmarkBookId = await seed("Bookmark Book");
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

  test("makes, edits, and deletes a Highlight", async ({ page }) => {
    await login(page);
    const fileId = await openReader(page, highlightBookId);
    const frame = await bookFrame(page, "Fixed size.");

    // Selecting text shows the toolbar; a color highlights it at once.
    await frame.evaluate(() => {
      const p = document.querySelector("p.fixed")!;
      const range = document.createRange();
      range.selectNodeContents(p);
      const selection = document.getSelection()!;
      selection.removeAllRanges();
      selection.addRange(range);
    });
    const toolbar = page.getByRole("dialog", { name: "Selected text" });
    await expect(toolbar.getByRole("button", { name: "Note" })).toBeVisible();
    await toolbar.getByRole("button", { name: "Highlight pink" }).click();
    await expect
      .poll(async () =>
        (await listed(page, fileId)).map((a) => [a.kind, a.color, a.text]),
      )
      .toEqual([["highlight", "pink", "Fixed size."]]);

    // Tapping it opens it, to change its color and note. The paragraph is
    // wider than its text, so the tap is on the text.
    await frame.locator("p.fixed").click({ position: { x: 8, y: 6 } });
    const popover = page.getByRole("dialog", { name: "Highlight" });
    await popover.getByRole("button", { name: "Highlight blue" }).click();
    await expect
      .poll(async () => (await listed(page, fileId))[0]?.color)
      .toBe("blue");
    await popover.getByRole("button", { name: "Add note" }).click();
    const dialog = page.getByRole("dialog", { name: "Highlight Note" });
    await dialog.getByLabel("Note").fill("Smaller than the rest.");
    await dialog.getByRole("button", { name: "Save" }).click();
    await expect(dialog).toBeHidden();
    await expect
      .poll(async () => (await listed(page, fileId))[0]?.note)
      .toBe("Smaller than the rest.");

    // A bigger font lays the text out again, and the Highlight is drawn
    // over it there: a tap on the text still opens it.
    await page.getByRole("button", { name: "Settings" }).click();
    await page.getByRole("switch", { name: "Force font size" }).click();
    for (let i = 0; i < 4; i++) {
      await page.getByRole("button", { name: "Increase font size" }).click();
    }
    await expect
      .poll(() =>
        frame.evaluate(
          () => getComputedStyle(document.querySelector("p.fixed")!).fontSize,
        ),
      )
      .toBe("18px");
    await page.keyboard.press("Escape");
    await frame.locator("p.fixed").click({ position: { x: 8, y: 8 } });
    await expect(
      popover.getByRole("button", { name: "Edit note" }),
    ).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(popover).toBeHidden();

    // It's listed beside the table of contents, with its note.
    await page
      .getByRole("button", { name: "Bookmarks and highlights" })
      .click();
    const sheet = page.getByRole("dialog", {
      name: "Bookmarks and Highlights",
    });
    await expect(sheet.getByText("Smaller than the rest.")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(sheet).toBeHidden();

    // And it's deleted from where it's drawn.
    await frame.locator("p.fixed").click({ position: { x: 8, y: 6 } });
    await popover.getByRole("button", { name: "Delete highlight" }).click();
    await expect.poll(async () => (await listed(page, fileId)).length).toBe(0);
  });

  test("makes and removes a Bookmark", async ({ page }) => {
    await login(page);
    const fileId = await openReader(page, bookmarkBookId);
    await bookFrame(page, "Test chapter.");

    await page.getByRole("button", { name: "Add bookmark" }).click();
    await expect(
      page.getByRole("button", { name: "Remove bookmark" }),
    ).toBeVisible();
    await expect
      .poll(async () => (await listed(page, fileId)).map((a) => a.kind))
      .toEqual(["bookmark"]);

    // It's still there when the book opens again.
    await page.reload({ waitUntil: "domcontentloaded" });
    await bookFrame(page, "Test chapter.");
    const remove = page.getByRole("button", { name: "Remove bookmark" });
    await expect(remove).toBeVisible();

    await remove.click();
    await expect(
      page.getByRole("button", { name: "Add bookmark" }),
    ).toBeVisible();
    await expect.poll(async () => (await listed(page, fileId)).length).toBe(0);
  });
});
