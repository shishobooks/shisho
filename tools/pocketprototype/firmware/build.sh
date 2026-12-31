#!/usr/bin/env bash
# Only compile and inspect. No port, credentials or device passed to Docker.
set -euo pipefail
bash tools/pocketprototype/sdk.sh
image=espressif/idf:v5.5.5@sha256:a9231d0697ab8f7517cc072e93b7c83e04907bfbfba80b6440d7dbbf90665cf2
base="$PWD/tmp/pocket"
mkdir -p "$base/a4"
# ESP-IDF keeps an existing sdkconfig ahead of new defaults. Regenerate the
# disposable config when the defaults change, preserving incremental builds.
if ! cmp -s tools/pocketprototype/firmware/sdkconfig.defaults "$base/a4/last-defaults"; then
  rm -f "$base/a4/sdkconfig"
  cp tools/pocketprototype/firmware/sdkconfig.defaults "$base/a4/last-defaults"
fi
docker run --rm --network=none --cpus=4 \
  -v "$PWD/tools/pocketprototype:/src:ro" -v "$base/sdk:/sdk:ro" -v "$base/a4:/out" \
  -w /src/firmware -e IDF_COMPONENT_MANAGER=0 "$image" bash -euc '
    set -o pipefail
    rm -f /out/build/SHA256SUMS
    idf.py -B /out/build -D SDKCONFIG=/out/sdkconfig build | sed "/Project build complete/,$ d"
    cd /out/build
    esptool.py --chip esp32s3 image_info --version 2 shisho-a4.bin | tee image-info.txt
    grep -q "Chip ID: 9 (ESP32-S3)" image-info.txt
    grep -q "Flash size: 16MB" image-info.txt
    grep -q "Flash mode: DIO" image-info.txt
    grep -q "Checksum: .* (valid)" image-info.txt
    grep -q "Validation hash: .* (valid)" image-info.txt
    xtensa-esp32s3-elf-nm -C shisho-a4.elf > symbols.txt
    grep -q "freeink::uc8279cA4Driver()" symbols.txt
    if grep -E "EEGO_A4_GSL_FIRMWARE|CW2015_BATINFO" symbols.txt; then
      echo "Unexpected OEM touch or gauge data" >&2
      exit 1
    fi
    sha256sum shisho-a4.bin bootloader/bootloader.bin partition_table/partition-table.bin > SHA256SUMS
    cat SHA256SUMS
  '
# Inspect the completed app using the same pinned SDK as the compiler.
TZ=America/Chicago CI=true ./scripts/go-check.sh test -count=1 -v -tags pocketassets -run '^TestDiagnosticAssets$' ./tools/pocketprototype
