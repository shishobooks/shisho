#!/usr/bin/env bash
# Local, read-only card trial. No USB access or flashing.
set -euo pipefail
umask 077
src=tools/pocketprototype/firmware/card
source tools/pocketprototype/sdk.sh
out="$base/a4/card"
if [[ ${2:-} == @native* ]]; then out+=-native; fi
mkdir -p "$out/main"
rm -f "$out/build/card.bin" "$out/SHA256SUMS" "$out/main/fixture.h" "$out/passage.txt"
case "${2:-}" in
  @replay|@reader|@bridge|@native|@native-aa|@native-stress|@native-smooth|@native-manual|@native-bridge)
    mode="$2"
    go run "./$src/fixture" "$out" "$1" @book "${@:3}"
    echo '#define A4_READER 1' >>"$out/main/fixture.h"
    if [[ "$mode" != @reader && "$mode" != @native-manual && "$mode" != @native-smooth ]]; then echo '#define A4_REPLAY 1' >>"$out/main/fixture.h"; fi
    if [[ "$mode" == @native-stress ]]; then echo '#define A4_STRESS 1' >>"$out/main/fixture.h"; fi
    if [[ "$mode" == @native-aa || "$mode" == @native-smooth || "$mode" == @native-stress ]]; then echo '#define A4_OVERLAY 1' >>"$out/main/fixture.h"; fi
    if [[ "$mode" == @native-aa || "$mode" == @bridge || "$mode" == @native-bridge ]]; then echo '#define A4_BRIDGE 1' >>"$out/main/fixture.h"; fi
    ;;
  *) go run "./$src/fixture" "$out" "$@" ;;
esac
cp "$src/CMakeLists.txt" "$src/sdkconfig.defaults" "$out/"
cp "$src/component.cmake" "$out/main/CMakeLists.txt"
cp "$src/../a4.h" "$PWD/pocket/reader/reading.h" "$src/card.cpp" "$src"/*.h "$src/../pages/text.h" "$src/../pages/main/text-pass.h" "$out/main/"
if [[ ${mode:-} == @native* ]]; then
  main="$out/main"
  native="$src/../native"
  if [[ ! -f "$base/a4/touch.bin" ]]; then bash tools/pocketprototype/touch.sh; fi
  cp "$base/a4/touch.bin" pocket/firmware/a4/{pixels.h,touch.h,press.h,LICENSE.gslx680} "$native/main/"{touch-io.h,banks.cpp,banks.h} "$main/"
  echo "e8bb0a02196e87552b1972ec6edb425032e7e41e27b14cc7e46de3879b525e32  $main/touch.bin" | shasum -a 256 -c -
  bash "$native/driver.sh" "$base/sdk/libs/display/FreeInkDisplay" "$main/local-panel.cpp"
  echo CONFIG_FREERTOS_HZ=1000 >>"$out/sdkconfig.defaults"
fi
image=espressif/idf:v5.5.5@sha256:a9231d0697ab8f7517cc072e93b7c83e04907bfbfba80b6440d7dbbf90665cf2
docker run --rm --network=none --cpus=4 -v "$base/sdk:/sdk:ro" -v "$out:/probe" -w /probe \
  -e IDF_COMPONENT_MANAGER=0 "$image" bash -euc '
  set -o pipefail
  rm -f sdkconfig
  idf.py build | sed "/Project build complete/,$ d"
  for opt in APP_BUILD_TYPE_RAM SPI_FLASH_DANGEROUS_WRITE_FAILS SPIRAM_MODE_OCT ESP_CONSOLE_USB_SERIAL_JTAG; do
    grep -qx "CONFIG_${opt}=y" sdkconfig
  done
  cd build
  test ! -f bootloader/bootloader.bin
  test ! -f partition_table/partition-table.bin
  esptool.py --chip esp32s3 image_info --version 2 card.bin | tee info
  grep -q "Checksum: .* (valid)" info
  grep -q "Validation hash: .* (valid)" info
  if grep -Eq "DROM|IROM" info; then exit 1; fi
  xtensa-esp32s3-elf-nm -C card.elf > symbols
  grep -q " T __wrap_bootloader_flash_unlock$" symbols
  if grep -E " [Tt] (nvs_|bootloader_flash_unlock$|esp_flash_write|esp_flash_erase|sdmmc_write|sdmmc_erase|spi_flash_write|spi_flash_erase|f_write|f_mkfs|disk_write|esp_efuse_write)" symbols; then exit 1; fi
  sha256sum card.bin > ../SHA256SUMS
  cat ../SHA256SUMS
'
if [[ ${mode:-} == @native* ]]; then
  SHISHO_A4_LOCAL_TABLES=1 SHISHO_A4_IMAGE="$out/build/card.bin" \
    ./scripts/go-check.sh test -count=1 -tags pocketassets -run '^TestDiagnosticAssets$' ./tools/pocketprototype
fi
