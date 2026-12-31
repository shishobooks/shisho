# A4 updates and recovery

This is an engineering experiment for the backed-up frontlit A4 V1.1.7. It exercises the real second-stage bootloader in Espressif's ESP32-S3 QEMU machine. It has no installer. **Do not flash the emulator image, a merged image or the generated partition table.** All build and test tasks here run without access to USB.

## Recommended architecture

Keep an independent reader in the main Shisho repository. Build the embedded target on ESP-IDF. Make the desktop and headless harness drive the same portable C++ code for navigation, formatting, source anchors, visit timing, journal recovery and synchronization decisions. Keep device pairing, permissions, copy identity, translation across editions and session aggregation in Go on the server. The desktop harness must continue to work without embedded tooling.

| Boundary | Shisho owns | Reuse |
| --- | --- | --- |
| Reader core | Reader, Publisher and Custom styles, chapter grouping, stable source locations, bounded caches and input actions | FreeType and selected FreeInk font and book components after memory and license checks |
| Device | Power policy, sleep and wake, page keys, touch mapping, display modes, frontlight and accessible navigation | ESP-IDF drivers, FreeInk board definitions, SPI bus and selected UC8279C code |
| Storage | Per-book checkpoints, immutable pending visits, acknowledgment, recovery, compaction, atomic book replacement | FatFs on the existing SD card. Keep the stock NVS, fonts and filesystem private to stock |
| Network | One paired Device, versioned native protocol, conflict prompts, retry schedule and original reading timestamps | ESP-IDF Wi-Fi and TLS. Use platform credential storage only after defining an isolated store. The test adapter and USB clock are temporary |
| Compatibility | Shisho's OPDS and KOReader paths, with upstream clients in separate host tests | Installed CrossPoint and CrossInk. Never infer measured visit history from a percentage update |
| QA | Deterministic clocks, network failures, replay captures, actual displayed text, corrupted storage and boot tests | SDL desktop, actual KOReader in Docker, ESP32-S3 QEMU and physical A4 checks |

The prototypes currently share some timing and input logic. The desktop and A4 layout engines and their journals are still separate. Consolidate one behavior at a time using golden source locations, event batches and crash traces. The reference reader should still work offline with ordinary local books. Keep hardware-specific code out of the journal and sync engine. Other boards can provide different display, storage and sleep implementations. Android readers can reuse the Shisho app and server contract without an ESP32 port.

Pin FreeInk by revision and archive digest. Keep the SDK external. The [build](build.sh) stages just the board definitions, bus, compatibility headers and driver it needs. Review the driver changes and rerun the asset scan and boot suite before upgrading. Contribute an injectable table source and explicit display capabilities upstream if practical. There is no reason to maintain an entire firmware fork for this adapter. The [reader core and input adapter](../../../../pocket/README.md) live in the main repository. Keep experiments and test-only boot logic here.

## Display without bundled stock tables

The [loader](main/banks.cpp) can read three small ranges relative to the original stock app or verify a local copy in a Shisho slot. The emulator verified the full and fast banks (245 bytes each) and the absolute four-gray bank (210 bytes) against the known SHA-256 digests. No scan of arbitrary flash, network request or export of the user's stock app is needed. Select the exact board and installed version at preflight. The loader also requires the expected slot boundaries and all three digests. Any mismatch means no display access and no trial confirmation. Digests for data identification cannot authenticate a release.

The fast three-tone text path uses a fourth, different transition table. A complete byte match was absent from this stock copy. The lab removes both transition loaders and traps accidental use. The production adapter must hide unsupported overlays before entering the driver. Use black and white for text and test the absolute four-gray route for images. Evaluate a three-level palette through absolute mode separately. Absolute mode performs extra clearing refreshes. Its timing will differ from the earlier three-tone prototype. No table should be guessed or driven on glass based on an approximate match.

