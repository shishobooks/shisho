#!/usr/bin/env bash
set -euo pipefail
umask 077
source tools/pocketprototype/sdk.sh
src=tools/pocketprototype/firmware
out="$base/a4/trip/firmware"
cert="${SHISHO_TRIP:-$base/a4/trip}/server.pem"
if [[ ! -s "$cert" ]]; then
  echo "Prepare a private trip.test certificate per firmware/README.md" >&2
  exit 1
fi
mkdir -p "$out/main"
go run "./$src/card/fixture" "$out" "$1" @book "${@:2}"
cp "$cert" "$out/main/server.pem"
go run "./$src/card/fixture" --inventory "$1" >"$out/main/paths.inc"
cp "$src/card/CMakeLists.txt" "$out/"
cp "$src/partitions.csv" "$out/"
cp "$src/../common/sleep.h" "$PWD/pocket/reader/reading.h" "$src/a4.h" "$src/card/"*.h "$src/card/card.cpp" "$src/pages/text.h" "$src/pages/main/text-pass.h" "$src/main/"{radio.cpp,hardware.h} "$src/trip/"{journal.h,battery.h,trip.inc} "$out/main/"
cp "$src/trip/component.cmake" "$out/main/CMakeLists.txt"
sed -e 's/ENABLE_HTTPS=n/ENABLE_HTTPS=y/' -e 's/STACK_SIZE=12288/STACK_SIZE=28672/' "$src/sdkconfig.defaults" >"$out/sdkconfig.defaults"
cat >>"$out/sdkconfig.defaults" <<'CONF'
CONFIG_FATFS_LFN_STACK=y
CONFIG_FATFS_MAX_LFN=255
CONFIG_FATFS_CODEPAGE_437=y
CONFIG_LOG_DEFAULT_LEVEL_ERROR=y
CONFIG_LOG_MAXIMUM_LEVEL_ERROR=y
CONFIG_COMPILER_OPTIMIZATION_SIZE=y
CONFIG_SPIRAM_USE_CAPS_ALLOC=y
CONFIG_MBEDTLS_EXTERNAL_MEM_ALLOC=y
CONFIG_MBEDTLS_DYNAMIC_BUFFER=y
CONF
image=espressif/idf:v5.5.5@sha256:a9231d0697ab8f7517cc072e93b7c83e04907bfbfba80b6440d7dbbf90665cf2
docker run --rm --network=none --cpus=4 -v "$base/sdk:/sdk:ro" -v "$out:/probe" -w /probe \
  -e IDF_COMPONENT_MANAGER=0 "$image" bash -euc '
  set -o pipefail
  rm -f sdkconfig build/card.bin
  idf.py build | sed "/Project build complete/,$ d"
  grep -q "^CONFIG_ESP_HTTP_CLIENT_ENABLE_HTTPS=y" sdkconfig
  grep -q "^# CONFIG_ESP_WIFI_NVS_ENABLED is not set" sdkconfig
  grep -q "^# CONFIG_ESP_PHY_CALIBRATION_AND_DATA_STORAGE is not set" sdkconfig
  cd build
  esptool.py --chip esp32s3 image_info --version 2 card.bin > info
  grep -q "Checksum: .* (valid)" info
  grep -q "Validation hash: .* (valid)" info
  xtensa-esp32s3-elf-nm -C card.elf > symbols
  if grep -E "EEGO_A4_GSL_FIRMWARE|CW2015_BATINFO| T f_mkfs$" symbols; then exit 1; fi
  sha256sum card.bin > SHA256SUMS
  cat SHA256SUMS
'
SHISHO_A4_IMAGE="$out/build/card.bin" ./scripts/go-check.sh test -count=1 -tags pocketassets -run '^TestDiagnosticAssets$' ./tools/pocketprototype
