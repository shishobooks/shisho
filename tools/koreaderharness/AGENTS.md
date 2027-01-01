# KOReader Harness

Real KOReader, pinned to one release, running headless in Docker. Use it for KOReader QA instead of guessing what KOReader sends or does: expected hashes, XPointers, and request shapes in tests come from it, not from reading the plugin's source. `mise koreader help` lists the commands.

- **Point it at the API port `mise start` prints**, not the web port: the container can't reach Vite. `localhost` is rewritten to reach the host from the container.
- **Every command is one KOReader run**, so state lasts only in KOReader's own settings and sidecars under `tmp/koreader`. Delete that directory for a device fresh out of the box; a stale sidecar keeps a book's old hash, as a real device does.
- **`mise test:koreader`** runs round trips against an in-process server. It's behind a build tag so `go test ./...` doesn't need Docker; CI runs it in its own job.
- **The KOReader plugin installs into the harness's KOReader home** (`plugin-install`), and the plugin commands run it in KOReader's file manager with Wi-Fi on or off. A plugin zip from a Device's page signs in to the URL the browser reached Shisho at, so download it from the API URL `mise start` prints, which the container also reaches.
- **CrossPoint and CrossInk have no headless build**, so `mise test:pocket:compat` compiles each firmware's own sync client, fetched at the pinned release, around a stand-in for the hardware (`tools/pocketcompat/client`), and runs them beside KOReader. With `POCKET_UPDATE_FIXTURES=1` it rewrites the requests `pkg/koreader`'s tests replay. Only each firmware's sync client runs: its layout, sync screens, sync on sleep, and extension decisions don't, and its requests lack the real transport's headers, so a device is still the check for those.
