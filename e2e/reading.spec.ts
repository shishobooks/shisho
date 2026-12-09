/**
 * E2E test for reading tracking: marking a book read from its page, rating
 * it in quarter stars, seeing its status on the library's book card, and
 * sorting the library by Reading Status.
 *
 * Running:
 *   pnpm e2e:chromium e2e/reading.spec.ts   # Chromium only
 *   mise test:e2e -- reading                 # Both browsers
 */

import { expect, getApiBaseURL, request, test } from "./fixtures";

const USERNAME = "readingtest";
const PASSWORD = "password123";
// Reading Stats sums everything a user has read, so its test reads as a
// user of its own.
const STATS_USERNAME = "statstest";
// The Reference test checks the Currently Reading page empties, so it reads
// as a user of its own too.
const REFERENCE_USERNAME = "referencetest";

let libraryId: number;
let bookId: number;
let underwayBookId: number;
let statsBookId: number;
let referenceBookId: number;

test.describe("Reading", () => {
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
        data: { name: "Reading Test Library" },
      })
    ).json()) as { id: number };
    libraryId = library.id;
    const book = (await (
      await apiContext.post("/api/test/books", {
        data: { libraryId, title: "Tracked Book", fileType: "epub" },
      })
    ).json()) as { id: number };
    bookId = book.id;
    const underway = (await (
      await apiContext.post("/api/test/books", {
        data: { libraryId, title: "Underway Book", fileType: "epub" },
      })
    ).json()) as { id: number };
    underwayBookId = underway.id;
    await apiContext.post("/api/test/users", {
      data: { username: STATS_USERNAME, password: PASSWORD },
    });
    await apiContext.post("/api/test/users", {
      data: { username: REFERENCE_USERNAME, password: PASSWORD },
    });
    const statsBook = (await (
      await apiContext.post("/api/test/books", {
        data: { libraryId, title: "Counted Book", fileType: "epub" },
      })
    ).json()) as { id: number };
    statsBookId = statsBook.id;
    const referenceBook = (await (
      await apiContext.post("/api/test/books", {
        data: { libraryId, title: "Cookbook", fileType: "epub" },
      })
    ).json()) as { id: number };
    referenceBookId = referenceBook.id;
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

  test("counts a finished book on Reading Stats until its Read-through is deleted", async ({
    page,
  }) => {
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByLabel("Username").fill(STATS_USERNAME);
    await page.getByLabel("Password").fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.waitForURL(/\/admin\/libraries|\/libraries\//);

    await page.goto(`/libraries/${libraryId}/books/${statsBookId}`, {
      waitUntil: "domcontentloaded",
    });
    await page
      .getByRole("button", { name: "Reading status: Track reading" })
      .click();
    await page.getByRole("menuitem", { name: "Mark as read" }).click();
    await expect(
      page.getByRole("button", { name: "Reading status: Read" }),
    ).toBeVisible();

    await page.goto("/reading-stats", { waitUntil: "domcontentloaded" });
    await expect(
      page
        .getByRole("group", { name: "Books finished" })
        .getByText("1", { exact: true }),
    ).toBeVisible();
    await expect(
      page
        .getByRole("list", { name: "Books finished" })
        .getByRole("link", { name: "Counted Book" }),
    ).toBeVisible();

    await page.getByRole("link", { name: "Manage reading history" }).click();
    await page.waitForURL(/\/reading-history\?year=\d{4}$/);
    await page
      .getByRole("button", { name: "Actions for Counted Book" })
      .click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Delete", exact: true })
      .click();
    await expect(
      page.getByRole("heading", { name: "No matching Read-throughs" }),
    ).toBeVisible();

    await page.goBack({ waitUntil: "domcontentloaded" });
    await expect(
      page.getByRole("heading", { name: /^No reading in \d{4} yet$/ }),
    ).toBeVisible();
    await expect(
      page.getByRole("group", { name: "Books finished" }),
    ).not.toBeVisible();
  });

  test("marks a book read, rates it, and shows the status on its card, and sorts by it", async ({
    page,
  }) => {
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByLabel("Username").fill(USERNAME);
    await page.getByLabel("Password").fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.waitForURL(/\/admin\/libraries|\/libraries\//);

    await page.goto(`/libraries/${libraryId}/books/${bookId}`, {
      waitUntil: "domcontentloaded",
    });
    await page
      .getByRole("button", { name: "Reading status: Track reading" })
      .click();
    await page.getByRole("menuitem", { name: "Mark as read" }).click();
    await expect(
      page.getByRole("button", { name: "Reading status: Read" }),
    ).toBeVisible();
    await expect(page.getByText(/^Read once, last finished/)).toBeVisible();

    // The stars span the slider evenly, so three quarters of the way across
    // is 3.75 stars.
    const slider = page.getByRole("slider", { name: "Rating" });
    const rating = page.waitForResponse(
      (response) =>
        response.url().endsWith(`/api/reading/books/${bookId}/rating`) &&
        response.ok(),
    );
    const box = await page.getByTestId("star-rating").boundingBox();
    if (!box) throw new Error("rating slider has no box");
    await page.mouse.click(box.x + box.width * 0.75, box.y + box.height / 2);
    await rating;
    await expect(slider).toHaveAttribute("aria-valuetext", "3.75 stars");

    await page.reload({ waitUntil: "domcontentloaded" });
    await expect(page.getByRole("slider", { name: "Rating" })).toHaveAttribute(
      "aria-valuetext",
      "3.75 stars",
    );

    await page.goto(`/libraries/${libraryId}`, {
      waitUntil: "domcontentloaded",
    });
    const card = page.getByRole("link").filter({ hasText: "Tracked Book" });
    await expect(
      card.getByRole("img", { name: "Read", exact: true }),
    ).toBeVisible();
    await expect(card.getByLabel("Rated 3.75 stars")).toBeVisible();

    await page.goto(`/libraries/${libraryId}/books/${underwayBookId}`, {
      waitUntil: "domcontentloaded",
    });
    await page
      .getByRole("button", { name: "Reading status: Track reading" })
      .click();
    await page.getByRole("menuitem", { name: "Start reading" }).click();
    await expect(
      page.getByRole("button", { name: "Reading status: Currently Reading" }),
    ).toBeVisible();

    // The Currently Reading page lists only that book.
    await page.goto(`/libraries/${libraryId}/currently-reading`, {
      waitUntil: "domcontentloaded",
    });
    await expect(
      page.getByRole("link").filter({ hasText: "Underway Book" }),
    ).toBeVisible();
    await expect(page.getByText("Tracked Book")).not.toBeVisible();

    // Currently Reading comes before Read ascending, and after it
    // descending.
    const cardTitles = page
      .getByRole("link")
      .filter({ hasText: /(Tracked|Underway) Book/ });
    await page.goto(`/libraries/${libraryId}?sort=reading_status:asc`, {
      waitUntil: "domcontentloaded",
    });
    await expect(cardTitles.first()).toContainText("Underway Book");
    await expect(cardTitles.last()).toContainText("Tracked Book");
    await page.goto(`/libraries/${libraryId}?sort=reading_status:desc`, {
      waitUntil: "domcontentloaded",
    });
    await expect(cardTitles.first()).toContainText("Tracked Book");
    await expect(cardTitles.last()).toContainText("Underway Book");
  });

  test("marks a book being read as Reference, which leaves Currently Reading", async ({
    page,
  }) => {
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByLabel("Username").fill(REFERENCE_USERNAME);
    await page.getByLabel("Password").fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.waitForURL(/\/admin\/libraries|\/libraries\//);

    await page.goto(`/libraries/${libraryId}/books/${referenceBookId}`, {
      waitUntil: "domcontentloaded",
    });
    await page
      .getByRole("button", { name: "Reading status: Track reading" })
      .click();
    await page.getByRole("menuitem", { name: "Start reading" }).click();
    await page
      .getByRole("button", { name: "Reading status: Currently Reading" })
      .click();
    await page.getByRole("menuitem", { name: "Mark as Reference" }).click();
    const dialog = page.getByRole("dialog", { name: "Mark as Reference?" });
    await expect(dialog).toContainText("deleted from your reading history");
    await dialog.getByRole("button", { name: "Mark as Reference" }).click();
    await expect(
      page.getByRole("button", { name: "Reading status: Reference" }),
    ).toBeVisible();

    await page.goto(`/libraries/${libraryId}/currently-reading`, {
      waitUntil: "domcontentloaded",
    });
    await expect(
      page.getByRole("heading", { name: "Nothing in progress" }),
    ).toBeVisible();
    await expect(page.getByText("Cookbook")).not.toBeVisible();

    await page.goto(`/libraries/${libraryId}`, {
      waitUntil: "domcontentloaded",
    });
    const card = page.getByRole("link").filter({ hasText: "Cookbook" });
    await expect(
      card.getByRole("img", { name: "Reference", exact: true }),
    ).toBeVisible();
  });
});
