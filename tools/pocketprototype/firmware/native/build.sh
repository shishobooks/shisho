#!/usr/bin/env bash
# Build the QEMU probe without mounting a card, backup or full SDK in Docker.
set -euo pipefail
umask 077
source tools/pocketprototype/sdk.sh
mode=${1:-project}
case "$mode" in
  project|update|https|wifi|trial|panel|live) ;;
  *) echo 'Expected project, update or https (emulator) or trial, panel or wifi (unconfirmed USB probes) or live (two-slot OTA experiment)' >&2; exit 2 ;;
esac
out="$base/a4/native/$mode"
src=tools/pocketprototype/firmware/native
main="$out/main"
sdk="$base/sdk"
display="$sdk/libs/display/FreeInkDisplay"
mkdir -p "$main/panel/driver" "$main/include"
cp "$src/CMakeLists.txt" "$src/sdkconfig.defaults" "$src/../partitions.csv" "$out"
if [[ "$mode" == update ]]; then
  echo 2 >"$out/version.txt"
elif [[ "$mode" == https ]]; then
  cat >>"$out/sdkconfig.defaults" <<'EOF'
CONFIG_ETH_ENABLED=y
CONFIG_ETH_USE_OPENETH=y
CONFIG_ESP_MAIN_TASK_STACK_SIZE=16384
CONFIG_MBEDTLS_HAVE_TIME_DATE=y
EOF
elif [[ "$mode" == trial || "$mode" == panel || "$mode" == wifi || "$mode" == live ]]; then
  sed 's/CONFIG_ESP_CONSOLE_UART_DEFAULT=y/CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG=y/' "$src/sdkconfig.defaults" >"$out/sdkconfig.defaults"
  if [[ "$mode" == wifi || "$mode" == live ]]; then
    cat >>"$out/sdkconfig.defaults" <<'EOF'
CONFIG_ESP_MAIN_TASK_STACK_SIZE=16384
CONFIG_LOG_DEFAULT_LEVEL_ERROR=y
CONFIG_LOG_MAXIMUM_LEVEL_ERROR=y
CONFIG_MBEDTLS_HAVE_TIME_DATE=y
CONFIG_ESP_HTTP_CLIENT_ENABLE_HTTPS=y
CONFIG_MBEDTLS_DYNAMIC_BUFFER=y
EOF
  fi
fi
cp "$src/main/"* "$main"
if [[ "$mode" == panel ]]; then
  c++ -std=c++17 -Wall -Wextra -Werror pocket/firmware/a4/touch_test.cpp -o "$out/test-touch"
  "$out/test-touch"
  if [[ ! -f "$base/a4/touch.bin" ]]; then bash tools/pocketprototype/touch.sh; fi
  cp "$base/a4/touch.bin" pocket/firmware/a4/{touch.h,press.h,LICENSE.gslx680} "$main"
  echo "e8bb0a02196e87552b1972ec6edb425032e7e41e27b14cc7e46de3879b525e32  $main/touch.bin" | shasum -a 256 -c -
fi
cp "$sdk/idf/src/ArduinoCompat.cpp" "$main"
cp -R "$sdk/idf/include/." "$main/include"
cp "$sdk/libs/hardware/BoardConfig/include/BoardConfig.h" "$display/include/GrayscaleCapabilities.h" "$main/include"
cp -R "$display/src/bus" "$main/panel"
cp "$display/src/driver/"{PanelDriver,Uc8279cA4Driver,UcVcom}.h "$main/panel/driver"
bash "$src/driver.sh" "$display" "$main/panel/driver/Uc8279cA4Driver.cpp"
image=espressif/idf:v5.5.5@sha256:a9231d0697ab8f7517cc072e93b7c83e04907bfbfba80b6440d7dbbf90665cf2
docker run --rm --network=none --cpus=4 -v "$out:/probe" -w /probe -e A4_MODE="$mode" -e IDF_COMPONENT_MANAGER=0 "$image" bash -euc '
  set -o pipefail
  rm -f sdkconfig build/a4-lab.bin
  if [[ "$A4_MODE" == https || "$A4_MODE" == live ]]; then
    for version in 2 3 1; do
      idf.py -DPROJECT_VER=$version build | sed "/Project build complete/,$ d"
      cp build/a4-lab.bin "build/stage$version.bin"
    done
  else
    idf.py build | sed "/Project build complete/,$ d"
  fi
  grep -qx CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE=y sdkconfig
  cd build
  xtensa-esp32s3-elf-nm -C a4-lab.elf >symbols
  grep -q "freeink::uc8279cA4Driver()" symbols
  grep -q "freeink::panelRecord(" symbols
  if grep -E "EEGO_A4_GSL_FIRMWARE|CW2015_BATINFO|GRAY3_TRANSITION_LUT" symbols; then exit 1; fi
  if [[ "$A4_MODE" == wifi || "$A4_MODE" == live ]]; then
    grep -qx CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG=y ../sdkconfig
    grep -qx "# CONFIG_ESP_WIFI_NVS_ENABLED is not set" ../sdkconfig
    grep -qx "# CONFIG_ESP_PHY_CALIBRATION_AND_DATA_STORAGE is not set" ../sdkconfig
    grep -q " T mbedtls_pk_verify" symbols
    grep -q " T esp_wifi_connect" symbols
  fi
  if grep -qx CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG=y ../sdkconfig; then
    if [[ "$A4_MODE" == live ]]; then
      grep -q " T esp_ota_set_boot_partition" symbols
      grep -q " T esp_ota_mark_app_valid_cancel_rollback" symbols
    elif grep -E " T esp_ota_(mark_|set_boot|begin|write)" symbols; then exit 1; fi
  else
    if [[ "$A4_MODE" == https ]]; then
      grep -qx CONFIG_ETH_USE_OPENETH=y ../sdkconfig
      grep -q " T esp_ota_set_boot_partition" symbols
      grep -q " T mbedtls_pk_verify" symbols
    else
      grep -q " T esp_ota_mark_app_valid_cancel_rollback" symbols
    fi
  fi
  sha256sum a4-lab.bin
'
images=("$out/build/a4-lab.bin")
if [[ "$mode" == https || "$mode" == live ]]; then
  images+=("$out/build/stage2.bin" "$out/build/stage3.bin")
fi
for candidate in "${images[@]}"; do
  SHISHO_A4_LOCAL_TABLES=1 SHISHO_A4_IMAGE="$candidate" \
    ./scripts/go-check.sh test -count=1 -tags pocketassets -run '^TestDiagnosticAssets$' ./tools/pocketprototype
done
