# A4 diagnostic firmware

See the [native build and recovery experiment](native/README.md) for a two-slot update and USB recovery plan, an on-device display data source, and boot tests using the original loader in ESP32-S3 QEMU. The earlier diagnostics below include stock-derived display data and are for private testing only.

The temporary RAM reader exercises EPUB navigation, display, input and USB handoff. A separate flash diagnostic checks the board and retry behavior across deep sleep. It uses a synthetic visit and has no EPUB UI or Shisho sign-in. A third, [SD-writing trial](#persistent-offline-trip-and-authenticated-retry) persists scripted visits and delivers them over HTTPS. All three are diagnostics.

## Build without a reader

From the main Shisho checkout with Docker running and a C++17 host compiler available, run these individually.

```sh
mise test:pocket:a4
mise pocket:a4
```

The host tests cover the timer policy, retained trial data, battery thresholds, private network target and receiver. The build uses a pinned ESP-IDF 5.5.5 container (about 14 GB locally on Apple Silicon) and the same pinned FreeInk SDK as the desktop build. The container gets no USB device and no network access. It checks the image header, checksum, validation hash and linked symbols. A host Go test then compares the actual application bytes against the SDK's known stock display, battery and touch tables. A successful build writes `SHA256SUMS` beside the application, bootloader and partition table under `tmp/pocket/a4/build`. The app is `shisho-a4.bin`. Keep the compiler cache, SDK, firmware images and serial logs outside git.

**Do not use the default ESP-IDF flash command or install this as a stock or CrossPoint update.** The build reproduces the partition table observed on one 16 MiB V1.1.7 A4. The generated flash command still targets the stock bootloader, partition table, OTA selection data and first application slot. There is no automatic flashing task. The local image links FreeInk's UC8279C waveforms. The [distribution review](../redistribution.md) still applies before publishing any image.

## Temporary RAM probe

`mise pocket:a4:ram` builds `tmp/pocket/a4/ram/build/a4-probe.bin` without a bootloader, partition table or mapped flash segments. It does not contact the device. This image is for [esptool load-ram](https://docs.espressif.com/projects/esptool/en/latest/esp32s3/esptool/advanced-commands.html) only. Confirm the board, serial port, security settings and reset procedure before loading it. Disconnect USB storage first.

The probe prints 12 samples at half-second intervals on USB Serial/JTAG, then restarts. It leaves the panel, touch reset, SD power, frontlight enable and flash untouched. On the frontlit V1.1.7 test unit, the CW2015 returned 4160 to 4161 mV and 100% on USB power. The RTC and touch controller acknowledged all 12 probes. The frontlight address stayed silent even though the unit has a frontlight. Do not infer absence from `light=0`.

On this unit, the software restart returned to the ROM's `waiting for download` prompt. After confirming the prompt and port, we used esptool with `--before no-reset --after watchdog-reset --no-stub get-security-info` to restart. USB reconnected and the stock firmware displayed 工厂测试 (factory tests). Press the center Home button to exit. Avoid 恢复出厂 (factory reset). Verify the normal UI separately after a reset.

### USB recovery check on a confirmed frontlit A4

`mise pocket:a4:ram -- --recovery` builds a separate probe in `tmp/pocket/a4/ram-recovery/build`. Only use it on the confirmed A4 variant with a CW2015 and frontlight enable on GPIO12. It reads the PCF8563 clock without setting it. After detecting the gauge, RTC and touch controller, it pulses GPIO12 for one address check following the [FreeInk presence test](https://github.com/Free-Ink/freeink-sdk/blob/f588436f25c226d4d9e9de53ab042d1871a885ac/libs/hardware/FrontlightManager/src/FrontlightManager.cpp#L185-L207). It never sets brightness or LED current. A response confirms the controller is present. Check actual illumination separately.

After the `A4_RAM recovery` line, the program waits 30 seconds without handling commands. Close the serial monitor and use esptool with `--before usb-reset --after no-reset --no-stub get-security-info` on the confirmed port. A ROM response before the 30 seconds expire demonstrates recovery without application cooperation. Repeat with the same RAM image or exit ROM with the watchdog reset above.

Both trials reached ROM within 0.6 seconds and the frontlight controller responded when enabled. The clock tracked local time within one second during the samples. This only tests recovery while [USB Serial/JTAG is available](https://docs.espressif.com/projects/esp-idf/en/stable/esp32s3/api-guides/usb-serial-jtag-console.html). A sleeping device or firmware that repurposes the USB pins may need physical intervention. This does not demonstrate a restore or automatic rollback.

### Temporary page and button test

Use the desktop reader with `--tones 2`, Retina off, and the same font files as the device. Save five consecutive `screen.pbm` captures to separate paths. The host packs them in portrait orientation for the frontlit A4 with the USB port at the bottom.

```sh
mise pocket:a4:pages -- 1.pbm 2.pbm 3.pbm 4.pbm 5.pbm
```

The build uses the host C++ compiler, zlib and Docker. The five compressed pages must fit the tested 80 KiB budget. Keep the entire `tmp/pocket/a4/pages` folder private. The resulting `build/pages.bin` includes book content and the local SDK's display tables. Use it only with `load-ram` on the confirmed USB-connected A4. It leaves the SD rail alone and uses the panel's default VCOM without storing calibration.

The lower button advances and the upper button goes back. From page 1 press Next three times quickly, wait for page 4, then press Previous twice. Expect page 2. Compare the key timestamps, queue delays and completed pages on the console. A press outside the five-page sample logs an edge without a redraw. The program queues presses while the panel is busy. Once it is ready, the reader applies each press in order and draws only the resulting page. Power ends the test early. Otherwise it ends after 150 seconds. Check for the ROM prompt and exit as above.

For a timing comparison, add `--compare` after the argument separator and before the filenames. It displays the five frames twice, starting each pass with a full refresh and letting the panel power down before each turn. First it uses normal reader refresh, then FreeInk's fast UI refresh that holds unchanged black pixels. The third appearance of page 1 starts a 90-second manual test of the latter mode. The default manual test uses the faster differential mode. Use `--reader` to compare with the original reader mode. Check faint text and ghosting over many turns. Compare `ms` on pages 2 to 5. The total includes frame decompression, controller power-up, transfer, refresh and baseline update. The BUSY interval alone cannot tell when the page becomes legible.

Use `--replay` in the same position to build a six-second automated test instead. It supplies three Next presses and two Previous presses to the sampling task. The first three use the timing recorded during the physical test. Check that the key targets are 2, 3, 4, 3, 2. Expect to see 1, 2, 4, 3, 2 on the tested panel. Page 3 on the way forward can be skipped because two presses arrive during one refresh. Exit ROM as above. Rebuilding replaces the previous test image.

The device decompresses and displays one monochrome frame at a time. The Mac does the layout and font rasterization. This measures panel refresh and input behavior, excluding EPUB processing, antialiasing, progress tracking and sync.

### Antialiased text and page preparation

Capture three consecutive desktop pages with `--tones 256` and Retina off. Use the binary 552 × 768 `screen.pgm` files. Each command builds a different RAM test at `tmp/pocket/a4/pages-tones/build/pages.bin`, replacing the previous grayscale test. The same private handling and ROM recovery steps apply. The three compressed frames together must fit in 88 KiB.

```sh
mise pocket:a4:pages -- --tones 1.pgm 2.pgm 3.pgm
mise pocket:a4:pages -- --prefetch 1.pgm 2.pgm 3.pgm
```

`--tones` quantizes the same source pages twice. It shows pages 1, 2, 3, 2, 1 at three tones and then at four, powering down the panel between turns. After `GRAY manual`, use the side buttons to navigate and tap Power to switch tones on the same page. The number at the upper right shows the active setting. The manual pass starts at three tones, cleans the panel every twelfth change and ends automatically after 150 seconds.

`--prefetch` runs only the three-tone sequence and exits. It prepares each known transition before the timed turn. Compare `total` in milliseconds on the four `clean=0` turns with the automatic three-tone pass above. The separate `ahead_us` reports work moved earlier. This measures a cache hit with desktop-rendered pages. It excludes layout, rasterization, input latency and the cost of a wrong prediction.

The RAM test reconstructs the previous and next shades in strips because the usual PSRAM display history is unavailable. Only these two builds access the pinned FreeInk driver's internal grayscale routines. Four tones can require an extra lightening pass. Three tones reuse that pass's buffer to prepare a turn without another full frame allocation.

### On-device FreeType trial

Use a private UTF-8 plain-text passage with one paragraph per line and enough text for three pages at 20 px (about 3,600 characters of English prose). Start with one trusted static TrueType face. The RAM loader has to hold the program, font and passage together. Make a local subset with FontTools, retaining pair kerning. Keep the original font for the independent check.

```sh
dir=tmp/pocket/a4/text
mkdir -p "$dir"
pyftsubset "$font" --text-file="$passage" --no-hinting --layout-features=kern --output-file="$dir/subset.ttf"
mise pocket:a4:pages -- --text "$dir/subset.ttf" "$passage"
```

The build accepts up to 16 KiB of font data and 12 KiB of UTF-16 text. A smaller passage can help if the framebuffer allocation fails. Use the same private handling, RAM loading and ROM recovery procedure as above with `tmp/pocket/a4/pages-text/build/pages.bin`. Capture USB serial through `PAGES done`. The test takes about 33 seconds and needs no button presses. After recovery, run the following with the original inputs and captured log.

```sh
mise pocket:a4:check-text -- "$font" "$passage" "$log"
```

The A4 wraps text, draws glyphs using FreeType light hinting and caches their three-tone masks and kerning. It uses one 52,992-byte buffer twice per turn. The host independently renders full portrait frames from the original face, using the same pinned FreeType sources. It checks the text range and combined CRC of the two display planes for every frame. A match covers the data sent to the display. Inspect the physical screen separately for contrast and ghosting.

At each of 24 and 20 px, exclude the initial page after the white cleanup. Compare the four ordinary turns (2, 3, 2, 1) with the same turns prepared ahead. The panel powers down between turns. `layout_us` includes any new glyphs and kerning measurements. `high_crc_us` includes the first plane and its checksum. Both move outside `total_us` during the second pass, when the next page is known and the glyph cache is warm. The second plane is always generated during the turn. Heap and stack figures are bytes.

For the mixed Latin trial, surround emphasized words with paired asterisks in the passage. Supply a file containing the emphasized characters as `$emphasized`. The second subset has a 10 KiB budget. Include FreeType's Latin reference letters even when they never appear in italics. Omitting them changed the light-hinted rendering of Libron 0.33 on this A4. Compare with the original files to catch changes caused by subsetting.

```sh
pyftsubset "$italic" --text-file="$emphasized" --text='THEZOCQSLUfijkdbh uvxzoescnrpqgy0' \
  --no-hinting --layout-features=kern --output-file="$dir/italic.ttf"
mise pocket:a4:pages -- --text "$dir/subset.ttf" "$passage" "$dir/italic.ttf"
# After running the RAM test and capturing its log
mise pocket:a4:check-text -- "$font" "$passage" "$log" "$italic"
```

The fixture uses fixed line spacing, plain paragraphs and only single-unit UTF-16 characters. The mixed trial reserves a bit in the glyph key for the face and accepts characters below U+5800. It stops if a glyph is missing, a glyph exceeds its 32-pixel line, or the small fixed caches fill. A full reader still needs EPUB styling, fallback fonts, storage and input handling.

### Read-only EPUB and full fonts from the A4 card

This test is for the verified frontlit A4 with switched card power, a CW2015 and 8 MiB octal PSRAM. Use a trusted file backup of the same card for the host reference. Choose the ZIP member containing a chapter's body paragraphs. Supply five paths relative to the card root in book, regular, italic, bold, bold italic order.

```sh
mise pocket:a4:card -- "$copy" "$member" "$book" "$regular" "$italic" "$bold" "$bold_italic"
```

The build stays offline after SDK setup and never contacts a reader. It generates a private manifest of names, lengths and CRCs and uses Go's ZIP and XML libraries to extract an independent host reference. Keep `tmp/pocket/a4/card` private. In particular, `passage.txt` contains book text. The RAM image contains the manifest and no book or font data.

Use the RAM loading and ROM recovery procedure above with `tmp/pocket/a4/card/build/card.bin`. Leave USB storage disconnected. The image uses ESP-IDF's RAM startup with external memory enabled. The build prevents the startup flash unlock, compiles FatFs read-only, and checks for mapped flash segments and linked write APIs. The trial checks the gauge, touch controller, RTC and external RAM size before enabling the SD rail. It copies the five files to PSRAM, compares each against its expected length and CRC, then closes the card before rendering. Capture the entire serial log from startup through `PAGES done` and confirm USB recovery.

```sh
mise pocket:a4:check-text -- "$copy/$regular" tmp/pocket/a4/card/passage.txt "$log" "$copy/$italic"
```

The panel shows the same 18 frames as the embedded trial. The A4 then computes both display planes for every page of the selected chapter at both sizes in memory. The host verifies the page ranges and checksums of both sequences. The two bold files contribute to storage timing and memory use. This passage uses regular and italic faces.

This diagnostic accepts up to 4 MiB total and a single stored or deflated XHTML member up to 128 KiB. Use ASCII paths, UTF-8 Latin paragraphs and simple inline emphasis. Its limited parser skips headings and CSS and rejects entities in the text. Literal asterisks conflict with the host reference's style markers. It does not discover the spine, stream large files, change the card, or persist reading progress.

### Full-book navigation on the card

Pass `@book` in the member position to have the A4 discover the book's reading order. Use a trusted EPUB and the same card backup and RAM-only procedure as above. The build still takes the same five file paths. This mode opens the regular and italic faces only as the text requires them. It checks each opened font and extracted ZIP entry against its CRC. It checks the EPUB's size without scanning the entire archive for a whole-file CRC.

```sh
mise pocket:a4:card -- "$copy" @book "$book" "$regular" "$italic" "$bold" "$bold_italic"
# After the RAM run and USB recovery, check the captured serial log.
mise pocket:a4:check-text -- --book "$copy/$regular" "$copy/$book" "$log" "$copy/$italic"
```

The A4 reads the ZIP directory, container, package and optional NCX from the card. Each distinct NCX target file starts a group in spine order. Earlier material forms an opening group. Without an NCX each spine file starts a group. This trial needs at least two groups. It prefers a boundary between two multi-file groups for its seven displayed frames. The two most recent groups hold text and page offsets. The diagnostic then walks the book in both directions without more panel refreshes. It injects one failed ZIP payload read in software, verifies the visible page survived and retries. No buttons are required.

The host parses the original EPUB independently with Go's ZIP and XML libraries and lays it out with uncached FreeType at 24 px. It checks the group boundaries, styled text, every page offset, and both planes of each displayed transition. The reverse walk on the device must match the forward offsets. Check `NAV planned` for EPUB bytes requested and preparation time. Font I/O is logged separately. `display_us` excludes the initial white cleanup. Walk timings include deliberate scheduler yields.

The trial supports simple Latin paragraphs, headings, line breaks, a few named entities and italic text. Image-only documents get a placeholder. It does not apply CSS, render illustrations, split at fragment anchors, or interpret EPUB 3 navigation documents. A group must have visible content. The limits are 512 manifest items, 512 spine items, a 128 KiB ZIP directory, 128 KiB per compressed and expanded member, and 128 Ki UTF-16 units or 512 pages per group. The two-face cache holds up to 256 glyphs and 4,096 kerning pairs. Use only controlled inputs. This is a read-only timing and correctness diagnostic with scripted turns.

### Reading, offline replay and a USB round trip

Build one of these modes at a time. Each replaces the last card image. Use the same private inputs and RAM loader as above. Set the monitor to prefix each line with an RFC3339 timestamp including the time zone, a space, then the device message. Keep these logs private.

```sh
mise pocket:a4:card -- "$copy" @reader "$book" "$regular" "$italic" "$bold" "$bold_italic"
mise pocket:a4:card -- "$copy" @replay "$book" "$regular" "$italic" "$bold" "$bold_italic"
mise pocket:a4:card -- "$copy" @bridge "$book" "$regular" "$italic" "$bold" "$bold_italic"
```

- `@reader` uses the real side buttons. Power exits the test, and it times out after 150 seconds. The input task samples every 10 ms during refreshes. It applies queued turns in order and can skip drawing intermediate pages. Visits run from display completion to the sampled press. The log holds at most 64 visits in RAM, omits visits shorter than 3 seconds and caps each at 90 seconds.
- `@replay` injects seven turns and an exit into the same sampler, including a held button and a burst across a chapter boundary. Expect four visits on the test book. The program changes font size and walks the book to verify source positions. For each page the anchor is a spine index and an offset in the original body text, counting Unicode code points. The position survives merged documents, normalized spaces, emphasis and changes of page size. Image placeholders use element positions. The source map has a limit of 4,096 runs per group.
- `@bridge` also waits 30 seconds for a reply at `BRIDGE ready`. Have the monitor flush the capture, then invoke the live command below. Only on success, decode its single stdout line from hex and write the 24 raw bytes back over the open USB connection. Keep stderr separate. The command itself never opens a serial port. A slow first build may exceed the timeout, so run the offline check on a replay first.

```sh
# Complete replay or completed bridge capture
mise pocket:a4:handoff -- "$copy/$book" "$log"
# Only while the bridge is waiting
mise pocket:a4:handoff -- --live "$copy/$book" "$log"
```

The harness uses a temporary database and a loopback Shisho server. It independently checks source text against the original EPUB and round-trips positions through Shisho's CFI and XPointer support. It anchors the device clock to the monitor's timestamp at the end of input, then reconstructs each visit's start time. Old captures without a time zone use synthetic dates offline only. This is a test clock, subject to USB buffering. A standalone reader needs a reliable wall clock.

The scenario discards an upload acknowledgment, retries the same visits, simulates a newer phone position inside a page and marks the book finished. Duplicates must neither double the time nor reopen the book. The little-endian reply contains six 32-bit words for the fixture CRC, spine, offset, acknowledged visit count, completion flag and CRC of the preceding bytes. The device applies the position at both font sizes and clears the matching batch in RAM. After USB recovery, run the offline check again on the complete log. Expect `BRIDGE status=complete pending=0` and the matching `BRIDGE applied` position before success. This is a single trusted test batch. It provides no authentication, durable queue, book replacement handling or direct Wi-Fi sync.

Grayscale text planes go to the controller in wire order. The monochrome SDK path reverses rows during transfer. Check both against the asymmetric pixel test in `host_test.cpp` and inspect the physical display with USB at the bottom. Older text captures predating this correction used mirrored columns even when their checksums matched.

### Integrated read-only reader on the frontlit V1.1.7 A4

The native card modes below use the same five private inputs as `@reader`. They produce `tmp/pocket/a4/card-native/build/card.bin`. Each build replaces that image. Confirm its checksum and use only the RAM procedure above on the verified board. The build scans for known vendor assets and rejects flash and SD write APIs. It includes a pinned MIT touch program and reads the three verified local display banks from the original stock slot. It cannot run after that slot has been replaced.

- `@native-manual` and `@native-smooth` accept physical keys and single taps. They use monochrome and four-tone text respectively. The sensor midpoint divides previous from next for this calibration trial. Center or power exits. The 150-second limit is a diagnostic guard.
- `@native` runs the seven scripted turns, two sizes and whole-book source checks. `@native-bridge` adds the live USB exchange above. They compare fast monochrome turns with absolute grayscale during reflow.
- `@native-aa` repeats the bridge with four-tone text throughout. It uses the [independent gray pass](https://github.com/chromanaut/biblionaut/blob/d9b2265c3ff06c4fa693d0092e57a2247fc9a50b/hw/eegoreada4/waveforms.h) and applies the published 16-frame drive and two-frame rest to the verified local fast bank in RAM. The [MIT notice](../../../pocket/firmware/a4/LICENSE.gslx680) also covers the independently authored gray constants. No Gray3 tables are used.
- `@native-stress` adds 50 isolated forward turns and 50 reverse turns before reflow. Allow four minutes in the monitor. It waits for panel power-down, includes preparation in the timing, performs a full cleanup every tenth turn and verifies source anchors and frame checksums in reverse. These turns cannot add visits. Use the offline handoff command after completion to check the sequence and report latency. The USB log does not measure optical quality.

The touch task starts while the panel initializes. During replay it samples the real controller and counts contacts without injecting them into the key sequence. A successful idle test cannot establish coordinate accuracy or Home reliability. Measure long-session ghosting and perceived touch response separately.

## Persistent offline trip and authenticated retry

This separate, **SD-writing** diagnostic is specific to the backed-up frontlit V1.1.7 board and 30,720,000-sector FAT32 card. The RAM builds above stay read-only. The build task never opens USB or installs anything. The generated app is private and includes a card inventory, checksums and a test certificate. The default IDF flashing command would overwrite parts of the stock installation. Follow the backup and recovery checks below before considering any test in the unused slot.

Text-only snapshots keep the original SHR1 format. SHR2 uses reserved space in the 512-byte record for the current element ordinal and each visit's ordinal so adjacent images at the same text offset remain distinct. Readers must reject an unsupported record version. The USB bridge reply is still restricted to a text target.

For replay only, set these variables to absolute paths. No device, network password, TLS key or live LAN listener is needed. Use the exact original EPUB and a completed `@bridge` log from the same file, fonts and scripted run. With Docker running, use the following commands.

```sh
export SHISHO_A4_EPUB="/private/card/BOOKS/The Martian.epub"
export SHISHO_A4_LOG="/private/bridge.log"
export SHISHO_TRIP="/private/directory-containing-record.bin"
mise test:pocket:sync
```

The harness verifies a 512-byte snapshot against the original book, page starts and four visits. It submits the identical batch twice to a disposable Shisho database, checks the original session time and duration, and opens the resulting XPointer in KOReader. The harness simulates a newer phone position inside a page, then a host-generated Finished event. It repeats the old upload after each change, checks the original session count and verifies the KOReader sidecar. To compare CrossPoint's text mapper, also set `SHISHO_POCKET_MAPPER` to the absolute path of the host executable built by `crosspoint/build.sh`. That check replaces the spine index for the single-document shim and excludes image positions. It does not run CrossPoint's layout engine.

For a new live trial use a fresh private directory and OpenSSL 3. Point the build at a **copy** of the verified card, preserving the original relative paths. Supply the EPUB and four faces in regular, italic, bold, bold italic order.

```sh
umask 077
export SHISHO_TRIP="$(mktemp -d)"
mkdir "$SHISHO_TRIP/private"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -noenc \
  -subj /CN=trip.test -addext 'subjectAltName=DNS:trip.test' \
  -addext 'basicConstraints=critical,CA:TRUE' -days 2 \
  -keyout "$SHISHO_TRIP/private/key.pem" -out "$SHISHO_TRIP/server.pem"
openssl rand -hex 24 >"$SHISHO_TRIP/private/token"
openssl rand -hex 4 >"$SHISHO_TRIP/private/run"
mise pocket:a4:trip -- /private/card "BOOKS/The Martian.epub" \
  FONTS/Libron-{Regular,Italic,Bold,BoldItalic}.ttf
```

Only the public certificate goes into the isolated build directory. Inspect `tmp/pocket/a4/trip/firmware/build/card.bin` and its checksums. Keep all signing material and network settings out of the repository, command arguments and logs. Never provide a real Shisho credential to this image.

1. Set the original EPUB and log as above. For the live test only, set `SHISHO_TRIP_IP` to the host's private IPv4 address and run `./scripts/go-check.sh test -count=1 -v -tags pocket,koreaderharness -run '^TestPocketTrip$' ./tools/koreaderharness`. The listener accepts the trial's authenticated HTTPS POST on an ephemeral port. Shisho and its plugin authentication stay on loopback.
2. With a verified temporary installation and the USB volume unmounted, use a private serial monitor. Send `create <run-hex> <UTC-seconds>`. It checks the original inventory, creates a fresh directory named S followed by eight hexadecimal digits and runs the scripted reader. Each snapshot uses a new file, sync, close and readback. The sixth is deliberately short. Never pull power during a write.
3. After successful close, record the inventory CRC and reset independently. Send `recover <run-hex> <inventory-hex>`. Require generation 5, four visits and one pending upload. The run ID and inventory are supplied again on cold boot. The position and times come from SD.
4. Supply `ssid`, `key` and `token` privately over USB, then `target <IP> <port> <UTC-seconds>` and `go`. The first attempt uses an absent network. Timer wakes join the configured network, validate the test certificate and send the snapshot. The adapter commits before returning 503 and acknowledges the second identical request with the run ID and CRC. The shortened delays are for testing.
5. Check `status` and `check`, then independently reset and recover again. Require generation 6 and zero pending. Only then use `clean` to remove the seven verified test files and their directory. Check the original inventory again. Use `clear`, restore the original boot selection and unused slot, and verify the entire flash against the pretrial backup. Discard the temporary key and token. Keep the capture private.
6. A separate `battery` run requires USB, network settings and the target clock. Disconnect only after the armed message. The A4 settles for 20 seconds, sleeps for 120, then runs eight absent-network attempts and eight joins with six-second sleeps. It sends no HTTP requests. Reconnect after the bounded trial, collect `samples`, clear settings and restore as above. Set `SHISHO_A4_POWER_LOG` to the private capture for `mise test:pocket:a4`. A voltage and state-of-charge trace cannot measure current or energy per wake.

### Overnight battery comparison

The overnight modes are built and host-tested. They still need physical runs. Use two separate temporary trials starting at similar charge between 26% and 90%, with the same temperature and frontlight state. Each uses a fresh boot, no card operations and no network credentials. Disconnect after the armed response. Collect the samples after eight hours plus the initial 20-second settling period. After the final measurement the diagnostic checks for USB once a minute. Allow time for it to reconnect before requesting the report.

- `night-idle` sleeps for the full eight hours between baseline and final sample.
- `night-retry` attempts a randomized absent network at minutes 0, 15, 45, 105, 225, 345 and 465. Both modes end at minute 480. A low or invalid gauge stops the trial.
- Set `SHISHO_A4_NIGHT_IDLE` and `SHISHO_A4_NIGHT_RETRY` to the two private serial logs and run `mise test:pocket:a4`. The check rejects missing or mistimed wakes and reports the difference in gauge percentage points. Repeat with the order reversed before drawing conclusions. This isolates absent-network retries, excluding HTTPS, SD access and display refreshes.

## Before testing the full diagnostic

1. Record the A4 model, light option, firmware version, flash and PSRAM configuration, existing partition layout, and available recovery procedure. Confirm that the existing firmware can be recovered independently of a working application. Keep a verified, private backup of the original flash and a copy of the SD card. A full backup may contain credentials.
2. Take a stock baseline on battery. Measure wake time, button response, page refresh, idle drain and overnight sleep. Compare CrossPoint in a separate session after establishing a reliable return to stock. Its 2.1.0 A4 application exceeds each stock slot by 105 KiB and its partition map overlaps stock font storage.
3. Review the generated layout and the actual device's boot configuration before choosing a flash procedure. Stop if the hardware, boot restrictions, recovery path or layout are unclear. This prototype assumes an ESP32-S3 with 16 MB DIO flash and 8 MB octal PSRAM.
4. After a controlled installation, open the USB Serial/JTAG console at 115200 with local echo and session logging disabled. Send `status` after connecting. Deep sleep can disconnect USB. Reopen the console after waking. Use a spare SD card and keep the stock card aside.

## Preserve the stock firmware

Run `mise pocket:a4:tools` ahead of time. It installs esptool in this checkout's ignored Python environment. The steps below use [Espressif's flash read commands](https://docs.espressif.com/projects/esptool/en/latest/esp32s3/esptool/basic-commands.html). The verifier has been exercised with generated images and two independent flash reads from the test unit.

Use a data cable and the confirmed download mode procedure for this board revision. Close other serial clients. Compare the Mac's `/dev/cu.*` ports before and after connecting and set `PORT` to the exact new device path. From the checkout, check the device before reading flash.

```sh
esp=tmp/pocket/serial-tools/bin/esptool
"$esp" --chip esp32s3 --port "${PORT:?set PORT first}" --before no-reset --after no-reset --no-stub get-security-info
"$esp" --chip esp32s3 --port "${PORT:?set PORT first}" --before no-reset --after no-reset --no-stub flash-id
```

Stop if either check fails, the device is protected, the flash is not 16 MiB, or the recovery procedure is uncertain. Leave security settings unchanged. Keep the device in download mode between reads so the stock app cannot change its data. The following subshell creates a fresh private directory outside the checkout. Keep it and the SD card copy private, including after a failed check.

```sh
(
  set -eu
  umask 077
  mkdir -p "$HOME/.local/share/shisho/a4-backups"
  backup=$(mktemp -d "$HOME/.local/share/shisho/a4-backups/stock.XXXXXXXX")
  echo "$backup"
  for name in first second; do
    "$esp" --chip esp32s3 --port "${PORT:?set PORT first}" --baud 460800 \
      --before no-reset --after no-reset read-flash 0 ALL "$backup/$name.bin"
  done
  mise pocket:a4:verify -- "$backup/first.bin" "$backup/second.bin"
  cd "$backup"
  shasum -a 256 first.bin second.bin > SHA256SUMS
)
```

Compare the printed partitions with the diagnostic build's layout before considering any installation. The verifier expects a bootloader at zero, an ESP-IDF table with a checksum at `0x8000`, non-overlapping partitions and at least one ESP32-S3 application with valid checksums. It accepts unused OTA slots. An unfamiliar layout needs manual review. Matching files cannot prove two independent reads, identify the selected boot slot, verify user data, or demonstrate a working restore. Keep a second private copy on separate storage and run `shasum -a 256 -c SHA256SUMS` there.

To compare a build offline, set `backup` to the private backup directory and run the following from the checkout.

```sh
build=tmp/pocket/a4/build
mise pocket:a4:verify -- "${backup:?set backup first}/first.bin" "$backup/second.bin" \
  "$build/partition_table/partition-table.bin" "$build/shisho-a4.bin"
```

This also requires the original sequence-one VALID boot record and an erased second record. It checks the complete table against the backup, the first app's integrity, the second slot's alignment, size and uniform empty contents, and the candidate image's checksum and mapped ESP-IDF descriptor signature. It cannot tell whether the live device has changed, the bootloader will accept the build, or rollback will work.

## Board checks

The [FreeInk board notes](https://github.com/Free-Ink/freeink-sdk/blob/f588436f25c226d4d9e9de53ab042d1871a885ac/docs/eego-a4-support.md) describe two uses for GPIO6. A responding CW2015 selects switched SD power. A silent gauge leaves the profile unknown. In that case the panel and SD probes stay off. After independently identifying the board, send `legacy` for GPIO10 battery sensing or `switched` for active-low SD power. A missed probe alone cannot identify a legacy board. The selection lasts through deep sleep until a cold reset. The diagnostic does not read or rewrite the stock NVS profile.

| Action | Expected observation |
| --- | --- |
| `status` | USB reports reset or wake, profile, millivolts, charge pin, peripherals, heap, largest internal block and stack headroom. A confirmed profile with PSRAM also shows a monochrome test screen. |
| `sd` | Initializes the card on its own SPI bus and reads sector zero. It never mounts a filesystem, formats the card or prints the sector. |
| Power while awake | Refreshes the status screen on a recognized board. Check orientation, clipping and ghosting. |
| Down or `sleep` | Sleeps until Power, with no scheduled retry. Use this for the baseline. |
| Up or `timer` | Sleeps for 15 seconds, wakes once without a panel refresh or radio, then sleeps until Power. Wait at least 20 seconds before pressing Power. Check `timer_wakes` increased by one and `last_timer_ms` is close to 15000 plus boot time. |

The RTC, touch and frontlight fields report I²C responses only. A device in reset may not respond. These checks do not validate clock accuracy, touch coordinates, Home, lighting or BLE. This image never uploads touch firmware or writes the battery profile. The screen stays unchanged on a timer wake. Use the USB counters and external current measurement on battery to confirm what actually happened.

## Bounded retry test without credentials

On a confirmed switched-power A4 running the separate diagnostic, capture one session with a fresh boot and an empty trial. Send `status`, check that the profile is switched and the battery has charge, then send `bench`. Never enter real credentials. A successful attempt to contact a random absent access point would be unexpected. The test uses no SD commands.

The first two attempts try to associate with randomized absent networks. Only a real disconnect event counts as `-1`. Setup failures and timeouts fail the test. The last two attempts use the same HTTP client with a listener bound to the device's loopback address. It verifies the synthetic visit ID and 37-second duration before replying with HTTP 503, then HTTP 204 on the next boot. The radio stays off for those two requests. There is no traffic to Shisho or a LAN server. This tests retained state, backoff and HTTP handling. It cannot establish that a real network reconnects or deduplicates visits.

Leave the reader alone through the 10, 20 and 40 second waits. USB disconnects during sleep. The test stops at the console on success or an unexpected result. Reconnect and send `status` once to print the retained report, then `clear`. Check the capture with the following command. It accepts optional monitor timestamps, checks the order and results of all four attempts and expects three wakes, an empty queue and consistent timings. The allowance covers 500 ms early to 3 seconds late including startup time.

```sh
SHISHO_A4_BENCH_LOG="$(realpath "$log")" mise test:pocket:a4
```

## Simulate a trip home

Use an isolated 2.4 GHz WPA2 test network and a disposable passphrase. This bench-only receiver speaks plain HTTP. It accepts one specific synthetic 37-second event shape. It has no Shisho credentials, books or access to reading history. A successful response means this test receiver accepted the event. Production sync needs authenticated HTTPS and durable acknowledgments.

1. Run `mise pocket:receiver --ip <computer-private-IPv4> --drop-first` on the computer. It picks an available port and displays the `target` command. Keep the process running so its in-memory duplicate check survives retries. Stop it with Ctrl-C after the trial.
2. On the A4 serial console, send that `target` line, then `ssid <test network name>` and `key <test passphrase>`. Use 8 to 63 bytes for the passphrase. The firmware keeps these in RAM retained during deep sleep, outside the firmware image. Avoid using real network credentials.
3. Make the test network unavailable to the A4. Send `trial 15`. The probe creates one event ID, attempts to send immediately, and sleeps. Restore the network while the A4 is asleep. Leave it untouched. A failed upload schedules retries after 15, 30, 60 and 120 seconds in this accelerated run. Use `trial 900` for the proposed 15, 30, 60 and 120 minute schedule.
4. The receiver records the first arrival and responds with HTTP 503 to simulate a lost acknowledgment. The next attempt should reuse the same ID, log `duplicate=true unique=1`, and get HTTP 204. The device then sleeps without a timer. Confirm no further request or radio wake occurs. Press Power and check `pending=0` and the retained attempt count. Power can itself retry a pending visit, so observe the receiver before pressing it.
5. Repeat without `--drop-first` and compare against the no-timer baseline. Record time to reconnect, energy per failed attempt, lowest free internal RAM, largest contiguous block and whether the display flashed. USB power can mask battery behavior.
6. Send `clear` after testing to forget the trial and network settings. A cold reset loses this synthetic queue. The production reader will need persistent history on storage.

For bench runs the starting interval is 10 to 7200 seconds. Retries stop after four scheduled wakes, a successful acknowledgment, an unavailable battery reading, a gauge reading at or below 15%, or a legacy ADC estimate below 3800 mV. These are experimental cutoffs. A paused visit stays pending. Use `retry` after correcting the cause. A new trial cannot replace a pending visit. `clear` intentionally discards it. The manual timer and sleep controls run separate tests and override scheduled retries.
