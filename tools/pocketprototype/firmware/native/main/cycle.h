#pragma once
#include "banks.h"
#include "download.h"
#include <esp_app_desc.h>
#include <esp_ota_ops.h>

#if !defined(SHISHO_EMULATOR) && !defined(SHISHO_LIVE)
#error "Only the isolated emulator and explicit OTA trial may stage images"
#endif

namespace freeink {
bool loadLocalBanks(const esp_partition_t*);
bool stageLocalBanks(const esp_partition_t*);
}

namespace cycle {
// Three lab builds alternate slots. The last one fails its first boot.
// A valid second build never automatically retries the failed release.
struct Boot {
  unsigned version{};
  const esp_partition_t* target{};
  esp_ota_img_states_t state{};
  bool inspect() {
    const auto* desc = esp_app_get_description();
    if (desc->version[0]<'1' || desc->version[0]>'3' || desc->version[1]) return false;
    version = desc->version[0]-'0';
    const auto* running = esp_ota_get_running_partition();
    if (!running || running->address != (version==2 ? 0x10000 : 0x510000) ||
        esp_ota_get_state_partition(running,&state)!=ESP_OK ||
        (state!=ESP_OTA_IMG_PENDING_VERIFY && state!=ESP_OTA_IMG_VALID) ||
        !freeink::loadLocalBanks(running)) return false;
    target = esp_ota_get_next_update_partition(running);
    return target && target->size==0x500000 && target->address==(version==2 ? 0x510000 : 0x10000);
  }
};

struct Staging {
  const esp_partition_t* target;
  unsigned next;
  esp_ota_handle_t handle{};
  bool begin(uint32_t n) {
    return n<=target->size-4096 && esp_ota_begin(target,n,&handle)==ESP_OK;
  }
  bool write(const uint8_t* bytes, unsigned n) { return esp_ota_write(handle,bytes,n)==ESP_OK; }
  void cancel() { esp_ota_abort(handle); }
  const char* finish() {
    esp_app_desc_t desc{};
    if (esp_ota_end(handle)!=ESP_OK || esp_ota_get_partition_description(target,&desc)!=ESP_OK ||
        desc.version[0]!='0'+next || desc.version[1] || strcmp(desc.project_name,"a4-lab") ||
        !freeink::stageLocalBanks(target)) return "image rejected";
    return esp_ota_set_boot_partition(target)==ESP_OK ? "selected" : "selection failed";
  }
};
}  // namespace cycle
