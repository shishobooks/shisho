#!/usr/bin/env bash
# Compile only. The upstream demo attempts automatic pairing on boot.
# Keep the image in the disposable container and never send it to a reader.
set -euo pipefail
image=espressif/idf:v5.5.5@sha256:a9231d0697ab8f7517cc072e93b7c83e04907bfbfba80b6440d7dbbf90665cf2
docker run --rm --network=none --cpus=4 -v "$PWD/pocket/reader:/common:ro" \
  -e IDF_COMPONENT_MANAGER=0 -e IDF_TARGET=esp32s3 "$image" bash -euc '
  set -o pipefail
  cd "$IDF_PATH/examples/bluetooth/esp_hid_host"
  xtensa-esp32s3-elf-g++ -std=c++17 -Os -Wall -Werror -x c++ -include /common/reading.h \
    -c -o /tmp/turn.o - <<< "int direction(pocket::Turner& t,unsigned page,unsigned usage){return t.report(page,usage);}"
  idf.py build | tail -14
  grep -E "^CONFIG_(IDF_TARGET|BT_ENABLED|BT_BLE_ENABLED|BT_CLASSIC_ENABLED|BT_BLUEDROID_ENABLED|BT_HID_HOST_ENABLED)=" sdkconfig
  idf.py size | tail -24
'
