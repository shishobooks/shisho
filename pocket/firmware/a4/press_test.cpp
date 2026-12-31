#include "press.h"
#include <cassert>

int main() {
  using namespace shisho::a4;
  PressTracker input;
  TouchReport down{1,{{1,160,300}},1,false,false}, up{2,{},0,false,false};
  auto sample = [&](TouchReport report) {
    static uint32_t scan=0xfffffffc;
    report.scan=scan++;
    return input.update(report);
  };
  assert(sample(down).kind==Press::None);
  assert(sample(down).kind==Press::None);
  const auto tap=sample(up);
  assert(tap.kind==Press::Tap && tap.across==160 && tap.down==300);
  assert(sample(up).kind==Press::None);
  auto home=up;
  home.home=true;
  assert(sample(home).kind==Press::Home);
  assert(sample(home).kind==Press::None);
  assert(sample(up).kind==Press::None);
  for (unsigned i=0;i<5;++i) {
    auto change=down;
    if (i==0) change.cancel=true;
    if (i==1) change.count=2;
    if (i==2) change.contacts[0].id=2;
    if (i==3) change.contacts[0].down+=100;
    if (i==4) change.home=true;
    assert(sample(down).kind==Press::None);
    assert(sample(change).kind==(i==4 ? Press::Home : Press::None));
    assert(sample(down).kind==Press::None);
    assert(sample(up).kind==Press::None);
  }
  assert(sample(down).kind==Press::None);
  input.cancel();
  assert(sample(up).kind==Press::None);
}
