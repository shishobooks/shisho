// Leave the panel, SD rail, touch reset and flash alone. Only the separate
// recovery build for a confirmed frontlit A4 pulses the light enable pin.
#include "sleep.h"
#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <esp_rom_sys.h>
#include <esp_system.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#if !CONFIG_APP_BUILD_TYPE_PURE_RAM_APP || !CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG
#error "The A4 probe requires a pure RAM image and the USB console"
#endif

namespace {
#ifdef A4_RECOVERY
// Read the PCF8563 registers without setting the time or changing CLKOUT.
void readClock(i2c_master_bus_handle_t bus) {
  i2c_device_config_t cfg{};
  cfg.device_address = 0x51;
  cfg.scl_speed_hz = 100000;
  i2c_master_dev_handle_t dev;
  if (i2c_master_bus_add_device(bus, &cfg, &dev) != ESP_OK) return;
  uint8_t reg = 2, clock[7];
  if (i2c_master_transmit_receive(dev, &reg, 1, clock, sizeof clock, 40) == ESP_OK) {
    printf("A4_RAM clock=%02x-%02x-%02xT%02x:%02x:%02x low_voltage=%d\n",
           clock[6], clock[5] & 31, clock[3] & 63, clock[2] & 63, clock[1] & 127,
           clock[0] & 127, clock[0] >> 7);
  }
  i2c_master_bus_rm_device(dev);
}

void probeLight(i2c_master_bus_handle_t bus) {
  constexpr auto pin = GPIO_NUM_12;
  if (gpio_set_level(pin, 0) != ESP_OK || gpio_set_direction(pin, GPIO_MODE_OUTPUT) != ESP_OK) return;
  // Follow the A4 presence check only. Never configure current or brightness.
  const auto enabled = gpio_set_level(pin, 1);
  esp_rom_delay_us(2000);
  const auto result = i2c_master_probe(bus, 0x36, 40);
  const auto disabled = gpio_set_level(pin, 0);
  printf("A4_RAM light_enable=%d light_ack=%d light_disable=%d\n",
         enabled == ESP_OK, result == ESP_OK, disabled == ESP_OK);
}
#endif

pocket::Battery readGauge(i2c_master_bus_handle_t bus) {
  i2c_device_config_t cfg{};
  cfg.device_address = 0x62;
  cfg.scl_speed_hz = 100000;
  i2c_master_dev_handle_t dev;
  if (i2c_master_bus_add_device(bus, &cfg, &dev) != ESP_OK) return {0, -1};
  uint8_t data[4], mode, reg = 2;
  auto result = i2c_master_transmit_receive(dev, &reg, 1, data, sizeof data, 40);
  reg = 10;
  if (result == ESP_OK) result = i2c_master_transmit_receive(dev, &reg, 1, &mode, 1, 40);
  i2c_master_bus_rm_device(dev);
  return result == ESP_OK ? pocket::gauge(data, mode) : pocket::Battery{0, -1};
}
}

extern "C" void app_main() {
  i2c_master_bus_config_t cfg{};
  cfg.i2c_port = I2C_NUM_0;
  cfg.sda_io_num = GPIO_NUM_2;
  cfg.scl_io_num = GPIO_NUM_1;
  cfg.clk_source = I2C_CLK_SRC_DEFAULT;
  cfg.glitch_ignore_cnt = 7;
  cfg.flags.enable_internal_pullup = true;
  i2c_master_bus_handle_t bus;
  const bool ready = i2c_new_master_bus(&cfg, &bus) == ESP_OK;
  for (int sample=1; sample<=12; ++sample) {
    vTaskDelay(pdMS_TO_TICKS(500));
    auto present = [&](uint8_t address) {
      return ready && i2c_master_probe(bus, address, 40) == ESP_OK;
    };
    const bool gauge = present(0x62);
    const auto b = gauge ? readGauge(bus) : pocket::Battery{0, -1};
    printf("A4_RAM sample=%d bus=%d gauge=%d mv=%d pct=%d rtc=%d touch=%d light=%d\n",
           sample, ready, gauge, b.mv, b.percent, present(0x51), present(0x40), present(0x36));
#ifdef A4_RECOVERY
    if (ready) readClock(bus);
    if (sample == 10 && b.percent >= 0 && present(0x40) && present(0x51)) probeLight(bus);
#endif
    fflush(stdout);
  }
  if (ready) i2c_del_master_bus(bus);
#ifdef A4_RECOVERY
  // No command handler. The host must be able to enter ROM independently.
  puts("A4_RAM recovery wait_ms=30000");
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(30000));
#endif
  puts("A4_RAM done");
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(300));
  esp_restart();
}
