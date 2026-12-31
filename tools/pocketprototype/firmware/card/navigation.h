// Included in the card trial's anonymous namespace.
struct LazyFace {
  using Font = freeink::font::FtFont;
  unsigned index;
  Font font;
  bool ready = false;
  explicit LazyFace(unsigned i) : index(i) {}
  int advance(uint32_t cp, int size, int flags) {
    if (!ready) {
      Font::RenderOptions opts;
      opts.hinting = Font::HintingMode::Light;
      ready = loadFile(index) && font.init(loaded[index],files[index].bytes,size) && font.setRenderOptions(opts);
    }
    return ready ? font.advance(cp,size,flags) : -1;
  }
  auto rasterize(uint32_t cp, int size) { return ready ? font.rasterize(cp,size) : nullptr; }
  int kerning(uint32_t a, uint32_t b, int size, int flags) { return font.kerning(a,b,size,flags); }
};

uint32_t paint(pocket::text::Cache& cache, const uint16_t* previous, const pocket::text::Page& old,
           pocket::card::Window& window, bool first, pocket::text::Cache* prior = nullptr) {
  auto& driver = freeink::uc8279cA4Driver();
  auto& bus = panel._bus;
  auto* plane = panel.getFrameBuffer();
#ifdef A4_NATIVE_CARD
  using namespace shisho::a4;
  const auto start = esp_timer_get_time();
#ifdef A4_OVERLAY
  // Prepare both masks before driving black. The delay before the gray
  // pass affects the shade. Both planes must be ready for transfer.
  static auto* marks = static_cast<uint8_t*>(heap_caps_malloc(2*52992,MALLOC_CAP_SPIRAM));
  const bool gray = marks != nullptr;
  if (gray) memset(marks,0,2*52992);
  memset(plane,0xff,52992);
  for (int i=0;i<22;++i) {
    pocket::text::Column row[552]{};
    cache.draw(window.current().text,window.visible.lines[i],row);
    for (int x=0;x<552;++x) {
      const auto c = row[x];
      const auto pass = overlay(c.black,c.gray,c.light);
      storeColumn(plane,x,i+1,gray ? pass.base : ~(c.black|c.gray));
      if (!gray) continue;
      storeColumn(marks,x,i+1,pass.oldMask);
      storeColumn(marks+52992,x,i+1,pass.newMask);
    }
  }
  uint32_t crc = esp_rom_crc32_le(0,plane,52992);
  if (gray) crc = esp_rom_crc32_le(crc,marks,2*52992);
  const auto ready = esp_timer_get_time();
  driver.setReaderRefresh(true);
  if (first || !gray) {
    driver.display(bus,plane,nullptr,first ? freeink::RefreshMode::Full : freeink::RefreshMode::Fast,false);
  } else {
    // Biblionaut's 16-drive + 2-rest cadence, applied to the verified
    // single-phase local bank. Keep the drive direction and all other
    // fields on the device. No temporary OLD baseline before the masks.
    driver.ensurePowerOn(bus);
    const uint8_t edge = 0xd7;
    bus.cmdData(0x50,&edge,1);
    for (unsigned i=0;i<5;++i) {
      Table record;
      memcpy(record.data(),freeink::panelRecord(1,i),record.size());
      record[1] = shortDrive(i,record[1]);
      bus.cmdData(0x20+i,record.data(),record.size());
    }
    driver.writeFrame(bus,0x13,plane);
    driver.refresh(bus);
  }
  if (gray) {
    const uint8_t edge = 0xd7;
    bus.cmdData(0x50,&edge,1);
    for (unsigned i=0;i<5;++i) bus.cmdData(0x20+i,grayTables[i].data(),grayTables[i].size());
    driver.writeFrame(bus,0x10,marks);
    driver.writeFrame(bus,0x13,marks+52992);
    // Restore the binary baseline for the next differential page. Reader
    // mode must reinforce retained black, including prior gray pixels.
    driver.refresh(bus,plane);
  }
#else
  const bool gray = prior != nullptr;
  uint32_t crc=0;
  if (gray) driver.beginGrayscale(bus,plane,freeink::GrayscaleMode::Absolute,freeink::RefreshMode::Full,true);
  for (int pass=0; pass<1+int(gray); ++pass) {
    memset(plane,0xff,52992);
    for (int i=0;i<22;++i) {
      pocket::text::Column row[552]{};
      cache.draw(window.current().text,window.visible.lines[i],row);
      for (int x=0;x<552;++x) {
        auto c = row[x];
        auto bits = absolute(c.black,c.gray,c.light);
        storeColumn(plane,x,i+1,pass ? bits.low : bits.high);
      }
    }
    crc=esp_rom_crc32_le(crc,plane,52992);
    if (!gray) break;
    if (!pass) driver.copyGrayscaleMsb(bus,plane);
    else driver.copyGrayscaleLsb(bus,plane);
  }
  const auto ready = esp_timer_get_time();
  if (gray) {
    if (!driver._grayLsb || !driver._grayMsb) abort();
    driver.displayGray(bus,plane,true,nullptr,false);
  } else {
    driver.setReaderRefresh(false);
    driver.display(bus,plane,nullptr,first ? freeink::RefreshMode::Full : freeink::RefreshMode::Fast,false);
  }
#endif
  printf("LOCAL gray=%d raster_us=%u display_us=%u idle=%d stack=%u\n",gray,
         unsigned(ready-start),unsigned(esp_timer_get_time()-ready),gpio_get_level(GPIO_NUM_41),
         unsigned(uxTaskGetStackHighWaterMark(nullptr)));
#else
  if (first) {
    memset(plane,0xff,52992);
    panel.displayBuffer(EInkDisplay::FULL_REFRESH);
    driver.hardwareReset(bus);
    driver.initController(bus,freeink::Uc8279cA4Driver::Session::Gray3);
  }
  uint32_t crc = 0;
  const auto start = esp_timer_get_time();
  for (bool high : {true,false}) {
    cache.encode(window.current().text,old,window.visible,plane,high,previous,prior);
    crc = esp_rom_crc32_le(crc,plane,52992);
    if (high) driver.ensurePowerOn(bus);
    driver.sendGray3Plane(bus,high,plane);
  }
  const uint8_t interval = 0;
  bus.cmdData(0x50,&interval,1);
  driver.loadGray3Lut(bus,true,!first);
  driver.refresh(bus);
#endif
  printf("NAV frame=%d/%d range=%d-%d crc=%08x display_us=%u\n",window.current().group,window.page,
         window.current().starts[window.page],window.visible.end,unsigned(crc),unsigned(esp_timer_get_time()-start));
#ifndef A4_READER
  delay(650);
  panel.controllerIdle();
  delay(300);
#endif
  return crc;
}

