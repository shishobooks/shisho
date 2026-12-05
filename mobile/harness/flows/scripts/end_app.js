// Ends the app's process through the harness's control endpoint, as Android
// ends a background app to free memory: not a force stop, which would also
// take away its media button. Android only.
const response = http.post(CONTROL + "/app/end", { body: "" });
if (response.status !== 204) {
  throw new Error("the harness could not end the app: " + response.status);
}
