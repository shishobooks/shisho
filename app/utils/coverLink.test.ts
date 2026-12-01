import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  BROWSER_FETCH_TIMEOUT_MS,
  fetchCoverInBrowser,
  MAX_COVER_LINK_BYTES,
} from "./coverLink";

const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0]);
const jpeg = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0, 0x10]);
const webp = new Uint8Array([
  0x52, 0x49, 0x46, 0x46, 0, 0, 0, 0, 0x57, 0x45, 0x42, 0x50, 0x56, 0x50,
]);
const link = "https://images.example.com/cover.jpg";

describe("fetchCoverInBrowser", () => {
  let fetchSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    fetchSpy = vi.spyOn(globalThis, "fetch");
  });

  afterEach(() => {
    fetchSpy.mockRestore();
  });

  it.each([
    ["PNG", png],
    ["JPEG", jpeg],
    ["WebP", webp],
  ])(
    "returns a %s as a file, whatever the host labels it",
    async (_, bytes) => {
      fetchSpy.mockResolvedValue(
        new Response(bytes, {
          headers: { "content-type": "application/octet-stream" },
        }),
      );

      const file = await fetchCoverInBrowser(link);

      expect(file).toBeInstanceOf(File);
      expect(new Uint8Array(await file!.arrayBuffer())).toEqual(bytes);
    },
  );

  // The link is fetched like an image on another site: no Shisho cookies
  // and no referrer naming this server.
  it("sends no credentials or referrer", async () => {
    fetchSpy.mockResolvedValue(new Response(png));

    await fetchCoverInBrowser(link);

    expect(fetchSpy).toHaveBeenCalledWith(
      link,
      expect.objectContaining({
        // Not the HTTP cache: a copy cached from a signed-in load of the
        // same URL would answer a request that sends no cookies.
        cache: "no-store",
        credentials: "omit",
        mode: "cors",
        referrerPolicy: "no-referrer",
      }),
    );
  });

  // A dead host gets a short wait, since the server tries after.
  // vitest.setup.ts runs every test on a fake clock.
  it("gives up after 8 seconds", async () => {
    fetchSpy.mockImplementation(
      (_input: RequestInfo | URL, init?: RequestInit) =>
        new Promise((_resolve, reject) => {
          init?.signal?.addEventListener("abort", () =>
            reject(new DOMException("aborted", "AbortError")),
          );
        }),
    );

    let settled = false;
    const result = fetchCoverInBrowser(link).finally(() => (settled = true));
    await vi.advanceTimersByTimeAsync(BROWSER_FETCH_TIMEOUT_MS - 1);
    expect(settled).toBe(false);

    await vi.advanceTimersByTimeAsync(1);
    expect(await result).toBeNull();
    expect(BROWSER_FETCH_TIMEOUT_MS).toBe(8_000);
  });

  // A body with no Content-Length (or a compressed one that understates
  // its size) is read in pieces and dropped once it passes the limit,
  // rather than buffered whole first.
  it("stops reading a body that passes the size limit", async () => {
    const chunk = new Uint8Array(1024 * 1024);
    chunk.set(png);
    let pulls = 0;
    let cancelled = false;
    const body = new ReadableStream<Uint8Array>({
      pull(controller) {
        pulls++;
        if (pulls > 64) controller.close();
        else controller.enqueue(chunk.slice());
      },
      cancel() {
        cancelled = true;
      },
    });
    fetchSpy.mockResolvedValue(new Response(body));

    expect(await fetchCoverInBrowser(link)).toBeNull();
    expect(pulls).toBeLessThanOrEqual(12);
    expect(cancelled).toBe(true);
  });

  // Each of these leaves the server to try: it reports why it failed,
  // where the browser can't tell a CORS block from a dead host.
  it("returns null when the browser can't read the image", async () => {
    fetchSpy.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    expect(await fetchCoverInBrowser(link)).toBeNull();

    fetchSpy.mockResolvedValueOnce(new Response(png, { status: 404 }));
    expect(await fetchCoverInBrowser(link)).toBeNull();

    fetchSpy.mockResolvedValueOnce(new Response("<html>a page</html>"));
    expect(await fetchCoverInBrowser(link)).toBeNull();

    fetchSpy.mockResolvedValueOnce(new Response(new Uint8Array()));
    expect(await fetchCoverInBrowser(link)).toBeNull();

    const tooBig = new Uint8Array(MAX_COVER_LINK_BYTES + 1);
    tooBig.set(png);
    fetchSpy.mockResolvedValueOnce(new Response(tooBig));
    expect(await fetchCoverInBrowser(link)).toBeNull();
  });
});
