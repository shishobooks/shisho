#!/usr/bin/env bash
# No USB, network, stock data or writable source tree in the build container.
set -euo pipefail
out="$PWD/tmp/pocket/a4/ram"
recovery=OFF
signed=OFF
stall=OFF
touchProbe=OFF
if [[ ${1:-} == --recovery && $# == 1 ]]; then
  out+=-recovery
  recovery=ON
elif [[ ${1:-} == --signed && $# == 1 ]]; then
  out+=-signed
  signed=ON
elif [[ ${1:-} == --stall && $# == 1 ]]; then
  out+=-stall
  stall=ON
elif [[ ${1:-} == --touch && $# == 1 ]]; then
  out+=-touch
  touchProbe=ON
  mkdir -p "$out"
  if [[ ! -f "$PWD/tmp/pocket/a4/touch.bin" ]]; then bash tools/pocketprototype/touch.sh; fi
  cp "$PWD/tmp/pocket/a4/touch.bin" pocket/firmware/a4/{touch.h,press.h,LICENSE.gslx680} "$out"
  echo "e8bb0a02196e87552b1972ec6edb425032e7e41e27b14cc7e46de3879b525e32  $out/touch.bin" | shasum -a 256 -c -
elif (( $# )); then
  echo "usage: mise pocket:a4:ram [-- --recovery|--signed|--stall|--touch]" >&2
  exit 2
fi
mkdir -p "$out"
image=espressif/idf:v5.5.5@sha256:a9231d0697ab8f7517cc072e93b7c83e04907bfbfba80b6440d7dbbf90665cf2
docker run --rm --network=none --cpus=4 -v "$PWD/tools/pocketprototype:/src:ro" \
  -v "$out:/out" -w /src/firmware/ram -e IDF_COMPONENT_MANAGER=0 -e RECOVERY="$recovery" -e A4_SIGNED="$signed" -e A4_TOUCH="$touchProbe" -e A4_STALL="$stall" "$image" bash -euc '
    set -o pipefail
    rm -f /out/config /out/SHA256SUMS
    defaults=sdkconfig.defaults
    if [[ "$A4_TOUCH" == ON ]]; then
      echo CONFIG_FREERTOS_HZ=1000 >/out/touch.defaults
      defaults="$defaults;/out/touch.defaults"
    fi
    if [[ "$A4_STALL" == ON ]]; then
      echo CONFIG_ESP_INT_WDT_TIMEOUT_MS=6000 >/out/stall.defaults
      defaults="$defaults;/out/stall.defaults"
    fi
    idf.py -D SDKCONFIG_DEFAULTS="$defaults" -B /out/build -D SDKCONFIG=/out/config -D A4_RECOVERY="$RECOVERY" build | sed "/Project build complete/,$ d"
    grep -qx CONFIG_APP_BUILD_TYPE_PURE_RAM_APP=y /out/config
    grep -qx CONFIG_APP_BUILD_TYPE_RAM=y /out/config
    if [[ "$A4_STALL" == ON ]]; then grep -qx CONFIG_ESP_INT_WDT_TIMEOUT_MS=6000 /out/config; fi
    cd /out/build
    test ! -e bootloader/bootloader.bin
    test ! -e partition_table/partition-table.bin
    esptool.py --chip esp32s3 image_info --version 2 a4-probe.bin | tee /out/image-info.txt
    grep -q "Chip ID: 9 (ESP32-S3)" /out/image-info.txt
    grep -q "Checksum: .* (valid)" /out/image-info.txt
    grep -q "Validation hash: .* (valid)" /out/image-info.txt
    if grep -Eq "DROM|IROM" /out/image-info.txt; then exit 1; fi
    sha256sum a4-probe.bin > /out/SHA256SUMS
  '
