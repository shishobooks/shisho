#include "journal.h"
#include "battery.h"
#include <cassert>
#include <cstring>

int main() {
  using namespace trip;
  assert(phase(0,false,100)==Phase::settle);
  assert(phase(1,false,80)==Phase::baseline);
  for (int i=2;i<18;++i) {
    assert(phase(i,false,80)==(i<10 ? Phase::absent : Phase::join));
    assert(phase(i,true,80)==Phase::done);
    assert(phase(i,false,15)==Phase::done);
    assert(phase(i,false,-1)==Phase::done);
  }
  assert(phase(18,false,80)==Phase::done);
  constexpr int minutes[] = {0,15,45,105,225,345,465,480};
  for (unsigned i=0;i<8;++i) {
    auto step = nightStep(i,true,false,75);
    assert(step.at == minutes[i]*60 && step.radio == (i<7));
    assert(!nightStep(i,false,false,75).radio);
    assert(!nightStep(i,true,true,75).radio);
    assert(!nightStep(i,true,false,15).radio);
    assert(!nightStep(i,true,false,-1).radio);
  }
  assert(nightStep(1,false,false,75).at==8*3600);
  assert(nightStep(2,false,false,75).at==-1);
  assert(nightStep(8,true,false,75).at==-1);
  Record images{};
  images.begin(4,5,6);
  assert(images.add(1780000000, 6, 7, 13, 1));
  auto previous=images;
  assert(images.add(1780000007, 5, 7, 13, 2));
  auto edited=images;
  edited.elements[0]=2;
  edited.seal();
  assert(!accept(previous,edited,sizeof edited));
  assert(accept(previous,images,sizeof images));
  assert(previous.element==2 && previous.elements[0]==1 && previous.elements[1]==2);
  assert(previous.acknowledge(4,previous.crc) && previous.element==2);
  assert(!images.add(1780000022,4,7,13,65536));
  Record a{};
  assert(!valid(a, 1, 2));
  a.begin(1,2,3);
  assert(!a.acknowledge(1,2));
  assert(!a.add(1780000000, 91, 1, 4));
  assert(a.add(1780000000, 20, 1, 4));
  assert(!a.add(1780000001, 20, 2, 3));
  assert(a.add(1780000022, 30, 2, 3));
  a.position(2, 6);
  assert(valid(a,1,2));
  assert(!valid(a,2,2) && !valid(a,1,3));
  auto b = a;
  assert(!b.acknowledge(2,a.crc));
  assert(!b.acknowledge(1,a.crc+1));
  assert(b.acknowledge(1,a.crc));
  for (unsigned n=0;n<sizeof b;++n) {
    Record broken{};
    memcpy(&broken,&b,n);
    assert(!accept(a,broken,n));
  }
  assert(accept(a,b,sizeof b));
  assert(a.acked && !a.add(1780000080,5,3,4));
  auto bad = b;
  bad.visits[0].seconds++;
  assert(!valid(bad,1,2));
  auto old = b;
  old.begin(1,2,3);
  assert(!accept(a,old,sizeof old));
}
