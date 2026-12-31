# Pocket reader experiments

The native Pocket reader belongs in the main Shisho repository. Keeping the firmware, desktop driver, server and KOReader handoff tests together lets a protocol change and its compatibility scenarios travel in one review. Keep firmware builds and releases independent of the server. Normal Shisho builds do not require an embedded compiler. The prototype lives here while its interfaces settle.

- **Hardware first.** The [A4 diagnostic guide](firmware/README.md) covers `mise pocket:a4`, `mise test:pocket:a4` and the isolated Wi-Fi retry experiment. Only build locally until the [distribution review](redistribution.md) is resolved.
- **Desktop.** Run `mise pocket` for the [desktop reader](desktop/README.md), `mise test:pocket` for deterministic device tests, and `mise test:pocket:sync` for a handoff through a temporary Shisho server and KOReader in Docker.
- **Shared code.** Both targets use the [retry policy](common/sleep.h). The desktop reader also consumes a [portable core](../../pocket/reader/reading.h) for page transitions, timing, clock shifts and remote buttons. It is exercised in host tests and cross-compiled in the BLE check. The RAM reader uses the same visit timing rules and can exchange progress and Finished status with a temporary Shisho server through the [USB handoff harness](firmware/README.md#reading-offline-replay-and-a-usb-round-trip). The first sleep diagnostic uses a synthetic visit. The [trip trial](firmware/README.md#persistent-offline-trip-and-authenticated-retry) saves actual visit times to SD, recovers after reboot and retries an authenticated HTTPS upload across deep sleep. A test adapter translates its record for Shisho. FreeInk is an external dependency fetched at a pinned revision into ignored build storage.

## Repeat the pre-hardware checks

| Task | What it exercises |
| --- | --- |
| `mise test:pocket` | Desktop reader, local library, menu timing, clock recovery, generated EPUBs and replacement downloads |
| `mise test:pocket:dictionary` | Compressed StarDict lookup with KOReader's GCIDE download and a generated 100,002-word fixture |
| `mise test:pocket:ble` | [ESP32-S3 HID host build and portable button mapping](firmware/page-turners.md) in a disposable Docker container |
| `mise test:pocket:books` | Both layout directions for twelve [Project Gutenberg](https://www.gutenberg.org/) EPUBs, plus Shisho CFI and XPointer round trips |
| `mise test:pocket:compat` | Both upstream single-document sync clients against Shisho over loopback |
| `mise test:pocket:sync` | Native prototype's test driver, real Shisho and KOReader, disconnected reading, two-Book recovery, and test-only font and dictionary delivery |
| `mise test:pocket:a4` | Host tests for SD snapshots, retry logic, battery captures, receiver and preflight checks |

The books task downloads the illustrated EPUB editions into `tmp/pocket/books` once, prints their hashes and renders both layouts on each run. Gutenberg can revise a book. Keep the local copies and hashes when comparing results. Layout TSVs contain the text of the books and stay under ignored storage. The compatibility task needs a C++20 compiler, curl development files, and access to GitHub for the initial pinned source downloads. Neither task needs a paired reader.

### Real EPUBs

On the 25 December sample with linked stylesheets in Reader mode, the engine rendered 631 spine items at 552 by 768, with zero reported missing glyphs across 34,568 pages. The test finds the page covering the source page's text offset in the other layout and searches its rendered text for the first 16 letters or digits of the passage. A split counts only when the passage begins on that page and continues on the next. An early result means the passage starts on the next page. This checks text runs, so it cannot detect clipping, broken illustrations or every repeated phrase.

| Change | Whole prefix visible | Split across pages | One page early | Other misses | Too little text |
| --- | ---: | ---: | ---: | ---: | ---: |
| 24 to 32 px | 12,289 | 254 | 0 | 0 | 35 |
| 32 to 24 px | 21,691 | 261 | 1 | 0 | 37 |

For up to three eligible pages per spine item per size, the test independently locates a 32-character prefix in the EPUB's XHTML. Of 3,605 samples, 3,593 had one match within their chapter. Shisho preserved the resulting source offset through both locator formats in every matched case. Twelve lacked a unique match. The tests use one EPUB copy per title. The generated-copy and KOReader tests below cover different questions. Validate illustration anchors, other scripts, complex styling and actual phone selections separately.

### Existing firmware

The [host adapter](protocol/host.cpp) compiles the single-document client code from [CrossPoint](https://github.com/crosspoint-reader/crosspoint-reader/tree/67cd59b8ee37008f0d766fd36ee4be4cebf0fb50/lib/KOReaderSync) and [CrossInk](https://github.com/uxjulia/CrossInk/tree/1a79aeb7d328e44574613245a56668b8608ec906/lib/KOReaderSync). The [scenario](../koreaderharness/pocket_firmware_test.go) creates separate disposable Devices, acquires a generated EPUB over OPDS, and uses each Device's same credential with the standard sync profile. Both authenticated, updated and retrieved their positions, and read the other client's position. The test checks the five fields each client actually sent. Neither upload supplied an original reading time, visit duration or finished flag. The timestamp on the response cannot recover when offline reading happened.

The host supplies HTTP, credential storage, document hashing, OPDS discovery, and the input positions. That leaves firmware setup screens, client-side OPDS parsing, physical networking, page-to-position conversion and extended sync profiles outside this check. One credential worked on the server. Whether a user has to type it twice depends on the installed firmware.

## Comparing engines

From the Shisho checkout on macOS with the project set up, Docker running, and Apple command line tools installed, run:

```sh
bash tools/pocketprototype/run.sh
bash tools/pocketprototype/touch.sh
```

The first script downloads pinned sources into a temporary directory. It prints the result directory, including the generated EPUB, KOReader positions, two grayscale page renders, the page boundaries, and a table of Shisho positions. The second rebuilds only the alternate touch controller program in a disposable container. Neither script connects to hardware or a real library.

## Can we return to the same passage?

The test book has one chapter with 120 numbered paragraphs, repeated spaces, accented text, inline markup, and an entity. The KOReader harness uses real crengine. Of its 3,528 entries, one is an end position with no word. All 3,527 words matched the source at the offsets Shisho resolved. Shisho converted each to an EPUB CFI and back. Foliate resolved and regenerated all 3,527 plus 51 FreeInk page starts in a DOM. This did not exercise an iPhone or a physical Kobo.

The [CrossPoint probe](crosspoint/README.md) runs the upstream 2.1.0 position mapper with no cached pages. Compare the resolved text offset with the intended word, even when the returned XPointer looks right.

| Input to CrossPoint | Exact offset | Earlier | Later | Returned XPointer resolves to original offset in Shisho |
| --- | ---: | ---: | ---: | ---: |
| KOReader XPointer | 2,879 | 648 | 0 | 3,383 |
| Explicit index on the single spine item | 3,023 | 504 | 0 | 3,527 |
| Raw character offset sent through the encoder and decoder | 3,527 | 0 | 0 | 3,023 |

The indexed case demonstrates why a round trip alone can hide errors. Both ends can send the same number while interpreting it differently. These are character differences on deliberately repeated cases. They do not measure the rate of wrong pages on ordinary books. The raw offset experiment is a local call into the mapper, not an existing network command.

The [FreeInk probe](freeink/README.md) renders the same chapter at 552 by 768. Its 19 and 32 pages used 117,040 bytes of peak layout scratch space in each run. This excludes fonts, retained data, network buffers, the rest of the firmware, and platform differences. All 51 first text runs matched the normalized source. A fixture-specific index maps whitespace between Shisho's 19,128 raw code points and FreeInk's 18,960. Passing raw offsets straight through would overshoot 308 of the word targets at 24 px and 517 at 32 px. More complicated CSS, hidden text, images, nested blocks, and multiple spine items need separate tests.

**Keep the original passage through layout changes.** Offset 9246 is on page 10 at 24 px and page 16 at 32 px. Returning to 24 px with that same offset lands on page 10. Saving the larger page's start instead lands on page 9. Repeated opening, changing type size, and accepting a position must not slowly walk the user backward.

## Does a short visit survive?

The C++ comparison calls CrossPoint's unmodified ReaderSession and a minimal counter for the agreed timing rules. Reading for 37 seconds then sleeping without turning a page yields zero seconds in CrossPoint and 37 in the counter. Two forward turns after 2 and 130 seconds, a backward turn after 19 seconds, and sleep after 37 seconds yield 132 and 146 seconds respectively. The latter counts 0 + 90 + 19 + 37.

A separate replay calls Shisho's reading service on a scratch database. A later 43% survives an earlier 45% that arrives twice. Both uploads of a 37-second visit make one measured session at its original time. A finish at 92% survives opening the Book at 12%. Both devices use the existing KOReader service path for the experiment. No new protocol was tested.

## Comparison on a frontlit A4

The A4 and the host agreed on 729 source positions in one EPUB, including three image starts. In an independent comparison using the same text starts, CrossPoint 2.1.0 regenerated 711 exact XPointer positions, one earlier and 14 unresolved by Shisho. The shim loads one XHTML document at a time with no page cache. These numbers measure text location conversion on this file only. They cannot predict the installed reader's page boundaries or how it handles a failed conversion.

[CrossPoint 2.1.0 plugin events](https://github.com/crosspoint-reader/crosspoint-reader/blob/2.1.0/docs/plugin-events.md#readersession-contract) include an original timestamp and aggregate duration. The forward-turn rules above apply before the plugin sees the data. The plugin can queue a summary and send progress on sleep, but it cannot reconstruct the missing dwell or schedule a timer wake through those events. Keep ordinary KOReader sync available to both firmware clients. Use the native visit journal for measured statistics.

## Recommended firmware base

Use an independent application in this repository and alternate between the two application slots for updates. Require a verified private backup for USB recovery. The [native experiment](firmware/native/README.md) documents the architecture, limits of recovery, local display data and repeatable boot tests.

## Before releasing a reader

- Repeat the desktop passage checks on the A4 and inspect the illustrations and chapter boundaries the text checks cannot validate.
- Repeat custom font and one-code pairing checks on hardware. Test Bluetooth page turns and local dictionary lookup. Keep stable text locations for possible ebook Bookmarks and highlights. Shisho currently has Bookmarks for audiobooks.
- Put the A4 to sleep away from Wi-Fi with unsent history. Bring it into range on battery, leave it untouched, and verify the Kobo can resume. Repeat after losing an acknowledgment and with a low battery. Measure wake latency, sleep current, energy per retry, and memory during a verified HTTPS connection. Compare with a device that has nothing to send.
- Exercise the OPDS and sync setup screens on installed firmware. Identify measured sessions separately from estimates and check that one visit never counts through both paths.
