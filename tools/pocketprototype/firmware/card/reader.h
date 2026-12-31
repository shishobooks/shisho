// Input sampling stays independent of rendering and storage. Only the
// separate trip build persists visits from the foreground reader.
struct Press { int step, ms; };
struct InputQueue {
  QueueHandle_t events;
  bool overflow = false;
};

#ifdef A4_NATIVE_CARD
bool touchPending;
void joinTouch() {
  if (!touchPending) return;
  ulTaskNotifyTake(pdTRUE,portMAX_DELAY);
  touchPending = false;
}
// Keep I2C and e-ink waits off the physical button sampling task.
struct TouchInput {
  QueueHandle_t events;
  TaskHandle_t owner;
  bool overflow = false;
};
void sampleScreen(void* context) {
  auto& input = *static_cast<TouchInput*>(context);
  shisho::a4::PressTracker tracker;
  shisho::a4::TouchReport sample{};
  unsigned good=0, lost=0, retries=0, taps=0, home=0;
  while (!ulTaskNotifyTake(pdTRUE,pdMS_TO_TICKS(24))) {
    if (!shisho::a4::sampleTouch(sample,retries)) {
      tracker.cancel();
      ++lost;
      continue;
    }
    ++good;
    const auto event = tracker.update(sample);
    if (!event.kind) continue;
    const bool center = event.kind==shisho::a4::Press::Home;
    if (center) ++home;
    else ++taps;
#ifndef A4_REPLAY
    Press key{center ? 0 : (event.across<320 ? -1 : 1), int(esp_timer_get_time()/1000)};
    if (!xQueueSend(input.events,&key,0)) input.overflow = true;
#endif
  }
  printf("LOCAL touch=%u lost=%u retries=%u taps=%u home=%u\n",good,lost,retries,taps,home);
  xTaskNotifyGive(input.owner);
  vTaskDelete(nullptr);
}
#endif

void sampleKeys(void* context) {
  auto& input = *static_cast<InputQueue*>(context);
  pocket::SideButton buttons[3]{};
  TickType_t tick = xTaskGetTickCount();
#ifdef A4_REPLAY
  const auto start = esp_timer_get_time();
#endif
  for (;;) {
    auto now = esp_timer_get_time();
#ifdef A4_REPLAY
    const int elapsed = (now-start)/1000;
    auto tap = [elapsed](int ms) { return elapsed >= ms && elapsed < ms+60; };
    // Use the original physical Next intervals. Two taps arrive during
    // refresh. Include a long hold, then return across the boundary.
    bool down[] = {tap(6200) || tap(6440) || (elapsed >= 10800 && elapsed < 11200),
                   tap(3700) || tap(3970) || tap(4250) || tap(15100),tap(19400)};
#else
    bool down[] = {!gpio_get_level(GPIO_NUM_5),!gpio_get_level(GPIO_NUM_7),
                   bool(gpio_get_level(GPIO_NUM_8))};
#endif
    for (int i = 0; i < 3; ++i) {
      if (!buttons[i].sample(down[i])) continue;
      Press key{i == 2 ? 0 : i ? 1 : -1,int(now/1000)};
      if (!xQueueSend(input.events,&key,0)) input.overflow = true;
    }
    xTaskDelayUntil(&tick,pdMS_TO_TICKS(10));
  }
}

struct VisitLog {
  struct Row { int start, seconds, group, page; pocket::card::Origin source; };
  Row rows[64];
  int count = 0, since = 0;
  bool finished = false;
  bool record(int at, pocket::card::Window& window) {
    pocket::Reading visit{};
    visit.since = since;
    int seconds = int(visit.elapsed(at,3000,90000)/1000);
    if (!seconds) return true;
    if (count == 64) return false;
#ifdef A4_TRIP
    if (!saveVisit(since,seconds,window.anchor.spine,window.anchor.offset,window.anchor.element)) return false;
#endif
    rows[count++] = {since,seconds,window.current().group,window.page,window.anchor};
    return true;
  }
  void emit() const {
    for (int i = 0; i < count; ++i) {
      const auto& row = rows[i];
      printf("VISIT id=%d start_ms=%d seconds=%d group=%d page=%d spine=%d offset=%d element=%d\n",
             i,row.start,row.seconds,row.group,row.page,row.source.spine,row.source.offset,row.source.element);
    }
  }
};

