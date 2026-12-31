// Unconfirmed USB trial. Never install a download or select a boot slot.
#include "session.h"

namespace {
struct Discard {
  bool begin(uint32_t) { return true; }
  bool write(const uint8_t*, unsigned) { return true; }
  void cancel() {}
  const char* finish() { return "verified"; }
};

void run() {
  const auto* running = esp_ota_get_running_partition();
  esp_ota_img_states_t state;
  if (!running || running->address != 0x510000 || esp_ota_get_state_partition(running, &state) != ESP_OK ||
      state != ESP_OTA_IMG_PENDING_VERIFY || !freeink::loadPanelBanks()) return;
  printf("WIFI pending panel=%s\n", freeink::uc8279cA4Driver().controllerName());
  if (!provision()) return;
  timeval now{1800000000,0};  // Same fixed time and temporary certificates as the VM.
  if (settimeofday(&now, nullptr) || !connectTrial()) return;
  for (unsigned i=0; i<3; ++i) {
    auto http = openTrial();
    if (!http) return;
    Discard sink;
    auto start = esp_timer_get_time();
    const auto* result = download::receive(http,session.key,sink);
    esp_http_client_cleanup(http);
    printf("WIFI case=%u result=%s ms=%u heap=%u\n", i, result,
           unsigned((esp_timer_get_time()-start)/1000), unsigned(esp_get_minimum_free_heap_size()));
    fflush(stdout);
  }
}
}  // namespace

extern "C" void app_main() {
  gpio_set_level(GPIO_NUM_4, 1);
  gpio_set_direction(GPIO_NUM_4, GPIO_MODE_OUTPUT);
  vTaskDelay(pdMS_TO_TICKS(2500));
  run();
  esp_wifi_stop();
  memset(&session, 0, sizeof session);
  puts("WIFI restarting");
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(1500));
  esp_restart();
}
