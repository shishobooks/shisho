// Controller startup follows chromanaut/gslx680-lab v0.2.1 (MIT).
#include <initializer_list>
#pragma once
#include "press.h"
#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <cstdio>
#include <cstring>

namespace shisho::a4 {
extern const uint8_t image[] asm("_binary_touch_bin_start");
extern const uint8_t endImage[] asm("_binary_touch_bin_end");
i2c_master_dev_handle_t touch;
void pauseMs(unsigned ms) { vTaskDelay(pdMS_TO_TICKS(ms)+1); }

bool prepareBus() {
  i2c_master_bus_config_t config{};
  config.i2c_port = I2C_NUM_0;
  config.sda_io_num = GPIO_NUM_2;
  config.scl_io_num = GPIO_NUM_1;
  config.clk_source = I2C_CLK_SRC_DEFAULT;
  config.glitch_ignore_cnt = 7;
  config.flags.enable_internal_pullup = true;
  i2c_master_bus_handle_t bus;
  if (i2c_new_master_bus(&config, &bus) != ESP_OK) return false;
  for (int addr : {0x40,0x51,0x62})
    if (i2c_master_probe(bus,addr,50) != ESP_OK) return false;
  i2c_device_config_t device{};
  device.device_address = 0x40;
  device.scl_speed_hz = 100000;
  return i2c_master_bus_add_device(bus,&device,&touch) == ESP_OK;
}

bool readReg(uint8_t reg, void* data, size_t size) {
  return i2c_master_transmit_receive(touch,&reg,1,static_cast<uint8_t*>(data),size,60) == ESP_OK;
}
bool writeReg(uint8_t reg, const uint8_t* data, size_t n) {
  uint8_t buf[65]{reg};
  if (n > sizeof buf-1) return false;
  memcpy(buf+1,data,n);
  return i2c_master_transmit(touch,buf,n+1,60) == ESP_OK;
}
bool setReg(uint8_t reg, uint8_t value, int delayMs = 0) {
  if (!writeReg(reg,&value,1)) return false;
  if (delayMs) pauseMs(delayMs);
  return true;
}
bool halt() {
  const uint8_t zero[4]{};
  if (!setReg(0xe0,0x88,20) || !setReg(0xe4,4,10) || !writeReg(0xbc,zero,4)) return false;
  pauseMs(10);
  return true;
}
bool startTouch() {
  constexpr auto reset = GPIO_NUM_3;
  if (endImage-image != 22*129 || gpio_set_level(reset,0) != ESP_OK ||
      gpio_set_direction(reset,GPIO_MODE_OUTPUT) != ESP_OK || gpio_hold_dis(reset) != ESP_OK ||
      gpio_set_direction(GPIO_NUM_9,GPIO_MODE_INPUT) != ESP_OK) return false;
  pauseMs(20);
  if (gpio_set_level(reset,1) != ESP_OK) return false;
  pauseMs(50);
  uint8_t value;
  readReg(0xf0,&value,1);
  pauseMs(2);
  if (!setReg(0xf0,0x12,2) || !readReg(0xf0,&value,1)) return false;
  for (int i=0; i<2; ++i) {
    if (!setReg(0xe0,0x88,20) || !setReg(0x80,3,5) || !setReg(0xe4,4,5) ||
        !setReg(0xe0,0,20) || !halt() || (!i && !halt())) return false;
  }
  puts("PANEL prepared");
  for (unsigned page=0; page<22; ++page) {
    auto* data = image+129*page;
    if (data[0]!=page || !setReg(0xf0,page) || !writeReg(0,data+1,64) ||
        !writeReg(0x40,data+65,64)) return false;
  }
  puts("PANEL uploaded");
  if (!setReg(0xe0,0,10) || !halt() || !setReg(0xe0,0,50)) return false;
  uint32_t signature{}, first{}, last{};
  for (int i=0; i<24; ++i) {
    if (readReg(0xb0,&signature,4) && signature==0x47534c47) break;
    pauseMs(100);
  }
  printf("PANEL startup=%08x\n",unsigned(signature));
  if (signature!=0x47534c47 || !readReg(0xb4,&first,4)) return false;
  pauseMs(250);
  if (!readReg(0xb4,&last,4) || last==first) return false;
  printf("PANEL signature=%08x delta=%u\n",unsigned(signature),unsigned(last-first));
  return true;
}

inline bool sampleTouch(TouchReport& report, unsigned& retries) {
  uint32_t data[6];
  for (unsigned attempt=0; attempt<4; ++attempt) {
    if (readReg(0x80,data,sizeof data) && decode(data,report)) return true;
    if (attempt<3) ++retries;
  }
  return false;
}
}  // namespace shisho::a4
