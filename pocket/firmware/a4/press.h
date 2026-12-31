#pragma once
#include "touch.h"

namespace shisho::a4 {
struct Press {
  enum Kind { None, Tap, Home } kind;
  uint16_t across, down;
};

// Use only complete reports. Suppress taps after multiple contacts, a drag,
// or a lost sample. Home stays independent of screen contact tracking.
class PressTracker {
 public:
  explicit PressTracker(unsigned slop = 24) : slop_(slop) {}
  void cancel() { blocked_ = true; }
  Press update(const TouchReport& sample) {
    if (seen_ && scan_ == sample.scan) return {};
    seen_ = true;
    scan_ = sample.scan;
    const bool homeEdge = sample.home && !home_;
    home_ = sample.home;
    if (sample.cancel || sample.count > 1 || home_) cancel();
    if (homeEdge) return {Press::Home,0,0};
    if (!sample.count && !sample.cancel && !home_) {
      Press result{};
      if (start_.id && !blocked_) result = {Press::Tap,start_.across,start_.down};
      start_ = {};
      blocked_ = false;
      return result;
    }
    if (blocked_) return {};
    const auto& point = sample.contacts[0];
    if (!start_.id) start_ = point;
    if (point.id != start_.id || moved(point.across,start_.across) || moved(point.down,start_.down)) cancel();
    return {};
  }

 private:
  bool moved(unsigned a, unsigned b) const { return (a > b ? a-b : b-a) > slop_; }
  unsigned slop_;
  Contact start_{};
  uint32_t scan_{};
  bool seen_{}, blocked_{}, home_{};
};
}  // namespace shisho::a4
