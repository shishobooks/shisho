#pragma once

#include "../common/sleep.h"

namespace pocket {

// The USB bench command must return to the console without a Power press.
// Keep the evidence in RTC memory while USB disconnects between attempts.
enum class Step { offline, busy, ack, stop };
struct Bench {
  uint32_t id;
  int slept[4], result[4], elapsed[4];
  bool active;

  bool start(Trial& trial, uint32_t token) {
    if (!trial.start(token, 10)) return false;
    *this = {};
    id = token;
    active = true;
    return true;
  }
  Step step(const Trial& trial) const {
    if (!active || trial.id != id || !trial.pending) return Step::stop;
    switch (trial.attempts) {
      case 0: case 1: return Step::offline;
      case 2: return Step::busy;
      case 3: return Step::ack;
      default: return Step::stop;
    }
  }
  bool record(const Trial& trial, int ms, int code) {
    auto action = step(trial);
    if (action == Step::stop) return false;
    slept[trial.attempts] = ms;
    result[trial.attempts] = code;
    return code == (action == Step::offline ? -1 : action == Step::busy ? 503 : 204);
  }
};

}  // namespace pocket