template<class Load, class Family>
bool handleKeys(pocket::card::Window& w, pocket::text::Cache& cache, Load& load, Family& family,
                int groups, InputQueue& input, VisitLog& log) {
  const auto start = esp_timer_get_time();
  auto ms = []() { return int(esp_timer_get_time()/1000); };
  log.since = ms();
  int presses = 0;
  bool exit = false;
  int idle = log.since+650;
  while (!exit && esp_timer_get_time()-start < 150000000) {
    if (idle && ms() >= idle) { panel.controllerIdle(); idle = 0; }
    Press key;
    if (!xQueueReceive(input.events,&key,pdMS_TO_TICKS(20))) continue;
    const auto previous = w.visible;
    const auto& slot = w.current();
    int page = w.page;
    int last = log.count;
    if (!log.record(key.ms,w)) return false;
    do {
      if (!key.step) { exit = true; break; }
      bool edge = key.step > 0 ? w.current().group == groups-1 && w.visible.end == w.current().size
                               : w.current().group == 0 && !w.page;
      if (!edge && !w.turn(key.step,groups,load,cache,family)) return false;
      printf("KEY n=%d step=%d ms=%d wait=%d group=%d page=%d spine=%d offset=%d edge=%d\n",
             ++presses,key.step,key.ms,ms()-key.ms,w.current().group,w.page,w.anchor.spine,w.anchor.offset,edge);
      // Do not overwrite the old text while its pixels are on the panel.
      if (&slot != &w.current()) break;
    } while (xQueueReceive(input.events,&key,0));
    if (&slot == &w.current() && page == w.page) {
      if (!exit) log.count = last;
      continue;
    }
#ifdef A4_OVERLAY
    static unsigned paints = 0;
    paint(cache,slot.text,previous,w,shisho::a4::cleanOnTurn(++paints));
#else
    paint(cache,slot.text,previous,w,false);
#endif
    log.since = ms();
    idle = log.since+650;
  }
  if (!exit && !log.record(ms(),w)) return false;
  printf("KEYS presses=%d visits=%d exit=%d at=%d\n",presses,log.count,exit,ms());
  log.emit();
#ifdef A4_REPLAY
  return exit && presses == 7 && log.count == 4;
#else
  return true;
#endif
}

