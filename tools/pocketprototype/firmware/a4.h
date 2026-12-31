#pragma once

#include <cstdint>

namespace pocket {

// Portrait with the USB port at the bottom. The panel has 552 rows of
// 768 pixels, most significant bit first, with zero for black.
inline void inkPixel(uint8_t* frame, int x, int y) {
  frame[(551 - x) * 96 + y / 8] &= ~(0x80u >> (y % 8));
}

// Sample every 10 ms independently of panel refreshes. Debounce the
// release as well, so contact bounce cannot turn a second page.
struct SideButton {
  bool previous = false, held = false;

  bool sample(bool down) {
    const bool changed = down == previous && down != held;
    previous = down;
    if (changed) held = down;
    return changed && down;
  }
};

// Apply presses in order, including at either end of the sample. Adding
// the deltas first would turn Next then Previous on the last page into a no-op.
struct PageTarget {
  int page, count;

  bool turn(int step) {
    if (page + step < 0 || page + step >= count) return false;
    page += step;
    return true;
  }
};

}  // namespace pocket