The unconfirmed [panel probe](main/panel.cpp) verified all three banks from stock, rendered an arrow and a moving square, and returned the panel to sleep. With USB power, one full refresh took 1,949 ms and each fast refresh took 799 ms. BUSY returned to idle after each refresh. We still need visual confirmation, real text, absolute grayscale and repeated ghosting checks. See the [distribution review](../../redistribution.md) for the difference between leaving tables on the device and obtaining permission to ship them.

## Reproduce the boot experiment

Use the private directory produced by the [backup procedure](../README.md#preserve-the-stock-firmware). Keep it outside git. QEMU uses disposable copies of the bootloader, partition table, boot records and application slots. NVS, fonts, SPIFFS, SD files and original crash data never enter the test volume. Test commands occupy a synthetic data partition. The original files stay on the host.

```sh
SHISHO_A4_BACKUP="/absolute/path/to/private/backup" mise test:pocket:boot
```

The test requires the two matching reads, the known bootloader and stock slot hashes, the exact build table, a valid stock selection and an empty second slot. The [harness](../../preflight/lab_test.go) distinguishes stock and Shisho by executed entry addresses in the instruction trace. For two Shisho images that can share an entry address it checks the running partition, boot state, staged bytes and integrity of the active slot. Entry into stock proves the loader selected it. QEMU cannot prove that the stock UI finished starting or that the A4's panel, power latch or USB connection work.

For build-only checks, use `mise pocket:a4:native` for the emulator or `mise pocket:a4:native -- trial` for the separate unconfirmed USB probe. The latter reports the pending flag and table validation status, then restarts after about 12 seconds. Neither task installs firmware. The physical probe has no acceptance path, SD access, Wi-Fi setup, or display initialization. The test rejects linked OTA acceptance, update or selection APIs in that image.

## Installation, updates and removal

Use both 5 MiB application slots for Shisho. Keep the original second-stage bootloader, partition map and private data partitions. The loader selects one application from the OTA records at startup. There is no ordinary user choice between the two. Do not change eFuses or disable ROM download access.

1. **Install by USB.** Check the board, loader, stock app, layout, selectors, panel data, power and unmounted storage. Require two matching private reads and verify the exported backup against the device. The owner needs this file to return to stock. It may contain credentials. Keep it off the reader and out of server uploads. Verify the release signature and target. Write only to the known empty second slot, verify the image and display data, then select it as NEW. Reject unknown or occupied slots.
2. **Trial boot offline.** The loader marks the candidate PENDING_VERIFY. Start a watchdog and check memory, display, input, local storage and journal recovery before confirming through ESP-IDF. Do this before sleeping. A reset during trial rolls back to stock on the first installation or the previous confirmed Shisho version on subsequent updates. Preserve the older reader's ability to open settings and replay unsent visits. Defer incompatible migrations.
3. **Update over Wi-Fi.** Check the signed manifest, board, image size, battery and recovery prerequisites before erasing anything. Stream over HTTPS to the inactive slot. Verify the complete signed image and its local data before changing boot selection. Never erase the running image. **Stock ceases to be a fallback as soon as the first update starts erasing it**, even if that download fails. The running Shisho release remains usable. A confirmed release that fails later needs a separate escape path.
4. **Return to stock by USB.** Require a host recovery tool that works even if the reader cannot start. Validate the original backup against this device and layout. When a working Shisho app is available, preserve a bootable copy in the second slot before rewriting the first. With neither app usable, keep the board in ROM download mode throughout recovery. Restore and verify the original first slot, restore stock boot selection, then check stock startup before clearing the remaining Shisho slot. Preserve unrelated data and the SD journal. A settings reset cannot reinstall missing firmware. Other firmware may require its own installer and partition layout.

### What the experiments cover

On the frontlit V1.1.7 unit, the unconfirmed USB probe reported PENDING_VERIFY and validated all three banks without powering the panel. After its deliberate restart the second record was ABORTED and the original stock record was intact, before host restoration. Restoring the temporary sectors gave a byte-for-byte match of all 16 MiB to the pretest read. This checks the rollback decision. It does not verify a working UI or a rescue with both apps broken.

The emulator and physical update probe reserve the last 4 KiB of each Shisho slot for a private copy of the 700 bytes provisioned from this device. This leaves at most 5,238,784 bytes per complete application image, including signatures and padding. Each candidate needs a verified copy before selection. This experiment assumes the same three known banks on every update. It does not establish permission to copy them or enable the missing Gray3 mode.

Two distinct emulator builds exercise the IDF OTA write, select, confirm and rollback calls. The VM supplies a synthetic download in place of stock font storage. Commands occupy the empty crash partition. Both substitutions are strictly for the emulator. The tests inject damaged local data, abort a partial transfer, reset an unconfirmed release, repeat the update and rehearse restoration from the original app and boot records. ESP-IDF [clears the inactive boot record when staging begins](https://github.com/espressif/esp-idf/blob/v5.5.5/components/app_update/esp_ota_ops.c#L189-L208). The interrupted transfer must leave the active record intact and the partial slot unselected. No physical stock slot is overwritten. No wireless update client, signing service or USB installer ships here.

### Signed HTTPS delivery

The [network probe](main/https.cpp) uses ESP-IDF's HTTP client, TLS, the [shared download loop](main/download.h), the [signature verifier](main/release.h) and the actual OTA functions. QEMU supplies a virtual Ethernet adapter. The [test origin](../../preflight/testdata/serve.go) listens on loopback inside the same container with external networking disabled. The two ephemeral keys are independent. Only the TLS private key enters that container. The release signer runs on the host.

The fixed lab header signs the frontlit board and layout identifier, version, byte count and SHA-256 of the image using P-256 and SHA-256. The client checks the TLS identity, status, signed target, version, size and response length before erasing. It streams 2 KiB chunks and checks the digest, IDF image validation and display data before selecting the candidate. The [suite](../../preflight/https_test.go) also checks redirects, untrusted TLS, a different signing key, stale versions, the wrong board, excess size, truncation, changed bytes and a signed but invalid ESP image. The success case reboots and confirms the candidate.

The synthetic clock and injected public keys are for the lab. Real releases require pinned trust anchors, key rotation, version checks against the running build and a trustworthy clock. Keep the test command channel and unsigned local fixture out of any release. The signed candidate is another diagnostic. This test establishes one authenticated upgrade, without Wi-Fi hardware, power checks or a production release service.

### RAM verification on the physical A4

Use `mise pocket:a4:ram -- --signed` to build a pure RAM verifier. It never selects or writes an application. Generate a fresh public test key and three packets after the emulator update build exists.

```sh
dir=$(mktemp -d)
SHISHO_A4_USB_FIXTURE="$dir" ./scripts/go-check.sh test -count=1 -tags pocketqemu -run '^TestUSBReleaseFixture$' ./tools/pocketprototype/preflight
go build -o "$dir/verify" ./tools/pocketprototype/preflight
```

Use only the [RAM loading procedure](../README.md#usb-recovery-check-on-a-confirmed-frontlit-a4) for the identified device with the signed probe from `tmp/pocket/a4/ram-signed/build`. The probe expects a raw, no-echo USB serial stream. Connect the input and output of `"$dir/verify" --stream-fixture "$dir/cases.bin"` to that stream before the key prompt. The host waits for each requested chunk and stops at an unexpected response. The test key is provisioned via the same USB session, so this measures verification behavior and memory only. The probe waits 30 seconds after the result for a separate ROM recovery check.

On the frontlit unit the verifier rejected a different signer, rejected a damaged payload and accepted all 199,712 bytes of the intact application. Minimum free heap was 289,768 bytes in this RAM build. The 31-second transfers include the intentionally paced serial loop. They do not predict Wi-Fi throughput. The host entered ROM during the wait in 0.588 seconds. The bootloader, partition table, boot records and first sector of the stock application matched the backups. USB returned after a watchdog reset.

### Wi-Fi verification without installing a download

`mise pocket:a4:native -- wifi` builds a separate [unconfirmed probe](main/wifi.cpp). Installing the probe itself requires a temporary second-slot flash write and a boot record. The build and emulator tests perform neither operation on physical hardware. The build checks that it has no linked OTA staging, acceptance or boot selection functions. The probe uses the shared HTTPS loop with a sink that discards chunks as it hashes them. It accepts only the expected pending state, stock display data and a private IPv4 destination. It disables persistent Wi-Fi configuration and calibration storage.

The [private origin](../../preflight/wifi_test.go) runs on loopback during the host test. It checks the session token, serves a release with the wrong signer, a damaged download and a valid image, then rejects further requests. For a separately authorized test, `TestWiFiTrial` requires both `SHISHO_A4_WIFI_BIND` (a private address on the host) and `SHISHO_A4_WIFI_CONFIG` (a new file in a private directory). It expires after four minutes. The generated 1,320 bytes are a temporary endpoint, two public keys in certificate and PEM form and a session token. Keep that file private. The origin does not receive the Wi-Fi credentials.

After the probe prints `WIFI ready 1416`, a private USB controller must send the SSID and WPA2 passphrase in 32 and 64 byte zero-padded fields followed by those 1,320 bytes. Keep credentials out of arguments, logs, firmware, test captures and retained state. The three expected outcomes are signature rejection, digest rejection and successful verification. Check the actual serial results, reset without confirmation, inspect the selector and restore the temporary sectors against a fresh pretrial read. The emulator test proves entry and rollback after an external reset. It cannot exercise the radio.

The frontlit V1.1.7 A4 completed all three cases against a temporary HTTPS server on the LAN. The measurements below cover each request through verification and client cleanup. They exclude association and boot. Each case ran once on USB power.

| Release | Observed outcome | Elapsed | Minimum free heap so far |
| --- | --- | ---: | ---: |
| Different signer | Rejected signature | 1,160 ms | 241,684 bytes |
| Damaged final byte | Rejected digest | 1,813 ms | 230,144 bytes |
| Intact 199,712-byte app | Verified digest and signature | 1,766 ms | 230,144 bytes |

The original loader marked the unconfirmed probe ABORTED before host restoration. After restoring the second selector and the 195 affected application sectors, the full 16 MiB readback matched the pretrial snapshot byte for byte. USB reconnected after reset. The physical test discarded the downloads as it hashed them. These measurements exclude flash writes and cannot predict total update time or battery cost.

### Physical update and rollback

The [two-slot experiment](main/live.cpp) uses the same [staging checks](main/cycle.h) as QEMU. `mise pocket:a4:native -- live` builds three distinct versions. **These are destructive lab images if provisioned on hardware.** There is no automated device installer. Only this explicit USB build links OTA writes and confirmation. Keep the host recovery tool, USB credentials, backups, and local display data private.

The original loader started version 1 in the second slot. An ephemeral USB session supplied the temporary HTTPS origin, public verification keys and Wi-Fi credentials. Version 1 checked the local banks, connected, confirmed itself and installed version 2 over Wi-Fi in the first slot. A second volatile session allowed version 2 to confirm and install version 3 in the other slot. Version 3 deliberately restarted without confirming. The loader returned to version 2 without host intervention. Its record was VALID and version 3 was ABORTED. The host verified both downloaded 809,344-byte applications and both private 700-byte banks by readback.

The two requests took 8,384 and 8,663 ms through selection, excluding boot and association. Minimum reported free heap was 224,864 bytes. These numbers are from one USB-powered frontlit V1.1.7 A4. The lab requires connectivity to proceed with the experiment. A product must confirm offline after local health checks, avoid retrying a failed release automatically, and use its own clock and trusted keys.

For restoration, the host first verified a bootable alternate in the second slot, restored the changed first-slot sectors, compared the entire first slot, restored the original boot records and returned the second slot to its previous contents. All 16 MiB matched the fresh pretrial read before restart. No bootloader, partition table, SD card, device settings or eFuse edits were part of the procedure.

### Independent touch program

`mise pocket:a4:ram -- --touch` builds a volatile controller test. The [assembly step](../../touch.sh) checks both the source archive and the packed output. `mise pocket:a4:native -- panel` combines this path with a display check in an unconfirmed build. Both use the [v0.2.1 protocol](https://github.com/chromanaut/gslx680-lab/tree/v0.2.1) and [MIT notice](../../../../pocket/firmware/a4/LICENSE.gslx680). Avoid touching the panel during baseline acquisition.

The first combined test failed the touch check. A RAM-only run that waited for signature 0x47534C47 measured 13 scans in 250 ms. A single burst gave 226 consistent samples out of 250. With up to four bursts per sample, all 250 were consistent and advancing, with 57 retries. Both runs were idle. Validate real taps, Home, repeated wake and cold power-on separately. The [host tests](../../../../pocket/firmware/a4/press_test.cpp) exercise gesture cancellation and Home edges.

### Rehearse removal offline

```sh
mise pocket:a4:verify -- --rehearse-stock "$backup/first.bin" "$backup/second.bin" "$snapshot"
```

Supply a full 16 MiB snapshot of the same unit. The [rehearsal](../../preflight/recovery.go) accepts an unreadable application in each slot, checks the loader and table against the verified backup pair and applies changes to a memory copy only. It restores differing first-slot sectors, verifies the entire slot, then restores the two boot records. It leaves the second slot and private data alone. The tests cover a disconnected writer, incorrect readback, resumption and an already restored image. Only the host model simulates erasure and writes. QEMU independently checks that the recovered image enters stock.

The model assumes the right backup and an accessible ROM. Matching layouts cannot identify the owner of a flash dump. QEMU printed the ROM download prompt but esptool could not synchronize over its virtual UART. On the physical device, [a RAM probe](../ram/main/stall.cpp) disabled CPU 0 interrupts for up to four seconds. The host reached the ROM in 526 ms. A second RAM load in the same connection lost its serial response. Resetting that individual USB device on the Mac restored communication. Two independent repetitions, each starting from a normal restart, reached ROM in 498 and 495 ms and verified the loader, partition map, boot records and stock header.

This demonstrates [hardware USB Serial/JTAG recovery](https://docs.espressif.com/projects/esp-idf/en/stable/esp32s3/api-guides/usb-serial-jtag-console.html) while USB remains available. It does not cover remapped USB pins, power loss or two damaged physical apps. No external button sequence for GPIO0 has been verified. Never deliberately corrupt both physical slots to test recovery.

## Release gates

- Verify the screen and buttons after rollback and recovery when USB is unavailable. Prove recovery before overwriting stock. Establish a documented way into [ROM download mode](https://docs.espressif.com/projects/esptool/en/latest/esp32s3/advanced-topics/boot-mode-selection.html) for this enclosure. Stock firmware may change its own settings when it runs.
- The [read-only card trial](../README.md#integrated-read-only-reader-on-the-frontlit-v117-a4) exercises real fonts with the local panel path. Confirm optical quality. Validate the independent touch program, Home, frontlight and gauge after loss of power. Keep button navigation complete.
- Pin and authenticate release artifacts. Inventory linked code, binaries and notices, audit source archives and keep private backup bytes out of all distributions. Obtain a rights review for device-local access and any remaining stock-derived data.
- Exercise the final reader, its watchdog and an actual host installer through disconnects, failed writes, full SD, a newer stock build and a failed post-confirmation boot. The emulator checks boot behavior, not flash wear or electrical failures.

References include [Espressif's OTA state machine](https://docs.espressif.com/projects/esp-idf/en/v6.0.1/esp32s3/api-reference/system/ota.html), the [v6.0.1 bootloader selection code](https://github.com/espressif/esp-idf/blob/v6.0.1/components/bootloader_support/src/bootloader_utility.c#L395-L451) and the [ESP32-S3 QEMU guide](https://github.com/espressif/esp-toolchain-docs/blob/main/qemu/esp32s3/README.md).
