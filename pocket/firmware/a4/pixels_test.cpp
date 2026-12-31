#include "pixels.h"
#include <array>
#include <cassert>
int main() {
  using namespace shisho::a4;
  std::array<uint8_t,52992> plane;
  plane.fill(255);
  // Match the wire order after the SDK reverses the framebuffer rows.
  storeColumn(plane.data(), 3, 0, 0x7ffffffe);
  assert(plane[548*96]==0x7f && plane[548*96+3]==0xfe);
  storeColumn(plane.data(), 551, 23, 0x01234567);
  assert(plane[92]==1 && plane[95]==0x67 && plane[96]==255);
  const auto pass = overlay(0x80000000,0x40000000,0x20000000);
  assert(pass.base==0x1fffffff && pass.oldMask==0x60000000 && pass.newMask==0x40000000);
  assert(grayTables[1][1]==0x83 && grayTables[1][2]==3 && grayTables[3][1]==0x86);
  assert(grayTables[0]==grayTables[2] && grayTables[0]==grayTables[4]);
  const auto shades = absolute(0x80000000,0x40000000,0x20000000);
  assert(shades.high==0x3fffffff && shades.low==0x5fffffff);
  // Exercise two complete 10-turn cycles.
  for (unsigned i=1;i<=20;++i) assert(cleanOnTurn(i)==(i==10 || i==20));
  assert(!cleanOnTurn(0));
  for (unsigned i=0;i<5;++i) {
    for (unsigned drive=0;drive<256;drive+=64) {
      const auto value = shortDrive(i,drive | 33);
      assert((value&0xc0)==drive && (value&63)==(i ? 16 : 18));
    }
  }
}
