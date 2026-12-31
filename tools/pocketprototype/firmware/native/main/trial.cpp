// Separate unconfirmed boot probe. The stock loader owns the next selection.
// Never mark this image valid, change flash, mount SD or open a network.
#include "banks.h"
#include "driver/Uc8279cA4Driver.h"
#include <driver/gpio.h>
#include <esp_ota_ops.h>
#include <esp_system.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <cstdio>

extern "C" void app_main() {
  gpio_set_level(GPIO_NUM_4, 1);
  gpio_set_direction(GPIO_NUM_4, GPIO_MODE_OUTPUT);
  const auto* app = esp_ota_get_running_partition();
  esp_ota_img_states_t state = ESP_OTA_IMG_UNDEFINED;
  const bool pending = app && app->address == 0x510000 &&
      esp_ota_get_state_partition(app, &state) == ESP_OK && state == ESP_OTA_IMG_PENDING_VERIFY;
  const bool banks = pending && freeink::loadPanelBanks();
  for (unsigned i=0; i<12; ++i) {
    printf("TRIAL pending=%d banks=%d panel=%s reset_in=%u\n", pending, banks,
           banks ? freeink::uc8279cA4Driver().controllerName() : "off", 12-i);
    fflush(stdout);
    vTaskDelay(pdMS_TO_TICKS(1000));
  }
  esp_restart();
}
