// Unconfirmed, USB-powered frontlit A4 probe. No card, network or OTA writes.
// Controller startup follows chromanaut/gslx680-lab v0.2.1 (MIT).
#include <sdkconfig.h>
#include "touch-io.h"
#if !CONFIG_APP_BUILD_TYPE_PURE_RAM_APP
#include "banks.h"
#include "driver/Uc8279cA4Driver.h"
#include <esp_ota_ops.h>
#endif
#include <esp_system.h>
#include <initializer_list>
#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <esp_timer.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <cstdio>
#include <cstring>

#if !CONFIG_ESP_CONSOLE_USB_SERIAL_JTAG || (!CONFIG_APP_BUILD_TYPE_PURE_RAM_APP && !CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE)
#error "Panel test requires the unconfirmed USB build"
#endif

namespace {
using namespace shisho::a4;
bool identify() {
#if !CONFIG_APP_BUILD_TYPE_PURE_RAM_APP
  const auto* app = esp_ota_get_running_partition();
  esp_ota_img_states_t state;
  if (!app || app->address != 0x510000 || esp_ota_get_state_partition(app, &state) != ESP_OK ||
      state != ESP_OTA_IMG_PENDING_VERIFY || !freeink::loadPanelBanks()) return false;
#endif
  return prepareBus();
}

void run() {
  if (!identify()) { puts("PANEL identity failed"); return; }
  const bool scanning = startTouch();
#if !CONFIG_APP_BUILD_TYPE_PURE_RAM_APP
  printf("PANEL touch=%d banks=verified\n",scanning);
  fflush(stdout);
  freeink::EpdBus bus;
  auto& panel = freeink::uc8279cA4Driver();
  static uint8_t frame[52992];
  if (panel.geometry().bufferSize != sizeof frame) return;
  bus.begin({42,45,21,14,13,41,-1},20000000,freeink::BusyPolarity::UcIdleHigh);
  panel.begin(bus);
  panel.setReaderRefresh(true);
  // An upward arrow and a moving square, with USB at the bottom.
  for (int page=0; page<3; ++page) {
    memset(frame,0xff,sizeof frame);
    for (int x=0; x<552; ++x) for (int y=0; y<768; ++y) {
      const int dx = abs(x-276);
      if ((y>=128 && y<258 && dx<=y-128) || (y>=258 && y<455 && dx<38) ||
          (y>=555 && y<635 && abs(x-136-140*page)<40))
        frame[(551-x)*96+y/8] &= ~(0x80 >> (y%8));
    }
    const auto start = esp_timer_get_time();
    panel.display(bus,frame,nullptr,page ? freeink::RefreshMode::Fast : freeink::RefreshMode::Full,true);
    printf("PANEL frame=%d ms=%lld idle=%d\n",page,(esp_timer_get_time()-start)/1000,gpio_get_level(GPIO_NUM_41));
    fflush(stdout);
    pauseMs(500);
  }
  panel.deepSleep(bus);
#endif
  if (!scanning) { puts("PANEL touch failed"); return; }
  shisho::a4::TouchReport report{};
  shisho::a4::PressTracker input;
  unsigned taps=0, presses=0;
  unsigned valid=0, changes=0, touched=0, home=0, rejected=0, retries=0;
  for (int i=0; i<250; ++i) {
    const auto last = report.scan;
    if (sampleTouch(report,retries)) {
      ++valid;
      changes += report.scan!=last;
      touched += report.count!=0;
      home += report.home;
      const auto action = input.update(report);
      taps += action.kind==shisho::a4::Press::Tap;
      presses += action.kind==shisho::a4::Press::Home;
    } else {
      ++rejected;
      input.cancel();
    }
    pauseMs(20);
  }
  printf("PANEL taps=%u home_edges=%u\n",taps,presses);
  printf("PANEL valid=%u advancing=%u contacts=%u home=%u rejected=%u retries=%u\n",valid,changes,touched,home,rejected,retries);
}
}  // namespace

extern "C" void app_main() {
  gpio_set_level(GPIO_NUM_4,1);
  gpio_set_direction(GPIO_NUM_4,GPIO_MODE_OUTPUT);
  pauseMs(2500);
  run();
  if (touch) gpio_set_level(GPIO_NUM_3,0);
  puts("PANEL restarting");
  fflush(stdout);
  pauseMs(1500);
  esp_restart();
}
