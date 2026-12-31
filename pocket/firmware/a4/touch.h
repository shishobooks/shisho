#pragma once
#include <cstdint>

namespace shisho::a4 {
struct Contact {
  uint16_t id, across, down;
};
struct TouchReport {
  uint32_t scan;
  Contact contacts[2];
  unsigned count;
  bool home, cancel;
};

// GSLX680 lab v0.2.x. A single 24-byte little-endian burst can straddle
// publications. Preserve the last good sample on failure, even during a lift.
// The controller reports sensor coordinates. Apply panel calibration later.
inline bool decode(const uint32_t (&words)[6], TouchReport& out) {
  const uint32_t head = words[0], count = head & 255;
  if (head != words[5] || (head >> 16) != (words[4] & 0xffff) ||
      (head & 0xfe00) != 0x8000 || count > 3) return false;
  TouchReport next{};
  next.scan = words[4];
  next.cancel = head & 0x100;
  for (unsigned i = 1; i <= 3; ++i) {
    const uint32_t record = words[i];
    if (i > count) {
      if (record) return false;
    } else if (record == 0x03a01020) {
      if (i != count) return false;
      next.home = true;
    } else {
      const auto id = uint16_t(record >> 28);
      const auto x = uint16_t(record);
      const auto y = uint16_t((record >> 16) & 0xfff);
      if (next.cancel || id < 1 || id > 2 || x > 640 || y > 896 ||
          (next.count && id <= next.contacts[next.count-1].id)) return false;
      next.contacts[next.count++] = {id, x, uint16_t(896-y)};
    }
  }
  out = next;
  return true;
}
}  // namespace shisho::a4
