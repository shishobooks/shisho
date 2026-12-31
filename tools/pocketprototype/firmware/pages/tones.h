#pragma once
#include <cstdint>

namespace pocket {
// Store both quantizations of one desktop pixel in a nibble. The low
// pair is three-tone, the high pair four-tone. Shade 3 is always white.
constexpr uint8_t graySample(int value) {
  int three = (value * 2 + 127) / 255;
  return ((value * 3 + 127) / 255) * 4 + (three == 2 ? 3 : three);
}

// Match the pinned A4 driver's Gray3 transition codes, including the
// additional lightening pass only on pixels newly becoming light gray.
constexpr uint8_t grayTransition(int from, int to) {
  if (to == 0) return 2;
  if (from == to) return 0;
  if (to == 3) return 3;
  if (to == 2) return from == 1 ? 4 : 5;
  return 1;
}
constexpr int stripRows = 24;
constexpr int stripBytes = stripRows * 768 / 2;
}  // namespace pocket
