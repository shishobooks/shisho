// A worker that inflates a zip entry's deflated data, so a chapter of
// photos isn't inflated on the page's own thread, where it held the
// chapter up on Android (reader.js).
import { inflated } from "./bookfile.js";

self.onmessage = async ({ data: { id, bytes } }) => {
  try {
    self.postMessage({ id, blob: await inflated(bytes) });
  } catch (error) {
    self.postMessage({ id, error: String(error) });
  }
};
