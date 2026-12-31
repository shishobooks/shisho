#pragma once
#include <cstdint>
#include <cstring>
#include "origins.h"

namespace pocket::card {
inline int paragraphs(const char* src, size_t n, uint16_t* dst, int capacity, bool book = false,
                      Origins* map = nullptr, int spine = 0, int base = 0, int* image = nullptr) {
  bool body = false;
  int raw = 0;
  int used = 0;
  bool active = false, italic = false, gap = false;
  for (size_t i = 0; i < n;) {
    if (src[i] == '<') {
      if (n-i >= 4 && !std::memcmp(src+i,"<!--",4)) {
        i += 4;
        while (i+3 <= n && std::memcmp(src+i,"-->",3)) ++i;
        if (i+3 > n) return -1;
        i += 3;
        continue;
      }
      size_t start = ++i;
      while (i < n && src[i] != '>') ++i;
      if (i == n) return -1;
      size_t len = 0;
      while (start + len < i && src[start + len] > ' ' && (len == 0 || src[start + len] != '/')) ++len;
      auto tag = [&](const char* t) { return len == std::strlen(t) && !std::memcmp(src + start, t, len); };
      ++i;
      if (tag("body")) body = true;
      if (tag("/body")) body = false;
      if (image && body && *image < 0 && (tag("img") || tag("svg") || tag("image"))) *image = raw;
      const bool open = tag("p") || (book && len == 2 && src[start] == 'h' && src[start+1] >= '1' && src[start+1] <= '6');
      const bool close = tag("/p") || (book && len == 3 && src[start] == '/' && src[start+1] == 'h' && src[start+2] >= '1' && src[start+2] <= '6');
      if (open) {
        if (active || used >= capacity) return -1;
        if (used) dst[used++] = '\n';
        active = true;
        gap = false;
      } else if (book && active && tag("br")) {
        if (used && dst[used-1] != '\n') {
          if (used == capacity) return -1;
          dst[used++] = '\n';
        }
        gap = false;
      } else if (close) {
        if (italic || !active) return -1;
        active = false;
      } else if (active && (tag("em") || tag("i"))) italic = true;
      else if (active && (tag("/em") || tag("/i"))) italic = false;
      continue;
    }
    unsigned cp = uint8_t(src[i++]);
    if (!active && !(map && body)) continue;
    if (cp == 13 && i < n && src[i] == 10) ++i;
    if (cp >= 128) {
      if (cp < 0xc2 || cp >= 0xf0) return -1;
      const int extra = cp < 0xe0 ? 1 : 2;
      cp &= 0x7f >> (extra + 1);
      for (int j = 0; j < extra; ++j) {
        if (i == n || (src[i] & 0xc0) != 0x80) return -1;
        cp = (cp << 6) | (src[i++] & 63);
      }
      if ((extra == 2 && cp < 2048) || cp >= 0x5800) return -1;
    }
    if (cp == '&') {
      if (!book) return -1;
      struct Entity { const char* name; unsigned value; };
      static constexpr Entity entities[] = {{"amp;",38},{"lt;",60},{"gt;",62},{"quot;",34},{"apos;",39},{"nbsp;",160}};
      cp = 0;
      for (auto e : entities) {
        size_t bytes = std::strlen(e.name);
        if (bytes <= n-i && !std::memcmp(src+i, e.name, bytes)) { cp = e.value; i += bytes; break; }
      }
      if (!cp) return -1;
    }
    if (body) ++raw;
    if (!active) continue;
    if (cp <= ' ' || cp == 160) {
      gap = used && dst[used - 1] != '\n';
      continue;
    }
    if (capacity - used < 1 + int(gap)) return -1;
    if (gap) {
      if (map && !map->append(base+used,{spine,raw-2})) return -1;
      dst[used++] = ' ';
    }
    if (map && (!body || !map->append(base+used,{spine,raw-1}))) return -1;
    gap = false;
    dst[used++] = uint16_t(cp | (italic ? 0x8000 : 0));
  }
  if (book) while (used && dst[used-1] == '\n') --used;
  return active || (!book && !used) ? -1 : used;
}
}  // namespace pocket::card
