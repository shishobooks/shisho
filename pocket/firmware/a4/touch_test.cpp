#include "touch.h"
#include <initializer_list>
#include <cassert>

int main() {
  using namespace shisho::a4;
  TouchReport out{};
  uint32_t sample[6]{0xffff8003, 0x11000034, 0x21000089, 0x03a01020, 0xffffffff, 0xffff8003};
  assert(decode(sample,out) && out.scan==0xffffffff && out.home && out.count==2);
  assert(out.contacts[0].id==1 && out.contacts[0].across==52 && out.contacts[0].down==640);
  assert(out.contacts[1].id==2 && out.contacts[1].across==137);
  for (int i : {0,4,5}) {
    sample[i] ^= 1;
    assert(!decode(sample,out) && out.count==2 && out.home);
    sample[i] ^= 1;
  }
  sample[2] = sample[1];
  assert(!decode(sample,out));
  sample[0]=sample[5]=0x8101;
  sample[4]=sample[2]=sample[3]=0;
  assert(!decode(sample,out));
  sample[1]=0x03a01020;
  assert(decode(sample,out) && out.cancel && out.home && !out.count && out.scan==0);
  sample[1]=0;
  for (unsigned header : {0x8004,0x8001,0x0000,0x8200}) {
    sample[0]=sample[5]=header;
    assert(!decode(sample,out));
  }
  sample[0]=sample[5]=0x8000;
  assert(decode(sample,out) && !out.count && !out.home && !out.cancel);
}
