#pragma once
#include <algorithm>
#include <cstdint>

namespace pocket {

struct Place {
  unsigned chapter = 1, page = 1, anchor = 0, size = 24;
  bool finished = false;
};

enum class Turn { Stay, Page, Chapter, Finish };

inline Turn turn(Place& p, int direction, unsigned pages, unsigned chapters) {
  if (direction > 0) {
    if (p.page < pages) { ++p.page; return Turn::Page; }
    if (p.chapter == chapters) return Turn::Finish;
    ++p.chapter;
    p.page = 1;
  } else {
    if (p.page > 1) { --p.page; return Turn::Page; }
    if (p.chapter == 1) return Turn::Stay;
    --p.chapter;
    // The caller can select the last page once it has laid out the chapter.
  }
  return Turn::Chapter;
}

// No filesystem, radio, platform clock, screen or allocator dependencies.
struct Reading {
  Place place, visitStart;
  unsigned visitPages = 0;
  int64_t since = 0, nextCheckpoint = 0;

  void begin(int64_t now, int minimum, int idle, bool paused) {
    nextCheckpoint = paused ? 0 : now + std::clamp(15, minimum, idle);
    since = now;
    visitStart = place;
  }
  int64_t elapsed(int64_t now, int minimum, int idle) const {
    return now - since < minimum ? 0 : std::min<int64_t>(idle, now - since);
  }
  void checkpointed(int64_t now, int idle) {
    nextCheckpoint = now >= since + idle ? 0 : std::min(now + 15, since + idle);
  }
  void shift(int64_t delta) {
    since += delta;
    if (nextCheckpoint) nextCheckpoint += delta;
  }
};

// The HID host decodes the report descriptor before dispatching usage pairs.
// A repeated notification for a held button never turns another page.
struct Turner {
  unsigned keyboard = 0, consumer = 0;
  bool reverse = false;
  int report(unsigned page, unsigned usage) {
    if (page != 7 && page != 12) return 0;
    auto& last = page == 7 ? keyboard : consumer;
    if (last == usage) return 0;
    last = usage;
    int direction = 0;
    if (page == 7) {
      if (usage == 0x4e || usage == 0x4f || usage == 0x51 || usage == 0x2c) direction = 1;
      if (usage == 0x4b || usage == 0x50 || usage == 0x52) direction = -1;
    } else {
      if (usage == 0xe9 || usage == 0xb5) direction = 1;
      if (usage == 0xea || usage == 0xb6) direction = -1;
    }
    return reverse ? -direction : direction;
  }
};
}
