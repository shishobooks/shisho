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
    if (!response.ok) return null;
    const length = Number(response.headers.get("content-length"));
    if (length > MAX_COVER_LINK_BYTES) return null;

    const blob = await response.blob();
    if (blob.size === 0 || blob.size > MAX_COVER_LINK_BYTES) return null;
    const head = new Uint8Array(await blob.slice(0, 12).arrayBuffer());
    if (!isCoverImage(head)) return null;

    // The server types the upload by its bytes, so the label is a hint.
    return new File([blob], "cover", { type: blob.type });
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
};
