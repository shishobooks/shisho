/**
 * E2E test for History Import: uploading a Goodreads export, deciding each
 * group of the review, applying it, and finding what it brought in on
 * Reading History, To Read, Lists, and Getting Started's import step; and
 * uploading Audible's listening history, answering how a book stopped
 * partway ended, and finding its listening on the Reading Stats calendar.
 *
 * Running:
 *   pnpm e2e:chromium e2e/history-import.spec.ts
 */

import { expect, getApiBaseURL, request, test } from "./fixtures";

const USERNAME = "importtest";
const PASSWORD = "password123";

const HEADER =
  "Book Id,Title,Author,Author l-f,Additional Authors,ISBN,ISBN13,My Rating,Average Rating,Publisher,Binding,Number of Pages,Year Published,Original Publication Year,Date Read,Date Added,Bookshelves,Bookshelves with positions,Exclusive Shelf,My Review,Spoiler,Private Notes,Read Count,Owned Copies";

// One book matches by title and author, one matches two Books, and one
// matches nothing, so the review has three groups to decide. One read book
// is on a custom shelf, and one book is on the to-read shelf.
const EXPORT = [
  HEADER,
  `1,Glass Orchard,Mara Quill,"Quill, Mara",,"=""""","=""""",4,3.9,,Paperback,320,2019,2019,2026/03/10,2026/01/01,favorites,favorites (#1),read,,,,1,0`,
  `4,Lantern Season,Mara Quill,"Quill, Mara",,"=""""","=""""",0,3.9,,Paperback,320,2019,2019,,2026/01/01,to-read,to-read (#1),to-read,,,,0,0`,
  `2,Twin Tide,Mara Quill,"Quill, Mara",,"=""""","=""""",0,3.9,,Paperback,320,2019,2019,2026/04/02,2026/01/01,,,read,,,,1,0`,
  `3,Wintering Light,Nobody Known,"Known, Nobody",,"=""""","=""""",5,3.9,,Paperback,320,2019,2019,2026/05/20,2026/01/01,,,read,,,,1,0`,
].join("\n");

const AUDIBLE_HEADER =
  'ASIN,"App Version","Asin Owned","Audio Type","Book Length Milliseconds",Bookmark,"Delivery Type","End Date","End Position Milliseconds","Event Duration Milliseconds","Listening Mode","Local Timezone","Narration Speed","Product Name","Start Date","Start Position Milliseconds",Store';

// A stretch of listening on day, from one minute of a title minutes long
// to another, as Audible's listening history logs it.
const listened = (
  asin: string,
  product: string,
  minutes: number,
  day: string,
  from: number,
  to: number,
) =>
  [
    asin,
    "3.93.2",
    "Yes",
    "FullTitle",
    minutes * 60000,
    0,
    "Download",
    day,
    to * 60000,
    (to - from) * 60000,
    "Offline",
    "America/Chicago",
    "1.00",
    `"${product}"`,
    day,
    from * 60000,
    "Audible",
  ].join(",");

// Saltwater Hymn is finished over two days, and Northern Static, which
// Shisho doesn't have, stops partway.
const AUDIBLE_EXPORT = [
  AUDIBLE_HEADER,
  listened(
    "B0E2ESALT1",
    "Saltwater Hymn (Unabridged)",
    600,
    "2026-03-01",
    0,
    300,
  ),
  listened(
    "B0E2ESALT1",
    "Saltwater Hymn (Unabridged)",
    600,
    "2026-03-04",
    300,
    600,
  ),
  listened(
    "B0E2ENORTH",
    "Northern Static (Unabridged)",
    600,
    "2026-03-02",
    0,
    90,
  ),
].join("\n");

