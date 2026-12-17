/**
 * E2E test for an audiobook File of several Tracks in the web player:
 * playing across the boundary between two Tracks, and finding the place
 * again after a reload.
 *
 * The seeded audiobook has two silent MP3 Tracks of about 4 seconds, in
 * disc folders, written by the test API without ffmpeg.
 *
 * Running:
 *   pnpm e2e:chromium e2e/audiobook-tracks.spec.ts
 */

import { expect, getApiBaseURL, request, test } from "./fixtures";

const USERNAME = "tracks";
const PASSWORD = "password123";
const TRACK_SECONDS = 4;

let libraryId: number;
let bookId: number;
let fileId: number;

test.describe("Audiobook Tracks", () => {
  // Firefox fails any audio it plays with no sound device to play it on
  // (MEDIA_ERR_DECODE, "OnMediaSinkAudioError"), and Linux runners have
  // none. Chromium plays without one.
  test.skip(
    ({ browserName }) =>
      browserName === "firefox" && process.platform === "linux",
    "Firefox can't play audio without a sound device",
  );

  test.beforeAll(async ({ browser }) => {
    const apiContext = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await apiContext.delete("/api/test/users");
    await apiContext.post("/api/test/users", {
      data: { username: USERNAME, password: PASSWORD },
    });
    const library = (await (
      await apiContext.post("/api/test/libraries", {
        data: { name: "Tracks Test Library" },
      })
    ).json()) as { id: number };
    libraryId = library.id;
    const book = (await (
      await apiContext.post("/api/test/audiobooks", {
        data: {
          libraryId,
          title: "Two Disc Audiobook",
          tracks: [
            { title: "Disc One", seconds: TRACK_SECONDS },
            { title: "Disc Two", seconds: TRACK_SECONDS },
          ],
        },
      })
    ).json()) as { id: number; fileId: number };
    bookId = book.id;
    fileId = book.fileId;
    await apiContext.dispose();
  });

  test.afterAll(async ({ browser }) => {
    const apiContext = await request.newContext({
      baseURL: getApiBaseURL(browser.browserType().name()),
    });
    await apiContext.delete("/api/test/users");
    await apiContext.delete("/api/test/ereader");
    await apiContext.dispose();
  });

  test("plays from one Track into the next and keeps the place through a reload", async ({
    page,
  }) => {
    // It plays real audio in real time, and its own waits below add up to
    // more than the default test timeout, which would cut one short.
    test.setTimeout(90_000);
    await page.goto("/login", { waitUntil: "domcontentloaded" });
    await page.getByLabel("Username").fill(USERNAME);
    await page.getByLabel("Password").fill(PASSWORD);
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.waitForURL(/\/admin\/libraries|\/libraries\//);

    const playerUrl = `/libraries/${libraryId}/books/${bookId}/files/${fileId}/read`;
    await page.goto(playerUrl, { waitUntil: "domcontentloaded" });

    const seek = page.getByRole("slider", { name: "Seek" });
    // The seek bar spans the whole File, both Tracks.
    await expect
      .poll(async () => Number(await seek.getAttribute("aria-valuemax")))
      .toBeGreaterThan(TRACK_SECONDS * 2 - 0.5);

    // The player starts by itself once it can, which on a fast runner comes
    // before the seek below and races the rest of the test. A press calls
    // that off for good, but the start can also flip the button between
    // reading it and pressing it, so it's pressed until nothing plays.
    const play = page.getByRole("button", { name: "Play", exact: true });
    const pause = page.getByRole("button", { name: "Pause", exact: true });
    const toggle = page.getByRole("button", { name: /^(Play|Pause)$/ });
    await expect(async () => {
      await toggle.click();
      expect(
        await page.evaluate(() =>
          [...document.querySelectorAll("audio")].every((a) => a.paused),
        ),
      ).toBe(true);
      await expect(play).toBeVisible({ timeout: 2_000 });
    }).toPass({ timeout: 20_000 });

    // Two seconds before the end of the first Track, from the start.
    await seek.focus();
    await seek.press("Home");
    for (let i = 0; i < TRACK_SECONDS - 2; i++) await seek.press("ArrowRight");
    await expect
      .poll(async () => Number(await seek.getAttribute("aria-valuenow")))
      .toBeGreaterThanOrEqual(TRACK_SECONDS - 2);
    expect(Number(await seek.getAttribute("aria-valuenow"))).toBeLessThan(
      TRACK_SECONDS - 1,
    );

    // Every Track's src that plays, in order: each Track plays in its own
    // element, so a src is a Track. A primed idle element is paused at
    // once, so it never counts.
    await page.evaluate(() => {
      const played: string[] = [];
      (window as unknown as { played: string[] }).played = played;
      document.addEventListener(
        "timeupdate",
        (e) => {
          const audio = e.target as HTMLAudioElement;
          if (audio.paused || played.at(-1) === audio.src) return;
          played.push(audio.src);
        },
        true,
      );
    });
    const playedSrcs = () =>
      page.evaluate(() => (window as unknown as { played: string[] }).played);

    await play.click();

    // Playback carries on past the boundary, in the other Track.
    await expect
      .poll(async () => Number(await seek.getAttribute("aria-valuenow")), {
        timeout: 15_000,
      })
      .toBeGreaterThan(TRACK_SECONDS + 0.5);
    const played = await playedSrcs();
    expect(played.length).toBeGreaterThanOrEqual(2);
    for (const src of played) expect(src).toContain("/tracks/");
    expect(played[1]).not.toBe(played[0]);

    const saved = page.waitForResponse(
      (resp) =>
        resp.url().endsWith(`/api/reading/files/${fileId}/position`) &&
        resp.request().method() !== "GET",
    );
    await pause.click();
    expect((await saved).ok()).toBe(true);
    const pausedAt = Number(await seek.getAttribute("aria-valuenow"));
    expect(pausedAt).toBeGreaterThan(TRACK_SECONDS);

    // The place is saved in File-wide seconds and comes back in the second
    // Track.
    await page.reload({ waitUntil: "domcontentloaded" });
    await expect
      .poll(async () => Number(await seek.getAttribute("aria-valuenow")))
      .toBeGreaterThan(TRACK_SECONDS);
    expect(
      Math.abs(Number(await seek.getAttribute("aria-valuenow")) - pausedAt),
    ).toBeLessThan(1.5);
  });
});
