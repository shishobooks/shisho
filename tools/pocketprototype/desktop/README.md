# Shisho Pocket on the desktop

This is a local experiment for the EEGOREAD A4. The window and the automated driver share the C++ reader, FreeInkBook pagination, framebuffer and journal. You can open a local EPUB without a server. The independent Go test adapter connects only to a temporary Shisho server.

## Try it

From the Shisho checkout on macOS, use the usual mise setup, the Xcode command line tools and SDL2 (`brew install sdl2`). The first build downloads and checks a pinned SDK. The window opens a three-chapter short story by default.

```sh
mise pocket
mise pocket --file "/path/to/a book.epub" --font "/System/Library/Fonts/Supplemental/Georgia.ttf"
mise pocket -- --library tmp/pocket/books
mise pocket -- --help
```

Use trusted, DRM-free EPUBs and trusted fonts. The app bundle at `tmp/pocket/Shisho Pocket.app` depends on its neighboring files and local SDL2 installation. It is for this checkout only. The default test font is DejaVu Sans. User fonts stay on this computer.

| Action | Control |
| --- | --- |
| Turn a page | Left or right arrow, Page Up or Page Down, space to advance, or click the left third or the rest of the page |
| Previous or next section in the table of contents | Up or down arrow |
| Contents | C, then arrows to browse and Enter to jump |
| First or last page of this spine item | Home or End |
| Change type size | Minus or plus |
| Sleep or resume | S, or click to wake |
| Mark as read | F, or advance past the end |
| Set the window to 1× or 2× | 1 or 2 |
| Cycle through 3, 4, 256 and 2 tones | G |
| Toggle the high-resolution desktop preview | H |
| Compare FreeType and stb on the same passage | V |
| Rendering controls | R |
| Save the page at its current raster resolution and print measurements | P |
| Library, typography, dictionary, sync status | L, T, D, I |
| Choose a row, change a value, open selection, leave panel | Up/down, left/right, Enter, Escape |
| Save and exit | Q, or Escape from the book |

