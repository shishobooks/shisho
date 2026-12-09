import { deflateRawSync } from "node:zlib";

import { afterEach, describe, expect, it, vi } from "vitest";

import {
  deflatedBytes,
  inflated,
  localFile,
} from "../../mobile/ios/Shisho/Reader/ReaderWeb/bookfile.js";

// The Shisho app's reader reads the book a part at a time from the app,
// as the web reader reads one from the server. The part goes in the URL,
// not a Range header: Android's WebView applies a request's Range header to
// the app's answer itself, which would cut the part again.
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
    (url: string, init?: { headers?: Record<string, string> }) => {
      expect(init?.headers?.Range).toBeUndefined();
      const [, from, to] = /[?&]bytes=(\d+)-(\d+)$/.exec(url)!.map(Number);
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

// A photo is read and inflated in a worker (inflater.js) rather than by
// zip.js on the page: the worker finds the entry's bytes from its local
// header, whose name and extra field can differ in length from the
// central directory's.
describe("deflatedBytes", () => {
  const photo = Uint8Array.from({ length: 50_000 }, (_, i) => (i * 7) & 0xff);
  const deflated = new Uint8Array(deflateRawSync(photo));
  const name = new TextEncoder().encode("OEBPS/images/photo.jpg");
  const extra = new Uint8Array(9);
  const OFFSET = 1234;
  const zip = new Uint8Array(
    OFFSET + 30 + name.length + extra.length + deflated.length + 100,
  );
  const header = new DataView(zip.buffer, OFFSET, 30);
  header.setUint32(0, 0x04034b50, true);
  header.setUint16(8, 8, true);
  header.setUint32(18, deflated.length, true);
  header.setUint32(22, photo.length, true);
  header.setUint16(26, name.length, true);
  header.setUint16(28, extra.length, true);
  zip.set(name, OFFSET + 30);
  zip.set(extra, OFFSET + 30 + name.length);
  zip.set(deflated, OFFSET + 30 + name.length + extra.length);
  const file = {
    size: zip.length,
    read: async (offset: number, length: number) =>
      zip.slice(offset, offset + length),
  };

  it("reads an entry's data past its local header", async () => {
    expect(await deflatedBytes(file, OFFSET, deflated.length)).toEqual(
      deflated,
    );
  });

  it("refuses an offset that isn't an entry's header", async () => {
    await expect(deflatedBytes(file, OFFSET + 1, 10)).rejects.toThrow(
      "no zip entry",
    );
  });

  it("inflates them", async () => {
    const blob = await inflated(
      await deflatedBytes(file, OFFSET, deflated.length),
    );
    expect(new Uint8Array(await blob.arrayBuffer())).toEqual(photo);
  });
});
