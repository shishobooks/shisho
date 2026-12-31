// RAM-only USB fixture. No partition, flash, SD or networking calls.
#include "release.h"
#include <esp_system.h>
#include <esp_timer.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <hal/usb_serial_jtag_ll.h>
#include <cstdio>

#if !CONFIG_APP_BUILD_TYPE_PURE_RAM_APP || !CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG
#error "Only load this verifier in RAM with USB Serial/JTAG"
#endif

namespace {
bool receive(uint8_t* out, size_t n) {
  const auto until = esp_timer_get_time() + 8000000;
  while (n && esp_timer_get_time() < until) {
    unsigned got = usb_serial_jtag_ll_read_rxfifo(out, std::min<size_t>(64, n));
    out += got;
    n -= got;
    if (!got) vTaskDelay(1);
  }
  return !n;
}

bool test() {
  // Lab public key only. Provision it once before any of the three cases.
  char key[257]{};
  if (!receive(reinterpret_cast<uint8_t*>(key), 256)) return false;
  for (int i = 0; i < 3; ++i) {
    printf("SIGNED header %d\n", i);
    fflush(stdout);
    uint8_t h[release::header];
    if (!receive(h, sizeof h)) return false;
    const bool verified = release::verifySignature(key, h);
    if (!i) {
      if (verified) return false;
      puts("SIGNED signature rejected");
      continue;
    }
    uint32_t size;
    if (!verified || !release::matchesTarget(h, 1, size)) return false;
    mbedtls_sha256_context hash;
    mbedtls_sha256_init(&hash);
    bool ok = mbedtls_sha256_starts(&hash, 0) == 0;
    static uint8_t chunk[2048];
    uint8_t digest[32];
    const auto begin = esp_timer_get_time();
    for (unsigned offset = 0; ok && offset < size; ) {
      const auto n = std::min<unsigned>(sizeof chunk, size-offset);
      printf("SIGNED data %u %u\n", offset, n);
      fflush(stdout);
      ok = receive(chunk, n) && mbedtls_sha256_update(&hash, chunk, n) == 0;
      offset += n;
    }
    ok = ok && mbedtls_sha256_finish(&hash, digest) == 0;
    mbedtls_sha256_free(&hash);
    if (!ok) return false;
    const bool match = memcmp(digest, h+20, 32) == 0;
    printf("SIGNED bytes=%u verified=%d ms=%u heap=%u\n", unsigned(size), match,
           unsigned((esp_timer_get_time()-begin)/1000), unsigned(esp_get_minimum_free_heap_size()));
    if (match != (i == 2)) return false;
  }
  return true;
}
}

extern "C" void app_main() {
  vTaskDelay(pdMS_TO_TICKS(2000));
  puts("SIGNED key");
  fflush(stdout);
  printf("SIGNED result=%d\n", test());
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(30000));
  esp_restart();
}
