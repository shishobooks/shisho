# Bluetooth page turners on the A4

Start with Bluetooth Low Energy remotes that use [HID over GATT](https://www.bluetooth.com/wp-content/uploads/Files/Specification/HTML/hogp-v1-1_1755558551/HOGP_v1.1/out/en/index-en.html). The reader acts as the HID host. Do not assume a product advertised as a page turner sends keyboard events. A mouse, a camera shutter, a proprietary remote and a motorized screen tapper can behave very differently.

## What we verified without a board

Run `mise test:pocket:ble` with the same Docker image used for the A4 diagnostic. It cross-compiles the [portable button handler](../../../pocket/reader/reading.h) and separately builds Espressif's [HID host example](https://github.com/espressif/esp-idf/blob/master/examples/bluetooth/esp_hid_host/README.md) from ESP-IDF 5.5.5 for ESP32-S3. The build enabled BLE with Bluedroid. The standalone example reported 768,081 bytes of image content and 106,051 bytes of linked DIRAM. These figures include the example's other code and exclude runtime allocations. Measure the incremental cost in a reader build before choosing a stack.

The build discards the example image. It scans and connects automatically and logs input reports. Neither behavior belongs in the reader. Pair only a device the user selects while in pairing mode. Keep a forget action, persist the bond, and avoid logging keystrokes.

## Input contract

The example's `ESP_HIDH_INPUT_EVENT` supplies a report map index, report ID, usage category and bytes. The adapter still needs to decode the paired device's report descriptor. Pass each decoded usage and a release to the portable handler. A report ID or a bitmap of pressed buttons is not a key code. Use the [HID Usage Tables](https://www.usb.org/sites/default/files/hut1_5.pdf) for usage IDs.

| Usage page | Next | Previous |
| --- | --- | --- |
| Keyboard (7) | Page Down (78), right (79), down (81), space (44) | Page Up (75), left (80), up (82) |
| Consumer (12) | Volume up (233), next track (181) | Volume down (234), previous track (182) |

These are suggested defaults. `--reverse-turner` flips them. `hid 7 78` followed by `hid 7 0` simulates a press and release in the headless reader. Repeated reports from a held key produce one turn. Unknown keys and input while asleep or in a panel have no navigation effect. Test with `mise test:pocket`. SDL mouse and keyboard events remain independent of this injection path.

## Hardware pass

1. Record the hardware and remote models, firmware versions and battery state. Start with the remote off and measure baseline page-turn latency and sleep current.
2. Pair a keyboard-style remote and a consumer-control remote separately. Record the descriptor, report IDs, usage pages and release behavior for the test buttons only. Check custom mappings, reversed direction, a held button and two deliberate rapid presses.
3. Put the reader to sleep, wake it with its own button and verify reconnection. Test turning the remote off and on, leaving range, restarting and forgetting the bond. Do not promise remote wake from deep sleep before measuring it.
4. Turn pages during a Wi-Fi retry and a verified HTTPS transfer. Measure latency, missed and duplicate presses, minimum free internal memory and largest contiguous allocation. Check exactly one visit per real turn in Shisho.
5. Compare current while disconnected, paired and idle, actively turning pages and asleep. Investigate a scan timeout and a reconnect budget before enabling automatic reconnect. Confirm Wi-Fi-only sleep retries do not start the Bluetooth stack unnecessarily.
