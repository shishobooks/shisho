import path from "node:path";

import { expect, getApiBaseURL, request, test } from "./fixtures";
import { clearPlugins, seedPlugin } from "./plugin-helpers";

const username = "uploadidentify";
const password = "password123";

// The fixture enricher proposes "Fixture Title" for any EPUB, so an uploaded
// Book left on Identify shows that match on the review step, and adding it
// applies it.
test.describe("Identifying uploaded books", () => {
  let libraryId: number;
  let bookFile: string;

  test.beforeAll(async ({ browser }) => {
    const api = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await clearPlugins(api);
    await api.delete("/api/test/ereader");
    await api.delete("/api/test/users");
    await api.post("/api/test/users", { data: { username, password } });
    await api.post("/api/auth/login", { data: { username, password } });
    await seedPlugin(api, { scope: "test", id: "fixture" });

    const folder = async (title: string) => {
      const resp = await api.post("/api/test/media-folder", {
        data: { books: [{ title, fileType: "epub" }] },
      });
      expect(resp.status()).toBe(201);
      return (await resp.json()).path as string;
    };
    const shelf = await folder("Already Identified");
    bookFile = path.join(
      await folder("Needs Identifying"),
      "Needs Identifying.epub",
    );

    const created = await api.post("/api/libraries", {
      data: {
        name: "Identify Uploads Library",
        cover_aspect_ratio: "book",
        library_paths: [shelf],
      },
    });
    expect(created.ok()).toBe(true);
    libraryId = (await created.json()).id;
    await api.dispose();
  });

  test.afterAll(async ({ browser }) => {
    const api = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await api.post("/api/auth/login", { data: { username, password } });
    const current = await api.get("/api/uploads/current");
    if (current.status() === 200) {
      const { id, revision } = await current.json();
      await api.delete("/api/uploads/current", {
        data: { upload_id: id, revision },
      });
    }
    await api.delete(`/api/libraries/${libraryId}`);
    await clearPlugins(api);
    await api.delete("/api/test/ereader");
    await api.delete("/api/test/users");
    await api.dispose();
  });

  test("ends with the Book filled in from the accepted match", async ({
    page,
  }) => {
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByLabel("Username").fill(username);
    await page.getByLabel("Password").fill(password);
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    await page.waitForURL(/\/libraries\//);
    await page.goto(`/upload?library=${libraryId}`, {
      waitUntil: "domcontentloaded",
    });
    await page.getByLabel("Files to upload").setInputFiles(bookFile);

    // Identify is where a first Upload starts.
    await expect(
      page.getByRole("combobox", { name: "Metadata for Needs Identifying" }),
    ).toHaveText(/Identify/);
    await page.getByRole("button", { name: "Review metadata" }).click();

    // Nothing is added until the review ends.
    await expect(
      page.getByRole("heading", { name: "Review the metadata" }),
    ).toBeVisible();
    // The Book as its match would add it.
    await expect(
      page.getByRole("heading", { name: "Fixture Title", exact: true }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Add 1 book", exact: true }).click();

    await expect(
      page.getByRole("heading", { name: "Upload complete" }),
    ).toBeVisible();
    await expect(page.getByText("Identified", { exact: true })).toBeVisible();
    await page
      .getByRole("link", { name: "Fixture Title", exact: true })
      .click();
    await expect(page).toHaveURL(
      new RegExp(`/libraries/${libraryId}/books/\\d+$`),
    );
    await expect(
      page.getByRole("heading", { name: "Fixture Title", exact: true }),
    ).toBeVisible();
  });
});
