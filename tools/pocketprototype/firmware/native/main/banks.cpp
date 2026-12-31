#include "banks.h"
#ifdef A4_NATIVE_CARD
#include <esp_flash.h>
#else
#include "driver/UcVcom.h"
#include <esp_partition.h>
#include <esp_ota_ops.h>
#endif
#include <mbedtls/sha256.h>
#include <cstdlib>
#include <cstring>

namespace freeink {
namespace {
// Offsets relative to the stock ota_0 on the backed-up V1.1.7 board.
// These digests identify data, not a publisher or a trusted update.
constexpr struct Bank {
  unsigned offset, start, stride;
  const char* digest;
} banks[] = {
  {0x1b9bf4, 0, 49, "1ed90690ea30f78caf3e89c96693314e60023dcb9bc0257099d56fadc0ae1ed0"},
  {0x1b9ee8, 245, 49, "8787387877ad955c642dca962efa9f4e792b52e668fa4efb8dcf729f191b632d"},
  {0x1b9774, 490, 42, "c38ac9c0085d1fe35c50d3632e8d58474a59093a9b03ce25adc84929ffab731b"},
};
uint8_t data[700];
bool ready;

bool validBank(const Bank& bank) {
  uint8_t* out = data + bank.start;
  const unsigned len = bank.stride * 5;
  uint8_t digest[32];
  if (mbedtls_sha256(out, len, digest, 0) != 0) return false;
  constexpr char hex[] = "0123456789abcdef";
  for (unsigned i = 0; i < sizeof digest; ++i)
    if (hex[digest[i] >> 4] != bank.digest[2*i] ||
        hex[digest[i] & 15] != bank.digest[2*i+1]) return false;
  return true;
}
}  // namespace

#ifdef A4_NATIVE_CARD
bool loadPanelBanks() {
  ready = false;
  for (const auto& bank : banks) {
    if (esp_flash_read(nullptr, data + bank.start, 0x10000+bank.offset, 5*bank.stride) != ESP_OK ||
        !validBank(bank)) return false;
  }
  ready = true;
  return true;
}
#else
static bool load(const esp_partition_t* part, bool local) {
  ready = false;
  if (!part || part->size != 0x500000 || (part->address != 0x10000 && part->address != 0x510000)) return false;
  for (const auto& bank : banks) {
    const unsigned offset = local ? part->size - 4096 + bank.start : bank.offset;
    if (esp_partition_read(part, offset, data + bank.start, 5*bank.stride) != ESP_OK || !validBank(bank)) {
      memset(data, 0, sizeof data);
      return false;
    }
  }
  ready = true;
  return true;
}

bool loadPanelBanks() {
  const auto* part = esp_partition_find_first(ESP_PARTITION_TYPE_APP, ESP_PARTITION_SUBTYPE_APP_OTA_0, nullptr);
  return part && part->address == 0x10000 && load(part, false);
}

#if defined(SHISHO_EMULATOR) || defined(SHISHO_LIVE)
bool loadLocalBanks(const esp_partition_t* part) { return load(part, true); }

// Reserve the last sector outside the executable and
// verify a separate copy before changing the boot selection.
bool stageLocalBanks(const esp_partition_t* part) {
  if (!ready || !part || part==esp_ota_get_running_partition() || part->size != 0x500000 || part->type != ESP_PARTITION_TYPE_APP ||
      (part->address != 0x10000 && part->address != 0x510000)) return false;
  const auto at = part->size - 4096;
  return esp_partition_erase_range(part, at, 4096) == ESP_OK &&
         esp_partition_write(part, at, data, sizeof data) == ESP_OK && loadLocalBanks(part);
}
#endif

#endif

const uint8_t* panelRecord(unsigned bank, unsigned index) {
  if (!ready || bank >= 3 || index >= 5) abort();
  return data + banks[bank].start + banks[bank].stride * index;
}

#ifndef A4_NATIVE_CARD
// Leave stock NVS and calibration untouched.
uint8_t ucVcomFromHistory(uint8_t fallback) { return fallback; }
bool ucvcom::record(uint8_t) { return false; }
bool ucvcom::saveCalibration(const uint8_t (&)[3]) { return false; }
bool ucvcom::measureA4(EpdBus&, uint8_t&, bool) { return false; }
#endif
}  // namespace freeink