#ifdef A4_REPLAY
template<class Load, class Family>
bool checkPositions(pocket::card::Window& w, pocket::text::Cache& cache, Load& load, Family& family,
                    const pocket::card::Index& idx, VisitLog& log) {
  using namespace pocket::card;
  auto* small = external<Window>();
  auto* other = external<pocket::text::Cache>();
  if (!small || !other) return false;
  other->reset(20);
  auto here = w.anchor;
  if (!small->seek(here,idx,load,*other,family)) return false;
  paint(*other,w.current().text,w.visible,*small,false,&cache);
  if (!w.seek(small->anchor,idx,load,cache,family) || !(w.anchor == here)) return false;
  paint(cache,small->current().text,small->visible,w,false,other);
  panel.controllerIdle();
  printf("RESUME spine=%d offset=%d page24=%d page20=%d element=%d\n",here.spine,here.offset,w.page,small->page,here.element);
  if (!w.jump(0,idx.groups,load,cache,family)) return false;
  int page = 0, checked = 0;
  do {
    ++page;
    const auto anchor = w.anchor;
    auto& slot = w.current();
    if (anchor.spine < 0) return false;
    {
      int pos = slot.origins.locate(anchor);
      if (pos < slot.starts[w.page] || pos >= w.visible.end ||
          !small->seek(anchor,idx,load,*other,family)) return false;
      auto& alt = small->current();
      if (pos < alt.starts[small->page] || pos >= small->visible.end ||
          !(small->anchor == anchor)) return false;
      int original = w.page;
      if (!w.seek(small->anchor,idx,load,cache,family) || w.page != original) return false;
      if (anchor.element) {
        printf("IMAGE page=%d group=%d local=%d spine=%d offset=%d element=%d\n",
               page,slot.group,w.page,anchor.spine,anchor.offset,anchor.element);
      } else {
        int n = 0;
        uint16_t sample[24];
        while (n < 24 && pos+n < slot.size && slot.text[pos+n] > ' ' &&
               slot.origins.at(pos+n) == Origin{anchor.spine,anchor.offset+n}) {
          sample[n] = slot.text[pos+n] & 0x7fff;
          ++n;
        }
        auto crc = esp_rom_crc32_le(0,reinterpret_cast<uint8_t*>(sample),2*n);
        printf("LOC page=%d group=%d local=%d spine=%d offset=%d chars=%d crc=%08x\n",
               page,slot.group,w.page,anchor.spine,anchor.offset,n,unsigned(crc));
      }
      ++checked;
    }
    vTaskDelay(1);
    if (slot.group == idx.groups-1 && w.visible.end == slot.size) break;
  } while (w.turn(1,idx.groups,load,cache,family));
  printf("REFLOW pages=%d checked=%d\n",page,checked);
  if (w.current().group != idx.groups-1 || w.visible.end != w.current().size) return false;
#ifdef A4_BRIDGE
  // Wait for a test-server reply only after all scripted visits are closed.
  // The panel still shows the original resume page. Recreate its old plane
  // before applying the new position. The scan itself never drew a frame.
  if (!w.seek(here,idx,load,cache,family)) return false;
  puts("BRIDGE ready");
  fflush(stdout);
  uint8_t packet[24]{};
  unsigned got = 0;
  auto timeout = esp_timer_get_time()+30000000;
  while (got < sizeof packet && esp_timer_get_time() < timeout) {
    got += usb_serial_jtag_ll_read_rxfifo(packet+got,sizeof packet-got);
    vTaskDelay(1);
  }
  Origin remote;
  if (got != sizeof packet || esp_rom_crc32_le(0,packet,20) != u32(packet+20) ||
      !decodeTarget(packet,files[0].crc,log.count,remote)) return false;
  const auto old = w.visible;
  const auto* previous = w.current().text;
  if (!w.seek(remote,idx,load,cache,family) || !small->seek(w.anchor,idx,load,*other,family)) return false;
  paint(cache,previous,old,w,false);
  paint(*other,w.current().text,w.visible,*small,false,&cache);
  if (!w.seek(small->anchor,idx,load,cache,family)) return false;
  paint(cache,small->current().text,small->visible,w,false,other);
  int pos = w.current().origins.locate(remote);
  if (!(w.anchor == remote) || pos < w.current().starts[w.page] || pos >= w.visible.end ||
      pos < small->current().starts[small->page] || pos >= small->visible.end) return false;
  // This synchronous trial has one immutable batch. A reply for another
  // book or a different number of visits cannot clear it.
  log.finished = u32(packet+16) == 1;
  log.count = 0;
  printf("BRIDGE status=%s pending=%d\n",log.finished ? "complete" : "reading",log.count);
  printf("BRIDGE applied spine=%d offset=%d group=%d page24=%d page20=%d pos=%d range=%d-%d\n",
         remote.spine,remote.offset,w.current().group,w.page,small->page,pos,w.current().starts[w.page],w.visible.end);
#endif
  return true;
}
#endif

