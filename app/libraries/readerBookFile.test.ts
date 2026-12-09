import { afterEach, describe, expect, it, vi } from "vitest";

import { localFile } from "../../mobile/ios/Shisho/Reader/ReaderWeb/bookfile.js";

// The Shisho app's reader reads the book a part at a time from the app,
// with a Range header each, as the web reader reads one from the server.
const SIZE = 3 * 1024 * 1024 + 123;
const book = Uint8Array.from(
  { length: SIZE },
  (_, i) => (i * 31 + (i >> 8)) & 0xff,
);

// The app's answer to each Range request, holding each answer until the
// test lets them go, so it can see how many are asked at once.
const serve = () => {
  const ranges: [number, number][] = [];
  const held: (() => void)[] = [];
  let release = false;
  vi.stubGlobal(
    "fetch",
    (_url: string, init: { headers: { Range: string } }) => {
      const [, from, to] = /bytes=(\d+)-(\d+)/
        .exec(init.headers.Range)!
        .map(Number);
      ranges.push([from, to]);
      const answer = {
        status: 206,
        arrayBuffer: async () =>
          book.slice(from, Math.min(to + 1, SIZE)).buffer,
      };
      if (release) return Promise.resolve(answer);
      return new Promise((resolve) => held.push(() => resolve(answer)));
    },
  );
  return {
    ranges,
    inFlight: () => held.length,
    releaseAll: () => {
      release = true;
      held.splice(0).forEach((go) => go());
    },
  };
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("localFile", () => {
  it("reads the bytes asked for", async () => {
    const app = serve();
    app.releaseAll();
    const file = localFile("/book", SIZE);
    for (const [offset, length] of [
      [0, 30],
      [100_000, 4],
      [262_140, 10],
      [5_000, 1024 * 1024],
      [SIZE - 1_500_000, 1_500_000],
      [SIZE - 3, 3],
    ]) {
      expect(await file.read(offset, length)).toEqual(
        book.slice(offset, offset + length),
      );
    }
  });

  // Android's WebView hands the app's answer to the page a few kilobytes at
  // a time, so one request for a photo is slow, while several run side by
  // side: a large read asks for its parts at once.
  it("asks for a large read's parts at once", async () => {
    const app = serve();
    const file = localFile("/book", SIZE);
    const read = file.read(1000, 1024 * 1024);
    await new Promise((r) => setTimeout(r, 0));
    expect(app.inFlight()).toBeGreaterThanOrEqual(4);
    app.releaseAll();
    expect(await read).toEqual(book.slice(1000, 1000 + 1024 * 1024));
  });

  // foliate's MOBI reader reads a few bytes of every record as it opens.
  it("reads small parts from a block kept for the next", async () => {
    const app = serve();
    app.releaseAll();
    const file = localFile("/book", SIZE);
    await file.read(10, 4);
    await file.read(2000, 4);
    await file.read(9000, 8);
    expect(app.ranges).toHaveLength(1);
  });

  it("fails on a part cut short", async () => {
    vi.stubGlobal("fetch", async () => ({
      status: 206,
      arrayBuffer: async () => new ArrayBuffer(10),
    }));
    await expect(
      localFile("/book", SIZE).read(300_000, 20_000),
    ).rejects.toThrow("10 of 20000 bytes");
  });
});
