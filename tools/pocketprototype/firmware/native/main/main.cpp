// QEMU only. Never install this test application on a physical reader.
#include "banks.h"
#include "driver/Uc8279cA4Driver.h"
#include <esp_ota_ops.h>
#include <esp_rom_sys.h>
#include <algorithm>
#include <cstring>

namespace freeink {
bool loadLocalBanks(const esp_partition_t* part);
bool stageLocalBanks(const esp_partition_t* part);
}

namespace {
// The VM supplies the downloaded application in a synthetic data partition.
// Production needs an authenticated release, compatibility checks and HTTPS.
bool install(const esp_partition_t* running, uint32_t size, bool interrupt) {
  auto* source = esp_partition_find_first(ESP_PARTITION_TYPE_DATA, static_cast<esp_partition_subtype_t>(0x40), nullptr);
  auto* target = esp_ota_get_next_update_partition(running);
  if (!target || target->address == running->address || target->size != 0x500000 ||
      (target->address != 0x10000 && target->address != 0x510000) ||
      !source || size < 32 || size > source->size || size > target->size - 4096) return false;

  esp_ota_handle_t handle;
  if (esp_ota_begin(target, size, &handle) != ESP_OK) return false;
  uint8_t chunk[1024];
  for (uint32_t at = 0; at < size;) {
    const auto n = std::min<uint32_t>(size - at, sizeof chunk);
    if (esp_partition_read(source, at, chunk, n) != ESP_OK ||
        esp_ota_write(handle, chunk, n) != ESP_OK) {
      esp_ota_abort(handle);
      return false;
    }
    at += n;
    if (interrupt && at >= size/2) {
      esp_ota_abort(handle);
      esp_rom_printf("LAB transfer interrupted\n");
      return false;
    }
  }
  if (esp_ota_end(handle) != ESP_OK || !freeink::stageLocalBanks(target)) return false;
  return esp_ota_set_boot_partition(target) == ESP_OK;
}
}  // namespace

extern "C" void app_main() {
  const auto* running = esp_ota_get_running_partition();
  if (!running || (running->address != 0x510000 && running->address != 0x10000)) return;
  esp_rom_printf("LAB running=%x\n", unsigned(running->address));
  esp_ota_img_states_t state;
  if (esp_ota_get_state_partition(running, &state) != ESP_OK) return;
  esp_rom_printf("LAB state=%u\n", unsigned(state));

  // Commands live only in the emulated, otherwise empty data partition.
  const auto* test = esp_partition_find_first(ESP_PARTITION_TYPE_DATA, ESP_PARTITION_SUBTYPE_DATA_COREDUMP, nullptr);
  char command[33]{};
  if (!test || esp_partition_read(test, 0, command, 32) != ESP_OK) return;
  const bool local = !strncmp(command, "SHISHO-QEMU-ota-", 16);
  if (local ? !freeink::loadLocalBanks(running) : !freeink::loadPanelBanks()) {
    esp_rom_printf("LAB refused display\n");
    return;
  }
  auto& driver = freeink::uc8279cA4Driver();
  esp_rom_printf("LAB banks=700 panel=%s\n", driver.controllerName());
  if (local) {
    const char* action = command+16;
    if (state == ESP_OTA_IMG_VALID && (!strcmp(action,"install") || !strcmp(action,"cut"))) {
      uint32_t size;
      if (esp_partition_read(test, 32, &size, sizeof size) != ESP_OK) return;
      esp_rom_printf("LAB staged=%d\n", install(running, size, !strcmp(action,"cut")));
    }
    if (strcmp(action,"confirm")) return;
  }
  if (state == ESP_OTA_IMG_PENDING_VERIFY && (local || !memcmp(command,"SHISHO-QEMU-confirm",19))) {
    if (esp_ota_mark_app_valid_cancel_rollback() == ESP_OK) esp_rom_printf("LAB confirmed\n");
  } else if (state == ESP_OTA_IMG_VALID && !memcmp(command,"SHISHO-QEMU-return",18)) {
    esp_rom_printf("LAB returning\n");
    esp_ota_mark_app_invalid_rollback_and_reboot();
  }
}
