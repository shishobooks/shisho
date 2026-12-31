#include <BoardConfig.h>
#include <EInkDisplay.h>
#include "UcVcom.h"
#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <esp_system.h>
#include <esp_timer.h>
#include <esp_heap_caps.h>
#include <freertos/queue.h>
#include <miniz.h>
#include <iterator>
#include "a4.h"
#ifdef A4_TEXT
#include <esp_rom_crc.h>
#include <FtFont.h>
#include <new>
#include "text.h"
#endif
#if defined(A4_TONES) || defined(A4_TEXT)
#include "tones.h"
#include "Uc8279cA4Driver.h"
#endif

#if !CONFIG_APP_BUILD_TYPE_PURE_RAM_APP
#error RAM only
#endif

// Use the stock panel default. This experiment must never persist calibration.
namespace freeink {
uint8_t ucVcomFromHistory(uint8_t fallback) { return fallback; }
bool ucvcom::record(uint8_t) { return false; }
bool ucvcom::saveCalibration(const uint8_t (&)[3]) { return false; }
bool ucvcom::measureA4(EpdBus&, uint8_t&, bool) { return false; }
bool ucRecordVcomReading(EpdBus&, ucvcom::Window) { return false; }
}  // namespace freeink

namespace {
EInkDisplay panel(0, 0, 0, 0, 0, 0);
#ifdef A4_TEXT
#include "text-trial.h"
#else
extern const uint8_t firstPage[] asm("_binary_first_z_start");
extern const uint8_t firstEnd[] asm("_binary_first_z_end");
extern const uint8_t secondPage[] asm("_binary_second_z_start");
extern const uint8_t secondEnd[] asm("_binary_second_z_end");
extern const uint8_t thirdPage[] asm("_binary_third_z_start");
extern const uint8_t thirdEnd[] asm("_binary_third_z_end");
extern const uint8_t fourthPage[] asm("_binary_fourth_z_start");
extern const uint8_t fourthEnd[] asm("_binary_fourth_z_end");
extern const uint8_t fifthPage[] asm("_binary_fifth_z_start");
extern const uint8_t fifthEnd[] asm("_binary_fifth_z_end");
struct Frame {
  const uint8_t* data;
  const uint8_t* end;
};
const Frame frames[] = {{firstPage, firstEnd},
                        {secondPage, secondEnd},
                        {thirdPage, thirdEnd},
#ifndef A4_TONES
                        {fourthPage, fourthEnd},
                        {fifthPage, fifthEnd},
#endif
};

#ifdef A4_TONES
#include "gray.h"
#else
bool paint(int next, bool full) {
  auto start = esp_timer_get_time();
  auto src = frames[next].data;
  auto end = frames[next].end;
  if (tinfl_decompress_mem_to_mem(panel.getFrameBuffer(), 52992, src, end - src,
                                  TINFL_FLAG_PARSE_ZLIB_HEADER) != 52992) {
    puts("PAGES decode error");
    return false;
  }
  const auto decoded = esp_timer_get_time();
  panel.displayBuffer(full ? EInkDisplay::FULL_REFRESH : EInkDisplay::FAST_REFRESH);
  printf("PAGES page=%d full=%d decode_us=%lld ms=%lld heap=%u stack=%u\n", 1 + next, full, decoded - start,
         (esp_timer_get_time() - start) / 1000, unsigned(esp_get_free_heap_size()),
         unsigned(uxTaskGetStackHighWaterMark(nullptr)));
  fflush(stdout);
  return true;
}

#endif
#endif

bool recognized() {
  i2c_master_bus_config_t cfg{};
  cfg.i2c_port = I2C_NUM_0;
  cfg.sda_io_num = GPIO_NUM_2;
  cfg.scl_io_num = GPIO_NUM_1;
  cfg.clk_source = I2C_CLK_SRC_DEFAULT;
  cfg.glitch_ignore_cnt = 7;
  cfg.flags.enable_internal_pullup = true;
  i2c_master_bus_handle_t bus;
  if (i2c_new_master_bus(&cfg, &bus) != ESP_OK) return false;
  bool ok = true;
  for (int a : {0x40, 0x51, 0x62}) ok = ok && i2c_master_probe(bus, a, 40) == ESP_OK;
  i2c_del_master_bus(bus);
  return ok;
}

#ifndef A4_TEXT
struct Press {
  int key;
  int ms;
};
QueueHandle_t events;
// Leave this task responsive while the foreground blocks waiting for BUSY.
void pollButtons(void*) {
  pocket::SideButton buttons[3]{};
#ifdef A4_REPLAY
  ulTaskNotifyTake(pdTRUE, portMAX_DELAY);
  const auto start = esp_timer_get_time();
#endif
  TickType_t tick = xTaskGetTickCount();
  while (true) {
    bool down[] = {!gpio_get_level(GPIO_NUM_5), !gpio_get_level(GPIO_NUM_7),
                   bool(gpio_get_level(GPIO_NUM_8))};
#ifdef A4_REPLAY
    // Repeat the intervals of the first three physical Next presses.
    const int elapsed = (esp_timer_get_time() - start) / 1000;
    auto tap = [elapsed](int ms) { return elapsed >= ms && elapsed < ms + 60; };
    down[1] = tap(100) || tap(370) || tap(650);
    down[0] = tap(2600) || tap(2840);
#endif
    for (int i = 0; i < 3; i++)
      if (buttons[i].sample(down[i])) {
        Press press{i + 1, int(esp_timer_get_time() / 1000)};
        if (!xQueueSend(events, &press, 0)) puts("PAGES queue full");
      }
    xTaskDelayUntil(&tick, pdMS_TO_TICKS(10));
  }
}

#endif

void run() {
  if (!recognized()) {
    puts("PAGES board unknown");
    return;
  }
  BoardConfig::ACTIVE.display.powerEnable = BoardConfig::PIN_UNASSIGNED;
  for (auto pin : {GPIO_NUM_5, GPIO_NUM_7, GPIO_NUM_8}) {
    gpio_set_direction(pin, GPIO_MODE_INPUT);
    gpio_set_pull_mode(pin, pin == GPIO_NUM_8 ? GPIO_PULLDOWN_ONLY : GPIO_PULLUP_ONLY);
  }
  printf("PAGES start heap=%u largest=%u\n", unsigned(esp_get_free_heap_size()),
         unsigned(heap_caps_get_largest_free_block(MALLOC_CAP_8BIT)));
  panel.begin();
  if (!panel.framebufferReady() || panel.getBufferSize() != 52992 || panel.getDisplayWidth() != 768 ||
      panel.getDisplayHeight() != 552) {
    puts("PAGES framebuffer error");
    return;
  }
#ifdef A4_TEXT
  bool ok = textTrial();
  textMemory(ok ? "complete" : "failed");
#else
#ifdef A4_COMPARE
  // Start each pass on the same full frame. Let the driver idle the panel
  // between isolated turns, as it would while someone reads a page.
  for (bool reader : {true, false}) {
    panel.setReaderRefresh(reader);
    printf("PAGES compare=%s\n", reader ? "reader" : "hold");
    for (int i = 0; i < int(std::size(frames)); ++i) {
      if (!paint(i, i == 0)) {
        panel.deepSleep();
        return;
      }
      delay(650);
      panel.controllerIdle();
      delay(250);
    }
  }
  puts("PAGES manual");
#endif
#ifndef A4_READER
  // FreeInk's differential UI mode holds unchanged black pixels.
  puts("PAGES mode=hold");
  panel.setReaderRefresh(false);
#else
  puts("PAGES mode=reader");
  panel.setReaderRefresh(true);
#endif
#ifdef A4_TONES
  bool ready = grayCompare();
#ifdef A4_PREFETCH
  if (ready) puts("GRAY prefetch complete");
  panel.deepSleep();
  return;
#endif
  if (!ready) {
    panel.deepSleep();
    return;
  }
#endif
  int page = 0, turns = 0;
  events = xQueueCreate(32, sizeof(Press));
  TaskHandle_t task = nullptr;
  if (!events || xTaskCreate(pollButtons, "buttons", 3072, nullptr, 5, &task) != pdPASS) {
    puts("PAGES input unavailable");
    if (events) vQueueDelete(events);
    panel.deepSleep();
    return;
  }
#ifdef A4_TONES
  {
#else
  if (paint(page, true)) {
#endif
#ifdef A4_REPLAY
    puts("PAGES replay");
    xTaskNotifyGive(task);
    constexpr int seconds = 6;
#elif defined(A4_COMPARE)
    constexpr int seconds = 90;
#else
    constexpr int seconds = 150;
#endif
    auto end = esp_timer_get_time() + seconds * 1000000;
    while (esp_timer_get_time() < end) {
      panel.controllerIdle();
      Press press;
      if (!xQueueReceive(events, &press, pdMS_TO_TICKS(20))) continue;
      pocket::PageTarget target{page, int(std::size(frames))};
      do {
        if (press.key == 3) {
#ifdef A4_TONES
          requestedTones = 7 - requestedTones;
          continue;
#else
          break;
#endif
        }
        bool moved = target.turn(press.key == 1 ? -1 : 1);
        printf("PAGES key=%d at=%d queue_ms=%d target=%d edge=%d\n", press.key, press.ms,
               int(esp_timer_get_time() / 1000) - press.ms, target.page + 1, !moved);
      } while (xQueueReceive(events, &press, 0));
      fflush(stdout);
#ifdef A4_TONES
      if (target.page == page && previousTones == requestedTones) continue;
#else
      if (press.key == 3) break;
      if (target.page == page) continue;
#endif
      page = target.page;
#ifdef A4_TONES
      if (!grayPaint(page, requestedTones, ++turns % 12 == 0)) break;
#else
      if (!paint(page, ++turns % 6 == 0)) break;
#endif
    }
  }
  vTaskDelete(task);
  vQueueDelete(events);
#endif
  panel.deepSleep();
}
}  // namespace

extern "C" void app_main() {
  delay(750);
  run();
  puts("PAGES done");
  fflush(stdout);
  delay(500);
  esp_restart();
}
