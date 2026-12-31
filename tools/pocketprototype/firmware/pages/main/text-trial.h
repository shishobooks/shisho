// Included inside pages.cpp's diagnostic namespace. No book files, fonts
// or state are read from the device. All input is embedded by the host.
extern const uint8_t fontData[] asm("_binary_sample_ttf_start");
extern const uint8_t fontEnd[] asm("_binary_sample_ttf_end");
extern const uint16_t inputText[] asm("_binary_sample_u16_start");
extern const uint16_t inputEnd[] asm("_binary_sample_u16_end");

#ifdef A4_MIXED
extern const uint8_t italicData[] asm("_binary_italic_ttf_start");
extern const uint8_t italicEnd[] asm("_binary_italic_ttf_end");
#endif

#include "text-pass.h"

bool textTrial() {
  if (panel._driver != &freeink::uc8279cA4Driver()) return false;
  textMemory("panel");
  using Font = freeink::font::FtFont;
  Font font;
  Font::RenderOptions options;
  options.hinting = Font::HintingMode::Light;
  const auto start = esp_timer_get_time();
  bool ok = font.init(fontData, fontEnd - fontData, 24) && font.setRenderOptions(options);
  printf("TEXT init_us=%lld error=%d cpu=%d\n", esp_timer_get_time() - start, font.lastInitError(),
         CONFIG_ESP_DEFAULT_CPU_FREQ_MHZ);
  textMemory("font");
  if (!ok) return false;
  // Allocate after the display to preserve its contiguous 52 KiB block.
  auto* cache = new (std::nothrow) pocket::text::Cache;
  if (!cache) return false;
  const int length = inputEnd - inputText;
#ifdef A4_MIXED
  Font italic;
  auto* marked = new (std::nothrow) uint16_t[length];
  int n = marked ? pocket::text::emphasis(inputText, length, marked) : -1;
  pocket::text::Family<Font> family{font, &italic};
  ok = n > 0 && italic.init(italicData, italicEnd - italicData, 24) && italic.setRenderOptions(options);
  textMemory("mixed");
  if (ok) ok = textPass(family, 24, marked, n, *cache) && textPass(family, 20, marked, n, *cache);
  delete[] marked;
#else
  ok = textPass(font, 24, inputText, length, *cache) && textPass(font, 20, inputText, length, *cache);
#endif
  delete cache;
  return ok;
}
