// A cover link is fetched by the browser first and by the server only when
// the browser can't read it. Each reaches images the other can't: the
// browser can only read hosts that allow other sites to (CORS), but it
// reaches images on the user's own network and sites that block servers;
// the server ignores CORS but refuses private addresses.

/** The largest image either path accepts; the server's limit matches. */
export const MAX_COVER_LINK_BYTES = 10 * 1024 * 1024;

// Short, since the server tries the link after the browser gives up: a
// dead host or an address that never answers shouldn't hold up Save.
export const BROWSER_FETCH_TIMEOUT_MS = 8_000;

// Whether the bytes start like a JPEG, PNG, or WebP. The host's
// Content-Type is often application/octet-stream, so the bytes decide.
const isCoverImage = (b: Uint8Array): boolean =>
  (b[0] === 0xff && b[1] === 0xd8 && b[2] === 0xff) ||
  (b[0] === 0x89 && b[1] === 0x50 && b[2] === 0x4e && b[3] === 0x47) ||
  (String.fromCharCode(...b.subarray(0, 4)) === "RIFF" &&
    String.fromCharCode(...b.subarray(8, 12)) === "WEBP");

// Reads body into one array, or cancels it and returns null once it passes
// limit bytes: a body with no Content-Length, or a compressed one that
// decodes far larger, is never buffered past the limit.
const readAtMost = async (
  body: ReadableStream<Uint8Array>,
  limit: number,
): Promise<Uint8Array<ArrayBuffer> | null> => {
  const reader = body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > limit) {
      await reader.cancel();
      return null;
    }
    chunks.push(value);
  }
  const bytes = new Uint8Array(new ArrayBuffer(total));
  let offset = 0;
  for (const chunk of chunks) {
    bytes.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return bytes;
};

/**
 * Fetches the image at link in the browser, without Shisho's cookies or a
 * referrer naming this server. Returns null for anything that isn't a
 * readable JPEG, PNG, or WebP within the size limit, including a CORS block,
 * which the browser reports no differently from a dead host: the caller then
 * has the server try, which can say what went wrong.
 */
export const fetchCoverInBrowser = async (
  link: string,
): Promise<globalThis.File | null> => {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), BROWSER_FETCH_TIMEOUT_MS);
  try {
    const response = await fetch(link, {
      // Skip the HTTP cache: a copy cached from a signed-in load of the same
      // URL (one of Shisho's own covers) would answer a request that sends
      // no cookies, and the result would depend on what was viewed before.
      cache: "no-store",
      credentials: "omit",
      mode: "cors",
      referrerPolicy: "no-referrer",
      signal: controller.signal,
    });
    const length = Number(response.headers.get("content-length"));
    if (!response.ok || length > MAX_COVER_LINK_BYTES || !response.body) {
      await response.body?.cancel();
      return null;
    }

    const bytes = await readAtMost(response.body, MAX_COVER_LINK_BYTES);
    if (!bytes || bytes.length === 0 || !isCoverImage(bytes)) return null;

    // The server types the upload by its bytes, so the label is a hint.
    return new File([bytes], "cover", {
      type: response.headers.get("content-type") ?? "",
    });
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
};