The window title shows the scale and tone count. The 552 × 768 page scales in whole steps in the window's backing pixels. Resizing centers the page and leaves any extra space around it. The window starts with black, gray and white. Compare the [A4's three- and four-tone refresh modes](https://github.com/Free-Ink/freeink-sdk/blob/f588436f25c226d4d9e9de53ab042d1871a885ac/docs/eego-a4-support.md#L71-L84) using G. These previews use evenly spaced grays and cannot predict panel contrast, ghosting or refresh time. Use 256 tones to see the full grayscale raster and 2 for the original black-and-white rendering.

Press H for a larger, crisp 1104 × 1536 desktop preview. It rasterizes outlines at twice the resolution with 256 tones, keeping the device's line breaks and text positions. Press H again to return to the A4 raster at the selected tone count. G also returns to the A4 raster and steps to the next tone count. The Retina preview is for comparing typography on a Mac. It uses a 1,695,744-byte frame and does not simulate the panel.

Opening a panel closes the current visit. Time on the panel is excluded. Returning to the book starts another visit. The library starts with the open book and two example EPUBs, hiding duplicate paths. Use `--library DIR` to browse a directory of trusted EPUBs instead. Run `mise test:pocket:books` first to populate the example directory.

### Navigate a book

C opens the EPUB table of contents. Up and down select a section, left and right move eight entries, and Enter follows the link. Section labels follow the text anchor. A section may span several files, or start at an ID within a file. A missing fragment falls back to the file start. Books without usable contents get a list in spine order. The footer's page count and progress bar cover the current file. The journal and sync driver still use the original spine index and text offset.

### Customize typography

Press T and use the arrows. The Style row is last on the first screen. Size follows the book. Other settings follow the state directory. The reader remembers the tone count, rasterizer and its tuning across launches. H is temporary.

- **Reader** starts with the selected alignment and normalizes body sizes near the base size. It keeps centered headings, emphasis, spacing and distinctions between flush and indented paragraphs when the linked stylesheet supplies them.
- **Publisher** uses the supported EPUB CSS, original paragraph margins and alignment. The selected font family, base size, line spacing and screen margins still apply. Changing paragraph space, alignment or first-line indentation here switches to Custom.
- **Custom** adds a second screen. Move down past Style to toggle publisher sizes, alignment, margins, embedded style blocks, flush openings and focus reading, or choose how many lines to keep together across a page break. An explicit zero indent marks a flush opening. Without that signal the reader cannot infer every section break.

The reader follows up to 16 local stylesheet links per document. FreeInk accepts a CSS subset, up to 512 rules and 64 KiB per sheet. Complex selectors, font embedding and arbitrary publisher page breaks are outside this preview. Chapter style blocks and inline declarations can take precedence over linked styles. Turning off embedded CSS disables style blocks. Inline attributes still apply.

Press R to compare rasterizers, hinting, stroke thickness, stem darkening, ink level, tone count and preview resolution. Adjusting a FreeType-only control enables FreeType when available. Stem darkening depends on the auto-hinter. V switches rasterizers directly on a page. Changing font metrics can reflow the text. The reader keeps the same text anchor.

### Look up a word offline

Right-click a word in the book or press D to browse recognized words on the current page. Left and right move between words, up and down page through a definition, and Escape returns to the original position. Try the [GNU dictionary listed by KOReader](https://github.com/koreader/koreader/blob/master/frontend/ui/data/dictionaries.lua) locally.

```sh
mise test:pocket:dictionary
mise pocket -- --dictionary tmp/pocket/gcide/stardict.ifo
```

Point `--dictionary` at an existing [StarDict](https://github.com/koreader/sdcv/blob/master/doc/DICTFILE_FORMAT) .ifo alongside a matching .idx and .dict or .dict.dz. The desktop reader scans the index once per open, retains a sparse table of byte offsets and seeks directly to the compressed chunks it needs for dictzip. Plain gzip without a random-access table uses a temporary file. The default sample has a small built-in word list. For quick experiments the same option accepts a tab-separated word and definition per line.

The reader handles 32-bit indexes, plain text and basic markup stripping for h and g entries. Lookup folds ASCII case and supports exact UTF-8 words. Synonym tables, multi-field entries, morphology, rich markup and cross-line word selection remain open. It reads at most 8 KiB of one entry. The generated 100,002-word fixture used 16,384 bytes of index offsets. The 108,121-word GCIDE download used 20,104 bytes including compressed chunk offsets. These counts exclude zlib, display buffers, file handles and transient allocations. The download and its local dictionary files stay in ignored storage.

### Fonts and typography

```sh
fonts=/System/Library/Fonts/Supplemental
mise pocket -- --font "$fonts/Georgia.ttf" --bold "$fonts/Georgia Bold.ttf" \
  --italic "$fonts/Georgia Italic.ttf" --bold-italic "$fonts/Georgia Bold Italic.ttf" \
  --fallback tmp/pocket/sdk/libs/book/FreeInkBook/test/fixtures/fonts/DejaVuSans.ttf
mise pocket -- --variable /System/Library/Fonts/NewYork.ttf --weight 500
```

Select faces at startup. The static path permits up to eight faces including repeated `--fallback` arguments, 2 MiB per font and 6 MiB combined font data. Install `pkg-config` and `freetype` for the alternative rasterizer and variable font support. Variable fonts always use FreeType with a single seekable file and four styled faces.

The driver reports resident file bytes in `font_bytes`. Each static stb face reserves 128 KiB of glyph storage. `glyph_peak` sums the arena high-water marks. FreeType uses a 256-entry advance cache per static face (2 KiB of entries). `metrics_hits` counts reused advances. `font_heap_peak` measures FreeType allocator requests including the shared library since the latest face rebuild. It excludes the advances, font files, allocator overhead and other C++ objects. Compare fresh processes to avoid counting an already initialized FreeType library when measuring stb.

The macOS font test preserved the same anchor across different weights. Adding DejaVu Sans to Georgia brought the multilingual sample from six reported missing glyphs to zero. The fixture includes Greek, Cyrillic, Armenian and a chess symbol. This measures coverage only. Inspect shaping, line metrics and complex scripts on hardware.

### Local history

The sync panel displays local journal state and the configured retry interval. The desktop window never sends a request to a personal server.

The default journal directory is `tmp/pocket/state`. Use `--state DIR` to isolate runs. A streamed file hash selects local history. A changed file gets a new history. The local key has no role in Shisho matching. A cold open currently scans the entire file. The journal appends completed visits and checkpoints, ignores a torn final record, and restores the original anchor across size changes. It has no compaction or coordination between concurrent writers. The desktop app counts time while open, even in the background. Sleep it with S when setting it aside.

The desktop reader writes provisional checkpoints every 15 seconds until the idle cap, with a final checkpoint at the cap. The first checkpoint respects the configured minimum and cap. Each write calls `fsync`. A normal page turn or sleep closes the visit at its measured duration, subject to the configured bounds. If the process dies, reopening closes the last intact provisional record once at the recorded time. It never fills in time until reboot. An acknowledgment of prior history leaves an open visit recoverable.

The interval is an experiment. At the defaults it costs up to six timer writes per visit. A crash before the first checkpoint can lose the whole visit. A damaged write can cost another interval. Test SD write energy, latency, filesystem durability and the clock after a real cold start before choosing the hardware policy. The A4 diagnostic still keeps its synthetic event in retained RAM only.

## Drive it like a device

```sh
mise test:pocket
mise test:pocket:sync
mise pocket --check-window
printf 'state\nwait 37\nsleep\nwait 900\nwake\nsize 32\nscreenshot\n' | \
  mise pocket --headless --start 1780200000 --state "$(mktemp -d)"
```

The first suite runs without Docker. Without SDL2, it builds only the headless path and skips the SDL pixel check. The sync suite needs Docker for the real KOReader harness. The last two commands check the native display backend and run a deterministic visit, respectively.

Headless mode reads one command per line and flushes one JSON object for each. Time advances only on `wait N`, in seconds. EOF lets a test abandon the process without recording a sleep. Use a fresh state directory or a later start time for a new visit.

- `state`, `next`, `prev`, `first`, `last`, `chapter N`, `seek N`, `size N`, `finish`, `sleep`, `wake`. The protocol calls spine files chapters. File and page numbers start at one. An anchor is a zero-based FreeInk text offset within a spine item. The displayed range is [first, end). Two image pages can share an offset, so reopening also uses a page hint.
- `fragment ID [DELTA]` jumps to an XHTML ID in the current chapter plus an optional nonnegative offset in FreeInk code points. Unknown or uncached IDs fail the command. This is a navigation probe. Accepting a remote position without recording local navigation needs a separate path.
- `contents`, `section N`, `previous-section` and `next-section` operate on the navigation list. Section numbers start at one.
- `mode 0|1|2` selects Reader, Publisher or Custom. `rendering` opens the font panel. `engine 0|1` selects stb or FreeType. `hint 0..4` selects default, none, auto, light or native. `stroke 0..4` adds eighths of a pixel. `darken 0|1` adjusts auto-hinting. `contrast -1..2` adjusts partial ink coverage. `retina 0|1` switches between device and desktop detail.
- `--tones N` selects 2, 3, 4 or 256 tones at launch. Headless mode defaults to 2 in a fresh state directory. An explicit launch argument overrides saved preferences. The `tones N` command changes the preview in place without starting another visit.
- `text` saves the page's text runs to `screen.txt`. `screenshot` writes `screen.pbm` for two tones or `screen.pgm` for grayscale. The files are under the state directory.
- `--minimum 3 --idle 90` sets the visit bounds in seconds. Turning backward and sleeping count. Changing size keeps the original visit open, including its original page and page count.
- `--retry-min 15` schedules the first simulated retry after an unsuccessful sleep sync. The interval doubles up to 120 minutes. Zero disables it. `low` suspends the timer and `charged` rearms it. `attempts` counts timer expirations. `ack` simulates acknowledgment of all pending data for the open book. Pending state survives a restart. The countdown does not. There is no radio, background service or live upload in the desktop window.

- `library`, `settings`, `dictionary [WORD]`, `word-at X Y`, `sync-info`, `up`, `down`, `left`, `right`, `select` and `back` exercise the same panels as the native window.
- `export SIZE` writes a tab-separated layout under the state directory. It walks every chapter and page, restores the current position and emits no visits.

- `justify 0|1`, `paragraph 0..200` (percent), `indent 0..3` (em, zero follows book styling) and `hyphenate 0|1` reflow the current passage. The English pattern data comes from the pinned SDK.
- `hid PAGE USAGE` injects decoded keyboard or consumer-control usages. See [page turners](../firmware/page-turners.md).
- `--index-kib` and `--scratch-kib` bound independent arenas. `--cache-limit` and `--journal-limit` cap writes in bytes. Zero disables the respective write limit. `corrupt-cache` damages the header on disk and verifies rejection and reconstruction. With an exhausted budget the prototype exits with an error. Restarting with enough space restores the last durable position and visits. An interrupted append has its own recovery test.

## Recover a reset clock

Run with `--headless --start 0` to simulate a cold boot with no wall clock. The journal identifies that boot and measures elapsed seconds. The test driver pauses uploads and retries. Supply `clock UNIX` with a trusted current Unix timestamp during the same uninterrupted boot. The journal saves the relationship between elapsed time and UTC. Only this boot's events use it. A crash after this marker still preserves the time of the preceding checkpoint.

If power fails again first, a later trusted boot reports `held`. The old visit stays queued. With exactly one unresolved boot, `recover-clock BOOT_UNIX` accepts a separately known UTC time for the **start of that boot**. Never supply the current time for this command. Multiple unresolved boots require more evidence and stay held. The prototype blocks the whole book while dates are uncertain. A production reader needs a recovery UI, a source of trusted time and a way to sync independent work while preserving undated visits.

## Replace a local copy

Use a private directory per Book and close the reader before staging a replacement. This experiment accepts a local file and a previously trusted digest. The test suite injects a broken stream, incorrect digest and invalid EPUB. For a local smoke test with the generated example, use the following commands.

```sh
mise test:pocket
book=tmp/pocket/sample.epub
root="$(mktemp -d)"
go run ./tools/pocketprototype/delivery --root "$root" --sha256 "$(shasum -a 256 "$book" | cut -d' ' -f1)" "$book"
mise pocket -- --file "$root/current/book.epub" --state "$root/current/state"
```

Repeat the delivery command with the same root and a new file and digest. The tool hashes while streaming, opens and renders the replacement, and switches the current symlink only after the new journal is ready. An identical file keeps the current copy. A unique unchanged page with the same span can carry an interior anchor. A shorter matching passage, an ambiguous match, or a relative estimate requires an explicit rerun with `--accept-estimate`. The estimate uses the start of the selected page. The finished flag follows the Book. Pending visits remain in the old edition directory and never become new visits in the replacement.

This tests the replacement policy on a desktop filesystem. It keeps old editions, reads whole layout tables, and assumes a single writer. Draining superseded journals through sync, cleanup, authentication of download metadata, and a power-safe commit on the A4's storage still need implementation.

## Automate network changes

Run `mise test:pocket:sync` with Docker available. The [driver](../../koreaderharness/pocket_network_test.go) keeps the desktop reader running while the [scenario](../../koreaderharness/pocket_scenario_test.go) changes the network for its HTTP client. KOReader and the temporary Shisho server stay online. The Mac's network settings never change.

| Scenario control | Effect on this reader |
| --- | --- |
| `link.offline` | Fail requests before reaching Shisho with a network unreachable error. |
| `link.timeout` | Return a deadline error without waiting in real time. |
| `link.loseNextReply` | Allow the next successful request to reach Shisho, then discard its reply once. |
| `link.cutDownload` | Interrupt successful GET responses after 128 bytes. |
| `reader.step("wait 900")` | Advance 15 minutes. The reader initiates a request at each due retry, even during a longer wait. |
| `reader.step("low")`, `reader.step("charged")` | Suspend and rearm pending retries. |

The driver uses `--headless --sync-driver`. In this mode an extra JSON object with a `sync` field appears on open, on sleep with pending work and sufficient charge, at each retry, on wake, and for the manual `sync` command. Reply with one line containing `ok` or `retry` before sending the next command. The reader saves pending work before requesting an upload. A disconnected driver leaves the work available on restart. Each request includes up to 32 completed visits in `pending_visits`. If `more_visits` is true, answering `ok` saves the offset of the next unsent visit and immediately requests another batch. Answering `retry` stops that Book for this attempt. Check Shisho's page count and any event IDs before acknowledging a batch. Only the final acknowledgment clears the pending position.

The [batch recovery tests](../../koreaderharness/pocket_batches_test.go) interrupt a 70-visit upload after Shisho commits the second batch. A restart resends visits 33 through 64 and then sends the last six with Finished status. The measured time must remain 560 seconds. A separate closed-Book test interrupts a journal acknowledgment write. An incomplete marker causes a safe replay from the preceding acknowledgment. The byte offsets assume a single writer and an append-only journal. Rewriting or compacting the log would require updating them.

The harness controls HTTP failures and simulated time. The Go adapter handles the network requests. A physical A4 is still needed to check association with a real access point, radio power, wake latency and battery drain. The download scenario checks a broken transfer followed by a fresh download. It does not exercise a production download manager.

### More than one Book

The [library scenario](../../koreaderharness/pocket_library_test.go) uses `--sync-driver --sync-library` in one private state directory. The driver maps each local journal key to a distinct OPDS download. Opening requests the foreground Book. Sleep, timer, wake and manual attempts also scan closed journals. Each reply acknowledges just that Book. The `pending` field refers to the open Book and `waiting` counts eligible closed Books after the last scan. Undated journals stay held. The two-Book case loses a reply after Shisho commits, reboots offline and retries only the unacknowledged Book. Its two measured sessions retain their original times and durations of 17 and 31 seconds. This experiment still needs a durable account-scoped registry and support for superseded edition directories.

### Fonts and dictionaries from Shisho

The [resource scenario](../../koreaderharness/pocket_resources_test.go) uses a test-only HTTP service backed by the temporary Shisho Device service. A selection of fonts and dictionary files is assigned to a specific Device. The same credential that fetched the OPDS catalog authorizes each manifest and file request. The client reuses unchanged files, checks lengths and SHA-256 digests, then activates the staged set together. The desktop reader opens the downloaded font and looks up a definition. A cut transfer, a changed file behind the manifest, another Device or a revoked credential cannot replace the working set. Revocation prevents new downloads and leaves existing offline files usable.

This tests a possible contract. Production still needs management UI, account and library scope handling, resource validation before activation, quotas, version negotiation, cleanup and storage-specific durability. There is no new public API.

## Evidence from this build

The generated compressed chapter produced 873 pages, 155,104 bytes of peak scratch, 11,320 bytes of peak index storage and a 1,130,950-byte temporary cache on disk. Two full-page PNGs in the next chapter restored to the correct illustration. The smaller uncompressed fixture worked with `--scratch-kib 128`. At 8 KiB the process reported an allocation failure. These measurements depend on the font, fixture and host. The standalone FreeInk comparison uses different margins and line spacing.

The default fixed arenas reserve 256 KiB each for book and scratch, 128 KiB for glyphs and 64 KiB for the current chapter's index. Add 52,992 bytes for the 552 by 768 one-bit frame and 757,076 for the test font. That totals 1,530,964 bytes before stack, other objects, library heaps, I/O and desktop presentation. The desktop grayscale previews use a 423,936-byte working frame and reduce it to the selected number of tones before scaling. The JSON reports arena peaks separately and the most recent layout and draw times in microseconds. None of these simulate ESP32 execution speed, memory fragmentation, flash latency, TLS, battery life or panel refresh.

The [handoff test](../../koreaderharness/pocket_scenario_test.go) paired a second Device by short code and reused the credential for OPDS and the existing KOReader plugin protocol. Three scenarios simulate a 37-second visit. The power loss case restarts ten minutes later. A normal sleep retained all 37 seconds. Abandoning the process before sleep retained 30 seconds. In each scenario the reader went to sleep offline, hit a timeout, lost an upload response after Shisho accepted the visit, and retried successfully while still asleep. A further simulated day produced no requests. The power loss scenarios also paused retries for two hours on low battery. In the two-day scenario the reader had already recorded visits of 19 and 23 seconds the previous day. Shisho retained two Reading Sessions of 42 and 30 seconds at the original start times, even after a lost reply and replay. KOReader opened the intended paragraph. A later KOReader place survived replay, the desktop displayed the target passage at 32 px, and an explicit desktop finish reached KOReader.

A separate [translation experiment](../translation_test.go) uses a generated EPUB with four spine items covering whitespace, inline formatting, nested blocks, hidden spans, breaks, entities, accented characters, combining marks and supplementary characters. The original EPUB has plain text where the generated download adds spans with IDs. The test resolves 24 targets using Shisho's CFI code on the original and XPointer code on the download, then uses the corresponding IDs in FreeInk. It checks that the two copies have different CFIs at every target. It checks actual page text at 24, 32 and 24 px across restarts. All 72 checks found the target. In 25 checks the raw Shisho offset was at or beyond the page's end in FreeInk. This counts repeated layouts, not distinct failures or a rate for ordinary books. A second book reached a target several pages after its ID at three sizes by collapsing XML whitespace within one text run.

An ID plus a short local offset is worth testing in generated downloads. FreeInk limits its cached IDs per chapter by memory profile. We still need a fallback for missing, ambiguous and evicted IDs, mapping in both directions across arbitrary markup, and checks on real books. These tests use Shisho's locator codecs. Only the handoff test runs KOReader itself.

The Go adapter maps whitespace specifically for the harness's Long Book. It sends all pending visits for this File in one batch with chapter-local page counts and one Reading Position. The event ID derives from the fixture's known start time. Production needs independent stable IDs and bounded batches. A general translator, global progress across chapters, unsupported images, complex scripts, dictionary morphology, and a native Shisho protocol still need work. In a separate probe a scripted continuous-scroll jump in KOReader moved on screen without publishing the new position. The passing return trip uses paged mode. Reproduce this with ordinary continuous scrolling before drawing conclusions about the plugin.

## When the A4 arrives

1. Record the hardware revision, stock firmware version, stock reading and sleep behavior, and recovery procedure before changing the device. Verify recovery is available before a flash.
2. Check physical page turns, Home, touch, custom type, panel refresh and battery reporting. Test on battery after a cold start. Use the [distribution review](../redistribution.md) before selecting any board assets.
3. Repeat the 37-second single-page visit away from Wi-Fi. Return to range without touching the reader. Check the actual wake reason, reconnect time, sleep current and the position offered by KOReader. Compare against an empty queue, low battery, a lost acknowledgment, and a later Kobo visit.
4. Capture minimum free internal RAM, largest contiguous block, PSRAM usage and task stack headroom during layout, image decoding, SD writes, verified HTTPS and Bluetooth page turns. Measure end-to-end page latency and retry energy separately. Use these results to choose limits before committing to firmware.
