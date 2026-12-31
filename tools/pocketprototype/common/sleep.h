#pragma once

#include <algorithm>
#include <cstdint>
#include <cstdio>
#include <cstring>

namespace pocket {

// The desktop clock and the real wake timer use the same backoff.
constexpr int nextDelay(int current) { return std::min(7200, 2 * current); }

struct Retry {
  int delay = 0, attempts = 0;
  int64_t due = 0;
  bool low = false;

  void arm(int64_t now, bool pending) {
    due = pending && delay && !low ? now + delay : 0;
  }

  void advance(int64_t now) {
    while (due && due <= now) {
      ++attempts;
      delay = nextDelay(delay);
      due += delay;
    }
  }
};

struct Battery {
  int mv, percent;
};

// Legacy boards report only voltage. Use a conservative bench cutoff there
// instead of guessing a percentage from a potentially noisy ADC sample.
inline bool hasCharge(Battery b) {
  return b.percent < 0 ? b.mv >= 3800 : b.percent > 15 && b.percent <= 100;
}

inline Battery legacyVoltage(int pinMv) {
  int mv = (pinMv * 1559 + 500) / 1000;
  return {mv >= 2500 && mv <= 4500 ? mv : 0, -1};
}

// A single synthetic visit, retained across deep sleep. Bound the bench
// experiment to four background wakes even if the receiver never comes up.
struct Trial {
  uint32_t id;
  int attempts;
  bool pending;
  int delay;

  bool start(uint32_t token, int seconds) {
    if (pending || seconds < 10 || seconds > 7200) return false;
    *this = {token, 0, true, seconds};
    return true;
  }

  bool allowed(Battery b) const { return pending && hasCharge(b); }
  int dueIn() const { return pending && attempts ? delay : 0; }
  void pause() { delay = 0; }

  void sent(bool ack) {
    if (!pending) return;
    ++attempts;
    if (ack) pending = false;
    if (ack || attempts >= 5) pause();
    else if (attempts > 1) delay = nextDelay(delay);
  }
};

// CW2015 reports 305 microvolts per step and 1/256 percent per SOC unit.
inline Battery gauge(const uint8_t* r, uint8_t mode) {
  int mv = (((r[0] & 63) * 256 + r[1]) * 305 + 500) / 1000;
  int soc = r[2] * 256 + r[3];
  if ((mode & 0xc0) == 0xc0 || mv < 2500 || mv > 4500 || soc > 25600) return {0, -1};
  return {mv, (soc + 128) / 256};
}

// Only the standalone lab receiver on a private IPv4 LAN is supported.
inline bool validTarget(const char* host, int port) {
  unsigned a, b, c, d;
  char extra;
  if (port < 1 || port > 65535 ||
      std::sscanf(host, "%3u.%3u.%3u.%3u%c", &a, &b, &c, &d, &extra) != 4 ||
      b > 255 || c > 255 || d > 255) return false;
  char expected[16];
  std::snprintf(expected, sizeof expected, "%u.%u.%u.%u", a, b, c, d);
  if (std::strcmp(host, expected) != 0) return false;
  return a == 10 || (a == 192 && b == 168) || (a == 172 && b >= 16 && b <= 31);
}

}  // namespace pocket
