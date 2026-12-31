#include "hardware.h"
#include "../a4.h"

#include <EInkDisplay.h>
#include <esp_timer.h>
#include <esp_system.h>

namespace {
EInkDisplay panel(0, 0, 0, 0, 0, 0);
bool active;
// Five columns per glyph. Keep the bring-up image independent of font files.
constexpr uint8_t glyphs[][5] = {
  {62,81,73,69,62},{0,66,127,64,0},{98,81,73,73,70},{34,65,73,73,54},{24,20,18,127,16},
  {39,69,69,69,57},{62,73,73,73,50},{1,113,9,5,3},{54,73,73,73,54},{38,73,73,73,62},
  {126,9,9,9,126},{127,73,73,73,54},{62,65,65,65,34},{127,65,65,65,62},{127,73,73,73,65},
  {127,9,9,9,1},{62,65,73,73,122},{127,8,8,8,127},{0,65,127,65,0},{32,64,65,63,1},
  {127,8,20,34,65},{127,64,64,64,64},{127,2,12,2,127},{127,4,8,16,127},{62,65,65,65,62},
  {127,9,9,9,6},{62,65,81,33,94},{127,9,25,41,70},{38,73,73,73,50},{1,1,127,1,1},
  {63,64,64,64,63},{31,32,64,32,31},{127,32,24,32,127},{99,20,8,20,99},{3,4,120,4,3},
  {97,81,73,69,67}
};

void rect(int x, int y, int w, int h) {
  auto* pixels = panel.getFrameBuffer();
  for (int i = x; i < x+w && i < 552; ++i)
    for (int j = y; j < y+h && j < 768; ++j)
      pocket::inkPixel(pixels, i, j);
}

void line(int y, const char* text, int scale = 4) {
  for (int x = 36; *text && x < 520; ++text, x += scale * 6) {
    int code = *text >= 'A' && *text <= 'Z' ? *text - 'A' + 10 : *text - '0';
    if (*text == ' ' || code < 0 || code >= 36) continue;
    for (int i = 0; i < 5; ++i)
      for (int j = 0; j < 7; ++j)
        if (glyphs[code][i] & (1 << j)) rect(x+i*scale, y+j*scale, scale, scale);
  }
}
}  // namespace

void showPanel(const char* status, pocket::Battery battery, const pocket::Trial& trial) {
  bool full = !active;
  auto start = esp_timer_get_time();
  if (full) {
    panel.begin();
    if (!panel.framebufferReady() || panel.getDisplayWidth() != 768 ||
        panel.getDisplayHeight() != 552 || panel.getBufferSize() != 52992) {
      puts("panel unavailable");
      return;
    }
    active = true;
  }
  char buf[32];
  panel.clearScreen();
  line(44, "SHISHO   A4", 7);
  rect(36, 125, 480, 3);
  line(166, status, 5);
  if (battery.mv == 0) line(257, "BATTERY UNKNOWN");
  else if (battery.percent < 0) {
    snprintf(buf, sizeof buf, "ADC  %d MV", battery.mv);
    line(257, buf);
  }
  else {
    snprintf(buf, sizeof buf, "%d PCT   %d MV", battery.percent, battery.mv);
    line(257, buf);
  }
  snprintf(buf, sizeof buf, "UPLOADS  %d", trial.attempts);
  line(318, buf);
  line(375, trial.pending ? "VISIT PENDING" : "QUEUE EMPTY");
  snprintf(buf, sizeof buf, "RAM  %u KIB FREE", unsigned(esp_get_free_internal_heap_size()/1024));
  line(432, buf);
  for (int i = 0; i < 480; ++i)
    if (i < 120 || i % (i/120+1) == 0) rect(36+i, 510, 1, 54);
  line(610, "UP   TIMER TEST");
  line(667, "DOWN SLEEP");
  panel.displayBuffer(full ? EInkDisplay::FULL_REFRESH : EInkDisplay::FAST_REFRESH);
  printf("panel_ms=%lld\n", (esp_timer_get_time() - start)/1000);
  memory("panel");
}

void idlePanel() { if (active) panel.controllerIdle(); }
void sleepPanel() { if (active) panel.deepSleep(); }
