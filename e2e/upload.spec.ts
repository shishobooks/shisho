import fs from "node:fs";
import path from "node:path";

import { expect, getApiBaseURL, request, test } from "./fixtures";
import { clearPlugins, seedPlugin } from "./plugin-helpers";

const username = "uploadadmin";
const password = "password123";

// The fixture enricher proposes "Fixture Title" for any EPUB, so the
// uploaded Book, left on Identify, shows that match on the review step, and
// adding it applies it.
test.describe("Uploading books", () => {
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
    const shelf = await folder("Already Shelved");
    bookFile = path.join(await folder("Carried Over"), "Carried Over.epub");

    const created = await api.post("/api/libraries", {
      data: {
        name: "Uploads Library",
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

  test("identifies a dropped book after a reload partway through its transfer", async ({
    page,
  }) => {
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByLabel("Username").fill(username);
    await page.getByLabel("Password").fill(password);
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    await page.waitForURL(/\/libraries\//);
    await page.goto(`/libraries/${libraryId}`, {
      waitUntil: "domcontentloaded",
    });
    await expect(
      page.getByRole("link", { name: "Add books", exact: true }).first(),
    ).toBeVisible();

    // Hold the file's bytes, as a slow connection would, so the page is
    // reloaded while it's on its way.
    const sending = new Promise<void>((resolve) => {
      void page.route("**/api/uploads/transfers/**", (route) => {
        if (route.request().method() !== "PATCH") return route.continue();
        // Never answered: the reload drops it.
        resolve();
      });
    });
    // Dropped anywhere on the library page, as the file on disk chosen
    // again below, so with its modified time.
    const dropped = await page.evaluateHandle(
      ({ name, bytes, lastModified }) => {
        const data = new DataTransfer();
        data.items.add(
          new File([new Uint8Array(bytes)], name, { lastModified }),
        );
        return data;
      },
      {
        name: path.basename(bookFile),
        bytes: [...fs.readFileSync(bookFile)],
        lastModified: fs.statSync(bookFile).mtimeMs,
      },
    );
    const main = page.locator("main");
    await main.dispatchEvent("dragenter", { dataTransfer: dropped });
    await main.dispatchEvent("dragover", { dataTransfer: dropped });
    await main.dispatchEvent("drop", { dataTransfer: dropped });
    await expect(page).toHaveURL(`/upload?library=${libraryId}`);
    await sending;
    // Leaving while the file is on its way asks first.
    const asked = new Promise<string>((resolve) => {
      page.once("dialog", (dialog) => {
        resolve(dialog.type());
        void dialog.accept();
      });
    });
    await page.reload({ waitUntil: "domcontentloaded" });
    expect(await asked).toBe("beforeunload");
    await page.unrouteAll({ behavior: "ignoreErrors" });

    await expect(
      page.getByText("Choose this file again to continue sending it."),
    ).toBeVisible();
    await page.getByLabel("Files to upload").setInputFiles(bookFile);

    await expect(
      page.getByRole("combobox", { name: "Library for Carried Over" }),
    ).toHaveText(/Uploads Library/);
    // Identify is where a first Upload starts.
    await expect(
      page.getByRole("combobox", { name: "Metadata for Carried Over" }),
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

    // Done ends the Upload and goes back to the library it started from.
    await page.goBack();
    await page.getByRole("button", { name: "Done", exact: true }).waitFor();
    // Notes whether the start of a new Upload shows on the way out.
    await page.evaluate(() => {
      const w = window as Window & { sawStart?: boolean };
      w.sawStart = false;
      new MutationObserver(() => {
        if (document.body.textContent?.includes("Drop books or folders here")) {
          w.sawStart = true;
        }
      }).observe(document.body, { childList: true, subtree: true });
    });
    await page.getByRole("button", { name: "Done", exact: true }).click();
    await expect(page).toHaveURL(`/libraries/${libraryId}`);
    expect(
      await page.evaluate(
        () => (window as Window & { sawStart?: boolean }).sawStart,
      ),
    ).toBe(false);
  });
});
