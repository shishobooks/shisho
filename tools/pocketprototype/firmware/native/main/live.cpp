// Destructive two-slot lab trial. No credentials or targets survive reboot.
// A confirmed image stays quiet until the host restores the device.
#include "session.h"
#include "cycle.h"

#if !defined(SHISHO_LIVE) || !CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE
#error "Requires the explicit two-slot USB trial"
#endif

namespace {
bool run() {
  cycle::Boot boot;
  if (!boot.inspect()) { puts("LIVE refused"); return false; }
  printf("LIVE version=%u state=%u panel=%s\n",boot.version,unsigned(boot.state),
         freeink::uc8279cA4Driver().controllerName());
  if (boot.state!=ESP_OTA_IMG_PENDING_VERIFY) {
    if (boot.version==2) puts("LIVE returned v2");
    return false;
  }
  if (boot.version==3) {
    puts("LIVE deliberately unconfirmed");
    return true;
  }
  if (!provision()) return true;
  timeval now{1800000000,0};
  if (settimeofday(&now,nullptr) || !connectTrial()) return true;
  auto http = openTrial();
  if (!http) return true;
  if (esp_ota_mark_app_valid_cancel_rollback()!=ESP_OK) {
    esp_http_client_cleanup(http);
    return true;
  }
  puts("LIVE confirmed");
  fflush(stdout);
  cycle::Staging sink{boot.target,boot.version+1};
  auto start = esp_timer_get_time();
  const char* result = download::receive(http,session.key,sink,boot.version);
  esp_http_client_cleanup(http);
  printf("LIVE result=%s ms=%u heap=%u\n",result,unsigned((esp_timer_get_time()-start)/1000),
         unsigned(esp_get_minimum_free_heap_size()));
  return !strcmp(result,"selected");
}
}  // namespace

extern "C" void app_main() {
  gpio_set_level(GPIO_NUM_4,1);
  gpio_set_direction(GPIO_NUM_4,GPIO_MODE_OUTPUT);
  vTaskDelay(pdMS_TO_TICKS(3000));
  const bool reboot = run();
  esp_wifi_stop();
  memset(&session,0,sizeof session);
  puts(reboot ? "LIVE restarting" : "LIVE parked");
  fflush(stdout);
  if (reboot) {
    vTaskDelay(pdMS_TO_TICKS(1750));
    esp_restart();
  }
}