#ifdef A4_STRESS
// Repeat isolated turns after the scripted reader test. Keep the touch
// sampler active, but never count artificial dwell time as a visit.
template<class Load, class Family>
bool stress(pocket::card::Window& w, pocket::text::Cache& cache, Load& load,
            Family& family, int groups) {
  struct Sample { pocket::card::Origin anchor; uint32_t crc; };
  auto* seen = static_cast<Sample*>(heap_caps_malloc(51*sizeof(Sample),MALLOC_CAP_SPIRAM));
  if (!seen) return false;
  for (int i=0;i<=50;++i) new (&seen[i]) Sample{};
  seen[0] = {w.anchor, paint(cache,nullptr,{},w,true)};
  for (int step=1;step<=100;++step) {
    delay(550);
    panel.controllerIdle();
    if (freeink::uc8279cA4Driver()._screenOn) return false;
    const int group = w.current().group;
    const bool clean = shisho::a4::cleanOnTurn(step);
    const auto start = esp_timer_get_time();
    if (!w.turn(step<=50 ? 1 : -1,groups,load,cache,family)) return false;
    const auto ready = esp_timer_get_time();
    const auto crc = paint(cache,nullptr,{},w,clean);
    const auto end = esp_timer_get_time();
    if (!gpio_get_level(GPIO_NUM_41)) return false;
    if (step<=50) seen[step] = {w.anchor,crc};
    else if (!(seen[100-step].anchor==w.anchor) || seen[100-step].crc!=crc) return false;
    printf("STRESS step=%d clean=%d boundary=%d prepare_us=%u total_us=%u free=%u largest=%u\n",
           step,clean,group!=w.current().group,unsigned(ready-start),unsigned(end-start),
           unsigned(heap_caps_get_free_size(MALLOC_CAP_SPIRAM)),
           unsigned(heap_caps_get_largest_free_block(MALLOC_CAP_SPIRAM)));
  }
  heap_caps_free(seen);
  return true;
}
#endif

bool exercise(Source& source, pocket::card::Book& book, pocket::card::Window& w, pocket::text::Cache& cache) {
  using namespace pocket::card;
  const auto& idx = book.index;
  auto load = [&](int group, uint16_t* text, int n, Origins& map) {
    return book.load(source,group,text,n,&map);
  };
  LazyFace regular(1), italic(2);
  pocket::text::Family<LazyFace> family{regular,&italic};
  cache.reset(24);
  int group = trialPair(idx);
#ifdef A4_REPLAY
  int target = -1;
#else
  int target = 0;
  for (auto pin : {GPIO_NUM_5,GPIO_NUM_7,GPIO_NUM_8}) {
    gpio_set_direction(pin,GPIO_MODE_INPUT);
    gpio_set_pull_mode(pin,pin == GPIO_NUM_8 ? GPIO_PULLDOWN_ONLY : GPIO_PULLUP_ONLY);
  }
#endif
  if (!w.select(group,target,idx.groups,load,cache,family)) return false;
  paint(cache,nullptr,{},w,true);
#ifdef A4_NATIVE_CARD
  joinTouch();
#endif
  printf("OPEN book=%08x group=%d page=%d spine=%d offset=%d\n",files[0].crc,group,w.page,w.anchor.spine,w.anchor.offset);
  auto* log = external<VisitLog>();
  if (!log) return false;
  InputQueue input{xQueueCreate(32,sizeof(Press))};
  TaskHandle_t task = nullptr;
  if (!input.events || xTaskCreatePinnedToCore(sampleKeys,"keys",3072,&input,5,&task,xPortGetCoreID()) != pdPASS) return false;
#ifdef A4_NATIVE_CARD
  TouchInput screen{input.events,xTaskGetCurrentTaskHandle()};
  TaskHandle_t sampler = nullptr;
  if (shisho::a4::touch && xTaskCreatePinnedToCore(sampleScreen,"touch",4096,&screen,4,&sampler,xPortGetCoreID()) != pdPASS)
    puts("LOCAL touch unavailable");
#endif
  bool ok = handleKeys(w,cache,load,family,idx.groups,input,*log);
#ifdef A4_STRESS
  if (ok) ok = stress(w,cache,load,family,idx.groups);
#endif
#ifdef A4_NATIVE_CARD
  if (sampler) {
    xTaskNotifyGive(sampler);
    ulTaskNotifyTake(pdTRUE,portMAX_DELAY);
    ok = ok && !screen.overflow;
  }
#endif
  vTaskDelete(task);
  vQueueDelete(input.events);
  if (!ok || input.overflow) return false;
#ifdef A4_TRIP
  return savePosition(w.anchor.spine,w.anchor.offset,w.anchor.element);
#elif defined(A4_REPLAY)
  return checkPositions(w,cache,load,family,idx,*log);
#else
  return true;
#endif
}
