#pragma once
#include <cstdint>

// Adapter for the pinned driver's full, fast and absolute grayscale paths.
// Never substitute a different transition waveform for the missing Gray3 data.
namespace freeink {
bool loadPanelBanks();
const uint8_t* panelRecord(unsigned bank, unsigned index);
constexpr unsigned A4_UC8279C_LUT_LENGTH = 49;
constexpr unsigned A4_UC8279C_GRAY_RECORD_LENGTH = 42;
constexpr unsigned A4_UC8279C_FAST_AFTER_UI_EXTRA_FRAMES = 12;
constexpr unsigned A4_UC8279C_FAST_DARK_HELD_BLACK_FRAMES = 8;
constexpr unsigned A4_UC8279C_FAST_DARK_END_WHITE_FRAMES = 1;
#define A4_UC8279C_LUT_20 panelRecord(0,0)
#define A4_UC8279C_LUT_21 panelRecord(0,1)
#define A4_UC8279C_LUT_22 panelRecord(0,2)
#define A4_UC8279C_LUT_23 panelRecord(0,3)
#define A4_UC8279C_LUT_24 panelRecord(0,4)
#define A4_UC8279C_FAST_LUT_20 panelRecord(1,0)
#define A4_UC8279C_FAST_LUT_21 panelRecord(1,1)
#define A4_UC8279C_FAST_LUT_22 panelRecord(1,2)
#define A4_UC8279C_FAST_LUT_23 panelRecord(1,3)
#define A4_UC8279C_FAST_LUT_24 panelRecord(1,4)
#define A4_UC8279C_GRAY_LUT panelRecord(2,0)
}  // namespace freeink
