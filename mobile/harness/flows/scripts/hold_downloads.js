// Holds every File's download the app asks for through HOLD_SERVER, with
// nothing sent, until release_downloads.js, so a Download stays on its way.
const response = http.post(CONTROL + "/downloads/hold", { body: "" });
if (response.status !== 204) {
  throw new Error("the harness could not hold downloads: " + response.status);
}