int trialPair(const pocket::card::Index& idx) {
  for (int i = 0; i+1 < idx.groups; ++i) {
    if (idx.start[i+1]-idx.start[i] > 1 && idx.start[i+2]-idx.start[i+1] > 1) return i;
  }
  return 0;
}

#ifdef A4_READER
#include "reader.h"
#else
bool exercise(Source& source, pocket::card::Book& book, pocket::card::Window& window, pocket::text::Cache& cache) {
  const auto& idx = book.index;
  LazyFace regular(1), italic(2);
  pocket::text::Family<LazyFace> family{regular,&italic};
  cache.reset(24);
  auto load = [&](int group, uint16_t* text, int n, pocket::card::Origins&) { return book.load(source,group,text,n); };
  if (idx.groups < 2) return false;
  // Prefer adjacent multi-document groups so the trial crosses both
  // internal file splits and a real table-of-contents boundary.
  int pair = trialPair(idx);
  bool first = true;
  auto show = [&](int group,int target,int dir) {
    const auto* previous = window.current().text;
    auto old = window.visible;
    auto before = source.bytes;
    auto begin = esp_timer_get_time();
    bool ok = dir ? window.turn(dir,idx.groups,load,cache,family)
                  : window.select(group,target,idx.groups,load,cache,family);
    printf("NAV planned=%d/%d dir=%d ok=%d bytes=%u total=%u prepare_us=%u\n",group,target,dir,ok,
           source.bytes-before,source.bytes,unsigned(esp_timer_get_time()-begin));
    if (!ok) return false;
    paint(cache,previous,old,window,first);
    first = false;
    return true;
  };
  if (!show(pair,0,0) || !show(pair,-1,0) || !show(0,0,1) || !show(0,0,-1) || !show(0,0,1) ||
      !show(idx.groups-1,-1,0) || window.turn(1,idx.groups,load,cache,family) ||
      !show(0,0,0) || window.turn(-1,idx.groups,load,cache,family)) return false;
  textMemory("navigation");
  // Separate the exhaustive walk from cold-open and visible turn timings.
  const auto start = esp_timer_get_time();
  auto* digests = static_cast<uint32_t*>(heap_caps_malloc(idx.groups*sizeof(uint32_t),MALLOC_CAP_SPIRAM));
  if (!digests) return false;
  auto digest = [](const pocket::card::Window::Slot& slot) {
    return esp_rom_crc32_le(0,reinterpret_cast<const uint8_t*>(slot.starts),(slot.pages+1)*sizeof(int));
  };
  int pages = 0;
  for (int g = 0; g < idx.groups; ++g) {
    if (window.current().group != g || window.page) return false;
    auto& slot = window.current();
    while (window.visible.end < slot.size) {
      if (!window.turn(1,idx.groups,load,cache,family)) return false;
      vTaskDelay(1);
    }
    pages += slot.pages;
    auto crc = esp_rom_crc32_le(0,reinterpret_cast<uint8_t*>(slot.text),slot.size*2);
    digests[g] = digest(slot);
    printf("NAV group=%d spine=%d-%d chars=%d pages=%d crc=%08x ranges=%08x\n",g,idx.start[g],idx.start[g+1],
           slot.size,slot.pages,unsigned(crc),unsigned(digests[g]));
    if (g == pair) {
      // Fail the payload after its local ZIP header, then retry normally.
      const int saved = window.page;
      const auto visible = window.visible;
      window.discardNeighbor();
      source.failAfter = 1;
      if (window.turn(1,idx.groups,load,cache,family) || source.failAfter != -1 ||
          &window.current() != &slot || window.page != saved ||
          memcmp(&window.visible,&visible,sizeof visible) || digest(slot) != digests[g]) return false;
    }
    if (g+1 < idx.groups && !window.turn(1,idx.groups,load,cache,family)) return false;
  }
  if (window.turn(1,idx.groups,load,cache,family)) return false;
  printf("NAV retry=1 boundary=%d\n",pair);
  printf("NAV pages=%d ms=%u glyphs=%d pairs=%d bytes=%u\n",pages,unsigned((esp_timer_get_time()-start)/1000),
         cache.count,cache.measured,source.bytes);
  const auto reverse = esp_timer_get_time();
  int visited = 0;
  for (int g = idx.groups-1; g >= 0; --g) {
    const auto& slot = window.current();
    if (slot.group != g || window.page != slot.pages-1 || window.visible.end != slot.size ||
        digest(slot) != digests[g]) return false;
    for (int p = slot.pages-1; p >= 0; --p) {
      if (window.page != p || window.visible.end != slot.starts[p+1]) return false;
      ++visited;
      if ((p || g) && !window.turn(-1,idx.groups,load,cache,family)) return false;
      vTaskDelay(1);
    }
    if (digest(slot) != digests[g]) return false;
  }
  heap_caps_free(digests);
  if (visited != pages || window.turn(-1,idx.groups,load,cache,family)) return false;
  printf("NAV reverse=%d ms=%u\n",visited,unsigned((esp_timer_get_time()-reverse)/1000));
  return true;
}

