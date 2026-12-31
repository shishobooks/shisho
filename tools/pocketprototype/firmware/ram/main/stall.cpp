// Bounded CPU0 stall to test the hardware USB reset path. No flash or radio.
#include <esp_rom_sys.h>
#include <esp_system.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <cstdio>

#if !CONFIG_APP_BUILD_TYPE_PURE_RAM_APP || !CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG || CONFIG_ESP_INT_WDT_TIMEOUT_MS < 5000
#error "Only run as the dedicated RAM probe"
#endif

extern "C" void app_main() {
  vTaskDelay(pdMS_TO_TICKS(2700));
  puts("A4_STALL CPU0 4000");
  fflush(stdout);
  portDISABLE_INTERRUPTS();
  esp_rom_delay_us(4000000);
  portENABLE_INTERRUPTS();
  esp_restart();
}
