#pragma once
#include "sleep.h"
namespace trip {
enum class Phase { settle, baseline, absent, join, done };
constexpr Phase phase(unsigned i,bool usb,int soc) {
  if (usb || soc<=15 || soc>100 || i>=18) return Phase::done;
  if (!i) return Phase::settle;
  if (i==1) return Phase::baseline;
  return i<10 ? Phase::absent : Phase::join;
}

// The control stays asleep for the whole window. Offset each alarm from
// the first sample so association time cannot lengthen the measured night.
struct NightStep { int at; bool radio; };
constexpr NightStep nightStep(unsigned index, bool pending, bool usb, int soc) {
  constexpr int end = 8*3600;
  if (usb || soc<=15 || soc>100) return {-1,false};
  if (!pending) return {index==0 ? 0 : index==1 ? end : -1,false};
  int at=0, delay=15*60;
  for (unsigned i=0;i<index;++i) {
    if (at==end) return {-1,false};
    at=std::min(end,at+delay);
    delay=pocket::nextDelay(delay);
  }
  return {at,at<end};
}
}