#endif

bool navigate() {
  using namespace pocket::card;
  auto* book = external<Book>();
  auto* window = external<Window>();
  auto* cache = external<pocket::text::Cache>();
  FIL file;
  if (!book || !window || !cache || f_open(&file,files[0].path,FA_READ) != FR_OK) return false;
  Source source{&file};
  const auto start = esp_timer_get_time();
  bool ok = f_size(&file) == files[0].bytes && book->open(source,files[0].bytes);
  printf("NAV index=%d spine=%d groups=%d bytes=%u us=%u\n",ok,book->index.count,book->index.groups,
         source.bytes,unsigned(esp_timer_get_time()-start));
  if (ok) {
#ifdef A4_NATIVE_CARD
    // The controller boots independently while the panel clears. Join
    // before sampling or cleaning up, including failed book opens.
    touchPending = xTaskCreatePinnedToCore([](void* owner) {
      if (!shisho::a4::prepareBus() || !shisho::a4::startTouch()) {
        puts("LOCAL touch failed, keeping side buttons");
        if (shisho::a4::touch) gpio_set_level(GPIO_NUM_3,0);
        shisho::a4::touch=nullptr;
      }
      xTaskNotifyGive(static_cast<TaskHandle_t>(owner));
      vTaskDelete(nullptr);
    },"touch-init",4096,xTaskGetCurrentTaskHandle(),4,nullptr,xPortGetCoreID()) == pdPASS;
    textMemory("native");
#endif
    BoardConfig::ACTIVE.display.powerEnable = BoardConfig::PIN_UNASSIGNED;
    panel.begin();
    ok = panel.framebufferReady() && panel.getBufferSize() == 52992 &&
         panel._driver == &freeink::uc8279cA4Driver() && exercise(source,*book,*window,*cache);
#ifdef A4_NATIVE_CARD
    joinTouch();
#endif
    panel.deepSleep();
  }
  f_close(&file);
  textMemory(ok ? "complete" : "failed");
  return ok;
}
