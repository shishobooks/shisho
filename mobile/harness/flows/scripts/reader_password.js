// Gives the second account the temporary password TEMPORARY, as an admin
// would on the web, or, without one, the password it was seeded with,
// through the harness's control endpoint.
const temporary = typeof TEMPORARY === "undefined" ? "" : TEMPORARY;
const response = http.post(
  CONTROL +
    "/reader-password" +
    (temporary ? "?temporary=" + encodeURIComponent(temporary) : ""),
  { body: "" },
);
if (response.status !== 204) {
  throw new Error(
    "the harness could not change the reader's password: " + response.status,
  );
}
