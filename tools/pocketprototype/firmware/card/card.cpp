#ifdef A4_TRIP
#include <ff.h>
#include <diskio_impl.h>
#include <diskio_sdmmc.h>
#include <esp_http_client.h>
#include <esp_sleep.h>
#include <sys/time.h>
#include "hardware.h"
#include "journal.h"
#include "battery.h"
#include <driver/usb_serial_jtag.h>
#else
#include "readonly.h"
#endif
#include <esp_system.h>
#include <esp_psram.h>
#include <sdmmc_cmd.h>
#include <driver/sdspi_host.h>
#include <diskio.h>
#include <BoardConfig.h>
#include <EInkDisplay.h>
#include <FtFont.h>
#include <miniz.h>
#include <new>
#include "Uc8279cA4Driver.h"
#include "UcVcom.h"
#include "text.h"
#include "book.h"
#include "a4.h"
#include <hal/usb_serial_jtag_ll.h>
#include "reading.h"
#ifdef A4_NATIVE_CARD
#include "touch-io.h"
#include "pixels.h"
#include "banks.h"
#endif
#include <freertos/queue.h>
#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <esp_rom_crc.h>
#include <esp_timer.h>
#include <esp_heap_caps.h>
#include <cstdio>
#include <cstring>
#include <initializer_list>
#ifdef A4_TRIP
static sdmmc_card_t card;
#else
#if !CONFIG_APP_BUILD_TYPE_RAM || !CONFIG_SPIRAM_MODE_OCT || !FF_FS_READONLY || FF_USE_MKFS
#error expected a RAM test with read-only storage
#endif

// The standard RAM startup also initializes the SPI flash bus for PSRAM.
// No flash updates are needed. Leave the write protections alone.
extern "C" esp_err_t __wrap_bootloader_flash_unlock() { return ESP_OK; }

// FatFs has no write entry point in this target.
static sdmmc_card_t card;
DSTATUS disk_initialize(BYTE) { return STA_PROTECT; }
DSTATUS disk_status(BYTE) { return STA_PROTECT; }
DRESULT disk_read(BYTE, BYTE* data, LBA_t sector, UINT count) {
  if (sector >= card.csd.capacity || count > card.csd.capacity - sector) return RES_PARERR;
  return sdmmc_read_sectors(&card, data, sector, count) == ESP_OK ? RES_OK : RES_ERROR;
}

#endif

namespace freeink {
uint8_t ucVcomFromHistory(uint8_t fallback) { return fallback; }
bool ucvcom::record(uint8_t) { return false; }
bool ucvcom::saveCalibration(const uint8_t (&)[3]) { return false; }
bool ucvcom::measureA4(EpdBus&, uint8_t&, bool) { return false; }
bool ucRecordVcomReading(EpdBus&, ucvcom::Window) { return false; }
}  // namespace freeink

namespace {
EInkDisplay panel(0, 0, 0, 0, 0, 0);
#include "text-pass.h"

struct Input { const char* path; unsigned bytes, crc; };
#include "fixture.h"
uint8_t* loaded[sizeof files / sizeof files[0]]{};
#ifdef A4_TRIP
bool runMounted();
bool saveVisit(unsigned start, unsigned seconds, unsigned spine, unsigned offset, unsigned element);
bool savePosition(unsigned spine, unsigned offset, unsigned element);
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
#ifdef A4_TRIP
  constexpr int addresses[] = {0x51, 0x62};
#else
  constexpr int addresses[] = {0x40, 0x51, 0x62};
#endif
  for (int a : addresses)
    ok = ok && i2c_master_probe(bus, a, 40) == ESP_OK;
  i2c_del_master_bus(bus);
  return ok;
}

