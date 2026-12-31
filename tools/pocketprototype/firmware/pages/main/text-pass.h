void textMemory(const char* phase) {
  printf("TEXT %s heap=%u min=%u largest=%u stack=%u\n", phase, unsigned(esp_get_free_heap_size()),
         unsigned(esp_get_minimum_free_heap_size()),
         unsigned(heap_caps_get_largest_free_block(MALLOC_CAP_8BIT)),
         unsigned(uxTaskGetStackHighWaterMark(nullptr)));
  fflush(stdout);
}

template<class Font>
bool textPass(Font& font, int px, const uint16_t* passage, int length, pocket::text::Cache& cache) {
  using namespace pocket::text;
  cache.reset(px);
  auto& driver = freeink::uc8279cA4Driver();
  auto& bus = panel._bus;
  auto* plane = panel.getFrameBuffer();
  Page visible{};
  int starts[4]{};
  uint32_t expected[4]{};
  int turn = 0;
  for (int target : {0, 1, 2, 1, 0, 1, 2, 1, 0}) {
    const bool ahead = turn > 4;
    if (turn == 0) {
      memset(plane, 0xff, 52992);
      panel.displayBuffer(EInkDisplay::FULL_REFRESH);
      driver.hardwareReset(bus);
      driver.initController(bus, freeink::Uc8279cA4Driver::Session::Gray3);
    }
    auto idle = [&]() {
      delay(650);
      panel.controllerIdle();
      delay(300);
    };
    if (turn && !ahead) idle();
    Page page;
    const auto start = esp_timer_get_time();
    const int before = cache.count;
    if (!cache.layout(font, passage, length, starts[target], page)) {
      printf("TEXT layout failed letters=%d cols=%d pairs=%d\n", cache.count, cache.used, cache.measured);
      return false;
    }
    const auto laidOut = esp_timer_get_time();
    starts[target + 1] = page.end;
    cache.encode(passage, visible, page, plane, true);
    const auto upper = esp_rom_crc32_le(0, plane, 52992);
    const auto ready = esp_timer_get_time();
    if (ahead) idle();
    auto send = esp_timer_get_time();
    driver.ensurePowerOn(bus);
    driver.sendGray3Plane(bus, true, plane);
    // Reuse the same 52 KiB after the synchronous transfer finishes.
    const auto second = esp_timer_get_time();
    cache.encode(passage, visible, page, plane, false);
    const auto encoded = esp_timer_get_time();
    driver.sendGray3Plane(bus, false, plane);
    const uint8_t interval = 0;
    bus.cmdData(0x50, &interval, 1);
    driver.loadGray3Lut(bus, true, turn != 0);
    const auto refresh = esp_timer_get_time();
    driver.refresh(bus);
    const auto done = esp_timer_get_time();
    const uint32_t crc = esp_rom_crc32_le(upper, plane, 52992);
    if (ahead && expected[turn - 5] != crc) {
      puts("TEXT transition mismatch");
      return false;
    }
    if (turn && !ahead) expected[turn - 1] = crc;
    printf("TEXT px=%d page=%d ahead=%d range=%d-%d new=%d glyphs=%d cols=%d pairs=%d crc=%08x\n",
           px, target + 1, ahead, starts[target], page.end, cache.count - before, cache.count,
           cache.used, cache.measured, unsigned(crc));
    printf("TEXT layout_us=%lld high_crc_us=%lld low_us=%lld send_us=%lld busy_us=%lld total_us=%lld\n",
           laidOut - start, ready - laidOut, encoded - second, refresh - send - (encoded - second),
           done - refresh, done - (ahead ? send : start));
    textMemory("painted");
    visible = page;
    ++turn;
  }
  return true;
}
