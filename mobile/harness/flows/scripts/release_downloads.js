// Lets the downloads hold_downloads.js held go on, and the ones after them.
const response = http.post(CONTROL + "/downloads/release", { body: "" });
if (response.status !== 204) {
  throw new Error(
    "the harness could not release downloads: " + response.status,
  );
}
