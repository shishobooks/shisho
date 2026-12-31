// This fixture runs inside pages.cpp. The SDK normally keeps full masks
// and panel history in PSRAM, unavailable during a ROM load-ram session.
// Reconstruct old and new shades strip by strip from the embedded pages.
struct GrayScratch {
  uint8_t* lighten;
  uint8_t oldStrip[pocket::stripBytes], newStrip[pocket::stripBytes];
};
GrayScratch* scratch;
int previousPage, previousTones = 3, requestedTones = 3;

bool unpack(Frame& f, uint8_t* dst) {
  if (f.end - f.data < 2) return false;
  size_t bytes = f.data[0] + 256u * f.data[1];
  f.data += 2;
  if (size_t(f.end - f.data) < bytes) return false;
  auto n = tinfl_decompress_mem_to_mem(dst, pocket::stripBytes, f.data, bytes, TINFL_FLAG_PARSE_ZLIB_HEADER);
  f.data += bytes;
  return n == pocket::stripBytes;
}

// When three tones are requested, the second-refresh plane is unused.
// It can hold the next high plane while the framebuffer holds the low one.
struct Prepared {
  int next = -1;
  bool black = false, clear = false, lighten = false;
  int64_t unpackUs = 0;

  bool encode(int page, int tones, bool clean, bool cache) {
    *this = {};
    if (cache && (tones != 3 || clean)) return false;
    auto& bus = panel._bus;
    auto* low = panel.getFrameBuffer();
    uint8_t transition[256];
    for (int a = 0; a < 16; ++a)
      for (int b = 0; b < 16; ++b)
        transition[16 * a + b] = pocket::grayTransition(clean ? 3 : (a >> (previousTones == 4 ? 2 : 0)) & 3,
                                                        (b >> (tones == 4 ? 2 : 0)) & 3);
    Frame old = frames[previousPage], current = frames[page];

    int out = 0;
    uint8_t hi[96];

    if (!cache) bus.cmd(0x10);
    {
      freeink::EpdBus::Transaction txn;
      if (!cache) txn = bus.beginTxn();
      for (int x = 0; x < 552; x += pocket::stripRows) {
        auto before = esp_timer_get_time();
        if (!unpack(current, scratch->newStrip) || (!clean && !unpack(old, scratch->oldStrip))) return false;
        unpackUs += esp_timer_get_time() - before;
        for (int row = 0; row < pocket::stripRows; ++row) {
          for (int col = 0; col < 96; ++col) {
            uint8_t h = 0, l = 0, extra = 0;
            int index = (row * 96 + col) * 4;
            for (int b = 0; b < 4; ++b) {
              int from = scratch->oldStrip[index + b], to = scratch->newStrip[index + b];
              int c = transition[(from & 240) | (to >> 4)], d = transition[((from & 15) << 4) | (to & 15)];
              h = (h << 2) | (c & 2) | ((d >> 1) & 1);
              l = (l << 2) | ((c & 1) << 1) | (d & 1);
              extra = (extra << 2) | ((c & 4) >> 1) | ((d & 4) >> 2);
            }
            black |= (h & ~l) != 0;
            clear |= (h & l) != 0;
            lighten |= extra != 0;
            hi[col] = h;
            low[out] = l;
            if (!cache) scratch->lighten[out] = extra;
            ++out;
          }
          if (cache)
            memcpy(scratch->lighten + out - 96, hi, 96);
          else
            txn.writeBytes(hi, 96);
        }
      }
      memset(hi, 0, sizeof hi);
      if (!cache)
        for (int i = 0; i < 48; i++) txn.writeBytes(hi, 96);
    }
    if (out != 52992 || current.data != current.end || (!clean && old.data != old.end)) return false;

    next = page;
    return !cache || !lighten;
  }
};
Prepared prepared;

bool grayPaint(int next, int tones, bool clean) {
  auto& driver = freeink::uc8279cA4Driver();
  auto& bus = panel._bus;
  auto* low = panel.getFrameBuffer();
  const auto start = esp_timer_get_time();
  // Establish known ink before the first transition or a cleanup. A white
  // full refresh gives every pixel a defined starting state.
  if (clean) {
    memset(low, 0xff, 52992);
    panel.displayBuffer(EInkDisplay::FULL_REFRESH);
    driver.hardwareReset(bus);
    driver.initController(bus, freeink::Uc8279cA4Driver::Session::Gray3);
  } else {
    driver.ensurePowerOn(bus);
  }
  bool hit = !clean && tones == 3 && prepared.next == next;
  if (hit) {
    driver.sendGray3Plane(bus, true, scratch->lighten);
  } else if (!prepared.encode(next, tones, clean, false)) {
    return false;
  }
  prepared.next = -1;
  // Same transfer sequence as the pinned SDK's showGray3. Use its own
  // waveform selection, power handling, BUSY checks and refresh routines.
  driver.sendGray3Plane(bus, false, low);
  const uint8_t interval = 0;
  bus.cmdData(0x50, &interval, 1);
  driver.loadGray3Lut(bus, prepared.black, prepared.clear);
  const auto ready = esp_timer_get_time();
  driver.refresh(bus);
  const auto first = esp_timer_get_time();
  if (prepared.lighten) {
    driver.fillControllerRam(bus, 0x10, 0);
    driver.sendGray3Plane(bus, false, scratch->lighten);
    driver.loadGray3LightenLut(bus);
    driver.refresh(bus);
  }
  auto end = esp_timer_get_time();
  previousPage = next;
  previousTones = tones;
  printf(
      "GRAY tones=%d page=%d clean=%d hit=%d unpack=%lld prep=%lld first=%lld extra=%lld total=%lld free=%u "
      "stack=%u\n",
      tones, next + 1, clean, hit, hit ? 0LL : prepared.unpackUs / 1000, (ready - start) / 1000,
      (first - ready) / 1000, (end - first) / 1000, (end - start) / 1000,
      unsigned(esp_get_free_heap_size()), unsigned(uxTaskGetStackHighWaterMark(nullptr)));
  fflush(stdout);
  return true;
}

bool grayCompare() {
  if (panel._driver != &freeink::uc8279cA4Driver()) return false;
  auto* extra = static_cast<uint8_t*>(malloc(52992));
  scratch = static_cast<GrayScratch*>(calloc(1, sizeof(GrayScratch)));
  if (!extra || !scratch) {
    printf("GRAY no scratch largest=%u\n", unsigned(heap_caps_get_largest_free_block(MALLOC_CAP_8BIT)));
    return false;
  }
  scratch->lighten = extra;
#ifdef A4_PREFETCH
  // Use the same four measured turns as the uncached comparison. The
  // diagnostic knows the next page. Real reading will have cache misses.
  if (!grayPaint(0, 3, true)) return false;
  for (int next : {1, 2, 1, 0}) {
    const auto start = esp_timer_get_time();
    if (!prepared.encode(next, 3, false, true)) return false;
    printf("GRAY ahead_us=%lld\n", esp_timer_get_time() - start);
    delay(650);
    panel.controllerIdle();
    delay(300);
    if (!grayPaint(next, 3, false)) return false;
  }
  return true;
#else
  for (int tones : {3, 4}) {
    bool first = true;
    for (int page : {0, 1, 2, 1, 0}) {
      if (!grayPaint(page, tones, first)) return false;
      first = false;
      delay(650);
      panel.controllerIdle();
      delay(300);
    }
  }
  puts("GRAY manual");
  return grayPaint(0, 3, false);
#endif
}
