#pragma once
#include <array>
#include <cstdint>
#include <cstring>

namespace shisho::a4 {
// Only the independent gray pass from chromanaut/biblionaut, MIT.
// hw/eegoreada4/waveforms.h at d9b2265c3ff06c4fa693d0092e57a2247fc9a50b.
// Copyright (c) 2026 chromanaut. See LICENSE.gslx680 for the shared notice.
// The base pass paints all ink black. OLD marks both grays and NEW marks
// just the darker ink. Unmarked black and white get no further drive.
struct Overlay { uint32_t base, oldMask, newMask; };
constexpr Overlay overlay(uint32_t black, uint32_t dark, uint32_t light) {
  return {~(black | dark | light), dark | light, dark};
}
using Table = std::array<std::uint8_t, 49>;
inline constexpr std::uint8_t kDarkFrames = 3;
inline constexpr std::uint8_t kLightFrames = 6;
static_assert(kDarkFrames > 0 && kDarkFrames < kLightFrames && kLightFrames <= 0x3F);
inline constexpr Table kGrayCommon = {{0x01, kLightFrames, 0x00, 0x00, 0x00, 0x01, 0x01}};
inline constexpr Table kGrayDark = {{0x01, 0x80U | kDarkFrames, kLightFrames - kDarkFrames, 0x00, 0x00, 0x01, 0x01}};
inline constexpr Table kGrayLight = {{0x01, 0x80U | kLightFrames, 0x00, 0x00, 0x00, 0x01, 0x01}};
inline constexpr Table grayTables[] = {kGrayCommon, kGrayDark, kGrayCommon, kGrayLight, kGrayCommon};

// Apply the published frame counts only to the verified single-phase
// fast bank. Record zero is the common electrode, with two rest frames.
constexpr uint8_t shortDrive(unsigned record, uint8_t phase) {
  return (phase & 0xc0) | (record ? 16 : 18);
}
constexpr bool cleanOnTurn(unsigned turn) { return turn && turn%10 == 0; }

struct Absolute { uint32_t high, low; };
// UC8279C absolute mode. White is 11, light 10, dark 01 and black 00.
constexpr Absolute absolute(uint32_t black, uint32_t dark, uint32_t light) {
  return {~(black | dark), ~(black | light)};
}

// A column of 32 portrait pixels, most significant pixel first. The SDK
// reverses the order of framebuffer rows on transfer in both absolute modes.
inline void storeColumn(uint8_t* plane, int x, int block, uint32_t bits) {
  const auto bytes = __builtin_bswap32(bits);
  std::memcpy(plane + (551-x)*96 + block*4, &bytes, 4);
}
}  // namespace shisho::a4
