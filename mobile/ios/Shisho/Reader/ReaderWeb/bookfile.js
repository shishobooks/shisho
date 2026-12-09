// The book on the device, read a part at a time through the app, as the web
// reader reads one from the server (app/libraries/rangeFile.ts), so no page
// holds a whole book: a photo cookbook runs to hundreds of megabytes, and
// three pages each read it.
// Reads smaller than this come from a block of BLOCK bytes kept for the next
// one: foliate's MOBI reader reads four bytes of every resource record at
// open, hundreds of reads that would each be a round trip.
const SMALL_READ = 16 * 1024;
const BLOCK = 256 * 1024;
const BLOCKS_KEPT = 8;
// Reads larger than this go out as parts of this size, all at once. Android's
// WebView hands the app's answer to the page four kilobytes at a time, so one
// request for a megabyte of photo takes several times as long as four for a
// quarter each running side by side.
const PART = 256 * 1024;

// The part asked for goes in the URL, as bytes=first-last, rather than a
// Range header: Android's WebView applies a request's Range header to the
// app's answer itself, so the app would have to answer with the whole book
// and count on WebView cutting it.
export const localFile = (url, size) => {
  const separator = url.includes("?") ? "&" : "?";
  const fetchRange = async (offset, length) => {
    const response = await fetch(
      `${url}${separator}bytes=${offset}-${offset + length - 1}`,
    );
    if (response.status !== 206) {
      throw new Error(`reading the book failed: ${response.status}`);
    }
    // A part cut short would parse as the wrong bytes, far from the cause.
    const data = new Uint8Array(await response.arrayBuffer());
    const expected = Math.min(length, size - offset);
    if (data.length !== expected) {
      throw new Error(
        `reading the book failed: ${data.length} of ${expected} bytes`,
      );
    }
    return data;
  };
  const blocks = new Map();
  const block = (start) => {
    let data = blocks.get(start);
    if (!data) {
      data = fetchRange(start, Math.min(BLOCK, size - start));
      data.catch(() => blocks.delete(start));
      blocks.set(start, data);
      if (blocks.size > BLOCKS_KEPT) blocks.delete(blocks.keys().next().value);
    }
    return data;
  };
  const fetchParts = async (offset, asked) => {
    // As one read past the end would, it stops at the end.
    const length = Math.min(asked, size - offset);
    if (length <= PART) return fetchRange(offset, length);
    const parts = [];
    for (let at = 0; at < length; at += PART)
      parts.push(fetchRange(offset + at, Math.min(PART, length - at)));
    const data = new Uint8Array(length);
    let at = 0;
    for (const part of await Promise.all(parts)) {
      data.set(part, at);
      at += part.length;
    }
    return data;
  };
  return {
    url,
    size,
    async read(offset, length) {
      if (length <= 0) return new Uint8Array(0);
      const start = Math.floor(offset / BLOCK) * BLOCK;
      if (length <= SMALL_READ && offset + length <= start + BLOCK) {
        const data = await block(start);
        return data.slice(offset - start, offset - start + length);
      }
      return fetchParts(offset, length);
    },
  };
};

// The fixed part of a zip entry's local file header.
const LOCAL_HEADER = 30;
const LOCAL_SIGNATURE = 0x04034b50;

// A zip entry's data, read from file past the entry's local header at
// offset, as zip.js finds it: the local header's own name and extra field
// lengths say where the data starts, and can differ from the central
// directory's.
export const deflatedBytes = async (file, offset, length) => {
  const head = await file.read(offset, LOCAL_HEADER);
  const view = new DataView(head.buffer, head.byteOffset, head.byteLength);
  if (head.length < LOCAL_HEADER || view.getUint32(0, true) !== LOCAL_SIGNATURE)
    throw new Error(`no zip entry at ${offset}`);
  const start =
    offset + LOCAL_HEADER + view.getUint16(26, true) + view.getUint16(28, true);
  return file.read(start, length);
};

// An entry's deflated data, inflated.
export const inflated = (bytes) =>
  new Response(
    new Response(bytes).body.pipeThrough(
      new DecompressionStream("deflate-raw"),
    ),
  ).blob();