bool loadFile(unsigned i) {
  constexpr unsigned chunk = 4096;
  if (loaded[i]) return true;
  auto start = esp_timer_get_time();
  FIL f;
  const Input& input = files[i];
  auto rc = f_open(&f, input.path, FA_READ);
  if (rc != FR_OK) {
    printf("CARD index=%u open=%d\n", i, int(rc));
    return false;
  }
  loaded[i] = static_cast<uint8_t*>(heap_caps_malloc(input.bytes, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
  auto* buf = heap_caps_malloc(chunk,MALLOC_CAP_INTERNAL | MALLOC_CAP_DMA);
  bool ok = buf && loaded[i] && f_size(&f) == input.bytes;
  while (ok && f_tell(&f) < input.bytes) {
    unsigned at = f_tell(&f), n = input.bytes - at;
    if (n > chunk) n = chunk;
    unsigned got = 0;
    ok = f_read(&f, buf, n, &got) == FR_OK && got == n;
    if (ok) memcpy(loaded[i] + at, buf, n);
  }
  heap_caps_free(buf);
  f_close(&f);
  auto end = esp_timer_get_time();
  if (ok) ok = esp_rom_crc32_le(0, loaded[i], input.bytes) == input.crc;
  printf("CARD index=%u bytes=%u read_ms=%u match=%d\n", i, input.bytes, unsigned((end-start)/1000), ok);
  if (!ok) {
    heap_caps_free(loaded[i]);
    loaded[i] = nullptr;
  }
  return ok;
}

bool navigate();
[[maybe_unused]] bool loadFiles() {
  for (unsigned i = 0; i < sizeof(files)/sizeof(Input); ++i) if (!loadFile(i)) return false;
  return true;
}

bool storage() {
  if (!recognized() || esp_psram_get_size() != 8388608) return false;
#ifdef A4_TRIP
  gpio_hold_dis(GPIO_NUM_6);
#endif
  if (gpio_set_level(GPIO_NUM_6, 0) || gpio_set_direction(GPIO_NUM_6, GPIO_MODE_OUTPUT)) return false;
  vTaskDelay(pdMS_TO_TICKS(120));
  spi_bus_config_t cfg{};
  cfg.mosi_io_num = 38;
  cfg.miso_io_num = 40;
  cfg.sclk_io_num = 39;
  cfg.quadwp_io_num = -1;
  cfg.quadhd_io_num = -1;
  cfg.max_transfer_sz = 4096;
  if (spi_bus_initialize(SPI3_HOST, &cfg, SPI_DMA_CH_AUTO) != ESP_OK) return false;
  sdmmc_host_t host = SDSPI_HOST_DEFAULT();
  host.max_freq_khz = 20000;
  sdspi_device_config_t dev = SDSPI_DEVICE_CONFIG_DEFAULT();
  dev.host_id = SPI3_HOST;
  dev.gpio_cs = GPIO_NUM_47;
  sdspi_dev_handle_t handle;
  bool ok = false;
  if (sdspi_host_init() == ESP_OK && sdspi_host_init_device(&dev, &handle) == ESP_OK) {
    host.slot = handle;
    auto status = sdmmc_card_init(&host, &card);
    printf("CARD init=%d sectors=%u sector_size=%u\n", status, unsigned(card.csd.capacity), unsigned(card.csd.sector_size));
    if (status == ESP_OK && card.csd.sector_size == 512) {
#ifdef A4_TRIP
      ff_diskio_register_sdmmc(0,&card);
#endif
      FATFS fs{};
      int rc = f_mount(&fs, "", 1);
      printf("CARD mount=%d type=%u\n", rc, unsigned(fs.fs_type));
#ifdef A4_TRIP
      if (!rc && fs.fs_type == FS_FAT32) ok = runMounted();
#else
      if (!rc) ok = chapter[0] ? loadFiles() : navigate();
#endif
      f_mount(nullptr, "", 0);
#ifdef A4_TRIP
      ff_diskio_unregister(0);
#endif
    }
    sdspi_host_remove_device(handle);
    sdspi_host_deinit();
  }
  spi_bus_free(SPI3_HOST);
  return ok;
}

// Compute the remaining transitions without extra physical refreshes.
// The independent host checker compares each pair of planes and page range.
template<class Family>
bool checkChapter(Family& family, int size, const uint16_t* text, int n, pocket::text::Cache& cache) {
  auto* plane = panel.getFrameBuffer();
  pocket::text::Page old{};
  cache.reset(size);
  int page = 0;
  while (old.end < n) {
    pocket::text::Page next{};
    if (!cache.layout(family, text, n, old.end, next) || next.end <= old.end) return false;
    uint32_t crc = 0;
    for (bool high : {true, false}) {
      cache.encode(text, old, next, plane, high);
      crc = esp_rom_crc32_le(crc, plane, 52992);
    }
    printf("CHAPTER px=%d page=%d range=%d-%d crc=%08x\n", size, ++page, old.end, next.end, unsigned(crc));
    old = next;
    vTaskDelay(1);
  }
  return true;
}

struct Source {
  FIL* file;
  unsigned bytes = 0;
  // Fail a requested read in software without disturbing the card.
  int failAfter = -1;
  bool read(unsigned at, void* dst, unsigned n) {
    if (failAfter == 0) {
      failAfter = -1;
      return false;
    }
    if (failAfter > 0) --failAfter;
    if (!file) {
      memcpy(dst, loaded[0]+at, n);
      return true;
    }
    if (f_lseek(file, at) != FR_OK || f_tell(file) != at) return false;
    while (n) {
      unsigned chunk = n > 4096 ? 4096 : n, got = 0;
      if (f_read(file, dst, chunk, &got) != FR_OK || got != chunk) return false;
      bytes += chunk;
      n -= chunk;
      dst = static_cast<uint8_t*>(dst) + chunk;
    }
    return true;
  }
  bool inflate(char* dst, unsigned n, const uint8_t* raw, unsigned len) {
    return tinfl_decompress_mem_to_mem(dst,n,raw,len,0) == n;
  }
  uint32_t crc(const char* data, unsigned n) {
    return esp_rom_crc32_le(0,reinterpret_cast<const uint8_t*>(data),n);
  }
};

template<class T>
T* external() {
  auto* arena = heap_caps_malloc(sizeof(T), MALLOC_CAP_SPIRAM);
  return arena ? new (arena) T : nullptr;
}

[[maybe_unused]] bool readBook() {
  using namespace pocket::card;
  Source source{nullptr};
  auto* zip = external<Archive>();
  auto* data = static_cast<char*>(heap_caps_malloc(Archive::limit+1,MALLOC_CAP_SPIRAM));
  auto* text = static_cast<uint16_t*>(heap_caps_malloc(Archive::limit*2,MALLOC_CAP_SPIRAM));
  if (!data || !text || !zip || !zip->open(source,files[0].bytes)) return false;
  const auto start = esp_timer_get_time();
  if (!zip->extract(source,chapter,data,Archive::limit+1)) return false;
  int n = paragraphs(data,strlen(data),text,Archive::limit);
  heap_caps_free(zip);
  heap_caps_free(data);
  printf("CARD unpack_us=%u chars=%d\n", unsigned(esp_timer_get_time()-start), n);
  if (n < 1) return false;
  using Font = freeink::font::FtFont;
  Font regular, italic;
  Font::RenderOptions opts;
  opts.hinting = Font::HintingMode::Light;
  const auto init = esp_timer_get_time();
  if (!regular.init(loaded[1], files[1].bytes, 24) || !regular.setRenderOptions(opts) ||
      !italic.init(loaded[2], files[2].bytes, 24) || !italic.setRenderOptions(opts)) return false;
  printf("CARD font_us=%u\n", unsigned(esp_timer_get_time()-init));
  auto* arena = heap_caps_malloc(sizeof(pocket::text::Cache), MALLOC_CAP_SPIRAM);
  if (!arena) return false;
  auto* cache = new (arena) pocket::text::Cache;
  pocket::text::Family<Font> family{regular, &italic};
  BoardConfig::ACTIVE.display.powerEnable = BoardConfig::PIN_UNASSIGNED;
  panel.begin();
  bool ok = panel.framebufferReady() && panel.getBufferSize() == 52992 &&
            panel._driver == &freeink::uc8279cA4Driver() &&
            textPass(family, 24, text, n, *cache) && textPass(family, 20, text, n, *cache) &&
            checkChapter(family, 24, text, n, *cache) && checkChapter(family, 20, text, n, *cache);
  panel.deepSleep();
  heap_caps_free(cache);
  textMemory(ok ? "complete" : "failed");
  return ok;
}
#include "navigation.h"
#ifdef A4_TRIP
#include "trip.inc"
#endif
}  // namespace
#ifndef A4_TRIP

extern "C" void app_main() {
  vTaskDelay(pdMS_TO_TICKS(800));
  printf("CARD psram=%u free=%u internal=%u\n",unsigned(esp_psram_get_size()),
         unsigned(heap_caps_get_free_size(MALLOC_CAP_SPIRAM)), unsigned(heap_caps_get_free_size(MALLOC_CAP_INTERNAL)));
#ifdef A4_NATIVE_CARD
  bool ok = freeink::loadPanelBanks() && storage();
  if (shisho::a4::touch) gpio_set_level(GPIO_NUM_3,0);
#else
  bool ok = storage() && (!chapter[0] || readBook());
#endif
  printf("CARD result=%d remaining=%u\n", ok, unsigned(heap_caps_get_free_size(MALLOC_CAP_SPIRAM)));
  puts("PAGES done");
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(500));
  esp_restart();
}
#endif
