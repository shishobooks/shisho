#!/usr/bin/env bash
# Build in a private folder. The image contains the supplied pages.
set -euo pipefail
umask 077
mode=fast
case "${1:-}" in
  --replay|--compare|--reader|--tones|--prefetch|--text) mode=${1#--}; shift ;;
esac
names=(first second third fourth fifth)
packer=pack
budget=81920
if [[ $mode == text ]]; then
  if [[ $# != 2 && $# != 3 ]]; then
    echo "Pass a small TrueType font subset and a UTF-8 passage, optionally followed by an italic subset" >&2
    exit 2
  fi
elif [[ $mode == tones || $mode == prefetch ]]; then
  names=(first second third)
  packer=pack-tones
  budget=90112
  if [[ $# != 3 ]]; then
    echo "Pass three 552 x 768 full grayscale PGM files in reading order" >&2
    exit 2
  fi
elif [[ $# != 5 ]]; then
  echo "Pass five 552 x 768 two-tone PBM files in reading order" >&2
  exit 2
fi
bash tools/pocketprototype/sdk.sh
src=tools/pocketprototype/firmware/pages
base="$PWD/tmp/pocket"
out="$base/a4/pages"
if [[ $mode == tones || $mode == prefetch ]]; then out+=-tones; fi
if [[ $mode == text ]]; then out+=-text; fi
mkdir -p "$out/main"
rm -f "$out/build/pages.bin" "$out/SHA256SUMS"
cp "$src/CMakeLists.txt" "$src/sdkconfig.defaults" "$out/"
cp "$src/main/CMakeLists.txt" "$src/main/pages.cpp" "$out/main/"
cp "$src/tones.h" "$src/main/gray.h" "$src/../a4.h" "$out/main/"
if [[ $mode == text ]]; then
  cp "$src/text.h" "$src/main/text-trial.h" "$src/main/text-pass.h" "$out/main/"
  cp "$1" "$out/main/sample.ttf"
  if [[ $# == 3 ]]; then
    mode=mixed
    cp "$3" "$out/main/italic.ttf"
    if (( $(wc -c <"$out/main/italic.ttf") > 10240 )); then
      echo "Pass up to 10 KiB of additional italic glyphs" >&2
      exit 1
    fi
  fi
  iconv -f UTF-8 -t UTF-16LE "$2" > "$out/main/sample.u16"
  if (( $(wc -c <"$out/main/sample.ttf") > 16384 || $(wc -c <"$out/main/sample.u16") > 12288 )); then
    echo "Pass up to 16 KiB of font data and 12 KiB of UTF-16 text" >&2
    exit 1
  fi
else
  c++ -std=c++17 -Wall -Wextra -Werror "$src/$packer.cpp" -lz -o "$out/pack"
  for name in "${names[@]}"; do
    "$out/pack" "$1" "$out/main/$name.z"
    shift
  done
  # Keep the pages within the memory budget tested with the RAM loader.
  if (( $(cat "$out"/main/*.z | wc -c) > budget )); then
    echo "Compressed pages exceed the $budget byte trial budget" >&2
    exit 1
  fi
fi
image=espressif/idf:v5.5.5@sha256:a9231d0697ab8f7517cc072e93b7c83e04907bfbfba80b6440d7dbbf90665cf2
docker run --rm --network=none --cpus=4 -v "$base/sdk:/sdk:ro" -v "$out:/panel" -w /panel \
  -e IDF_COMPONENT_MANAGER=0 -e MODE="$mode" "$image" bash -euc '
  set -o pipefail
  rm -f sdkconfig
  idf.py -B build -D A4_MODE="$MODE" build | sed "/Project build complete/,$ d"
  cd build
  esptool.py --chip esp32s3 image_info --version 2 pages.bin | tee info
  grep -q "Checksum: .* (valid)" info
  grep -q "Validation hash: .* (valid)" info
  test ! -f bootloader/bootloader.bin
  test ! -f partition_table/partition-table.bin
  if grep -Eq "DROM|IROM" info; then exit 1; fi
  xtensa-esp32s3-elf-nm -C pages.elf > symbols
  if grep -E " nvs_| esp_flash_write| esp_flash_erase| sdmmc_|spi_flash_write|spi_flash_erase" symbols; then exit 1; fi
  grep -qx CONFIG_APP_BUILD_TYPE_PURE_RAM_APP=y ../sdkconfig
  sha256sum pages.bin > ../SHA256SUMS
  cat ../SHA256SUMS
'