test.describe("History Import", () => {
  test.beforeAll(async ({ browser }) => {
    const apiContext = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await apiContext.delete("/api/test/ereader");
    await apiContext.delete("/api/test/users");
    await apiContext.post("/api/test/users", {
      data: { username: USERNAME, password: PASSWORD },
    });
    const library = (await (
      await apiContext.post("/api/test/libraries", {
        data: { name: "Import Test Library" },
      })
    ).json()) as { id: number };
    const author = (await (
      await apiContext.post("/api/test/persons", {
        data: { libraryId: library.id, name: "Mara Quill" },
      })
    ).json()) as { id: number };
    for (const [title, filepath] of [
      ["Glass Orchard", "/test/books/Glass Orchard"],
      ["Lantern Season", "/test/books/Lantern Season"],
      ["Twin Tide", "/test/books/Twin Tide (1)"],
      ["Twin Tide", "/test/books/Twin Tide (2)"],
    ]) {
      await apiContext.post("/api/test/books", {
        data: { libraryId: library.id, title, filepath, authorId: author.id },
      });
    }
    await apiContext.post("/api/test/books", {
      data: {
        libraryId: library.id,
        title: "Saltwater Hymn",
        filepath: "/test/books/Saltwater Hymn",
        fileType: "m4b",
        audiobookDurationSeconds: 600 * 60,
        authorId: author.id,
      },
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

  test("imports a Goodreads export through the review", async ({ page }) => {
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByLabel("Username").fill(USERNAME);
    await page.getByLabel("Password").fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.waitForURL(/\/admin\/libraries|\/libraries\//);

    await page.goto("/reading-history", { waitUntil: "domcontentloaded" });
    await page
      .getByRole("link", {
        name: "Import from Goodreads, StoryGraph, or Audible",
      })
      .click();
    await expect(page).toHaveURL(/\/reading-history\/import$/);

    await page.getByLabel("Export file").setInputFiles({
      name: "goodreads_library_export.csv",
      mimeType: "text/csv",
      buffer: Buffer.from(EXPORT),
    });
    await expect(
      page.getByRole("heading", { name: "Import from Goodreads" }),
    ).toBeVisible();
    await expect(
      page.getByText("4 books left to confirm or skip."),
    ).toBeVisible();
    const apply = page.getByRole("button", { name: "Apply", exact: true });
    await expect(apply).toBeDisabled();

    // The book that matched two Books needs one chosen.
    const needsChoice = page.getByRole("region", { name: /^Needs a choice/ });
    await needsChoice
      .getByRole("button", { name: "Change where Twin Tide goes" })
      .click();
    const dialog = page.getByRole("dialog", { name: "Where does this go?" });
    await dialog
      .getByRole("radiogroup", { name: "Books it matched" })
      .getByRole("radio")
      .first()
      .click();
    await dialog.getByRole("button", { name: "Save" }).click();
    await expect(dialog).toBeHidden();
    // With every book in it decided, the section folds out of the way.
    await expect(
      needsChoice.getByRole("button", { name: "Show Needs a choice" }),
    ).toBeVisible();

    // The favorites shelf becomes a List, and the to-read book joins To
    // Read.
    const shelves = page.getByRole("region", { name: "Shelves as Lists" });
    await shelves.getByRole("button", { name: "Show shelves" }).click();
    await expect(
      shelves.getByRole("checkbox", { name: /^favorites/ }),
    ).toBeChecked();
    await expect(
      page.getByRole("region", { name: "To Read", exact: true }),
    ).toContainText("Applying adds 1 book to the end of your To Read");

    await page
      .getByRole("region", { name: /^Suggested matches/ })
      .getByRole("button", { name: "Confirm all Suggested matches" })
      .click();
    await page
      .getByRole("region", { name: /^Staying unlinked/ })
      .getByRole("button", { name: "Keep all unlinked" })
      .click();
    await expect(page.getByText("Every book is decided.")).toBeVisible();
    await apply.click();

    await expect(page).toHaveURL(/\/reading-history$/);
    await expect(page.getByRole("list", { name: "Imports" })).toContainText(
      "Imported from Goodreads",
    );
    await expect(
      page.getByRole("link", { name: "Glass Orchard" }),
    ).toBeVisible();
    // The book that matched nothing is an Unlinked Read-through.
    await expect(page.getByText("Wintering Light")).toBeVisible();

    await page.goto("/to-read", { waitUntil: "domcontentloaded" });
    await expect(page.getByText("Lantern Season").first()).toBeVisible();
    await page.goto("/lists", { waitUntil: "domcontentloaded" });
    await page
      .getByRole("link", { name: /favorites/ })
      .first()
      .click();
    await expect(page.getByText("Glass Orchard").first()).toBeVisible();

    // Test users start with Getting Started off; the account menu turns it
    // on and opens it.
    await page.getByRole("button", { name: "Account menu" }).click();
    await page
      .getByRole("menuitem", { name: "Getting Started", exact: true })
      .click();
    const panel = page.getByRole("dialog", { name: "Getting Started" });
    const step = panel.getByRole("listitem").filter({
      hasText: "Import your reading history",
    });
    await expect(step).toContainText("Done");
  });

  test("imports Audible's listening history to the day it happened", async ({
    page,
  }) => {
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByLabel("Username").fill(USERNAME);
    await page.getByLabel("Password").fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.waitForURL(/\/admin\/libraries|\/libraries\//);

    await page.goto("/reading-history/import", {
      waitUntil: "domcontentloaded",
    });
    // The listening history alone, as someone whose browser unzipped the
    // download uploads it.
    await page.getByLabel("Export file").setInputFiles({
      name: "Listening History.csv",
      mimeType: "text/csv",
      buffer: Buffer.from(AUDIBLE_EXPORT),
    });
    await expect(
      page.getByRole("heading", { name: "Import from Audible" }),
    ).toBeVisible();

    // Without authors, Saltwater Hymn is only a suggested match.
    const suggested = page.getByRole("region", { name: /^Suggested matches/ });
    await expect(suggested).toContainText(
      "Finished, Mar 1, 2026 to Mar 4, 2026: 10h 0m in 2 sessions, listened to the end",
    );
    await suggested
      .getByRole("button", { name: "Confirm all Suggested matches" })
      .click();

    // Northern Static stopped partway, so it asks how it ended first.
    const unlinked = page.getByRole("region", { name: /^Staying unlinked/ });
    await expect(unlinked).toContainText("Stopped partway");
    await unlinked.getByRole("radio", { name: /Did Not Finish/ }).click();
    await expect(page.getByText("Every book is decided.")).toBeVisible();
    await page.getByRole("button", { name: "Apply", exact: true }).click();

    await expect(page).toHaveURL(/\/reading-history$/);
    await expect(page.getByRole("list", { name: "Imports" })).toContainText(
      "Imported from Audible",
    );
    await expect(page.getByRole("list", { name: "Imports" })).toContainText(
      "3 listening sessions added",
    );

    // On the calendar, the day lists its session under the day with no time
    // of day, and draws no strip for it.
    await page.goto("/reading-stats/calendar?month=2026-03&day=2026-03-04", {
      waitUntil: "domcontentloaded",
    });
    const sessions = page.getByRole("list", {
      name: "Sessions of Saltwater Hymn",
    });
    await expect(sessions).toHaveText("5h 0m · 50% to 100% · Audible");
    await expect(page.locator("[data-timeline]")).toHaveCount(0);
  });
});
