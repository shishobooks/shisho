#pragma once
#include <cstdint>
#include <cstring>

namespace pocket::text {
// Mixed Latin fixture only. Reserve the high bit of the cache key for
// italic and leave spaces and paragraph boundaries visible to the wrapper.
inline int emphasis(const uint16_t* in, int length, uint16_t* out) {
  int n = 0;
  bool italic = false;
  for (int i = 0; i < length; ++i) {
    uint16_t cp = in[i];
    if (cp >= 0x5800) return -1;
    if (cp == '*') italic = !italic;
    else out[n++] = cp | (italic && cp > ' ' ? 0x8000 : 0);
  }
  return italic ? -1 : n;
}

template<class Font>
struct Family {
  Font& regular;
  Font* italic;
  Font& face(uint16_t key) { return (key & 0x8000) ? *italic : regular; }
  int advance(uint16_t key, int px, int flags) {
    return face(key).advance(key & 0x7fff, px, flags);
  }
  auto rasterize(uint16_t key, int px) {
    return face(key).rasterize(key & 0x7fff, px);
  }
  int kerning(uint16_t a, uint16_t b, int px, int flags) {
    if ((a ^ b) & 0x8000) return 0;
    return face(a).kerning(a & 0x7fff, b & 0x7fff, px, flags);
  }
};

// One 32-pixel column of a text line, top pixel first. A pair of masks
// lets us derive 32 three-tone transitions without a second page history.
struct Column {
  uint32_t black, gray;
#ifdef A4_NATIVE_CARD
  uint32_t light;
#endif
};
struct Planes { uint32_t high, low; };
constexpr Planes transition(Column old, Column next) {
  const uint32_t clear = (old.black | old.gray) & ~(next.black | next.gray);
  return {next.black | clear, (next.gray & ~old.gray) | clear};
}

struct Line { int begin, end; };
struct Page {
  Line lines[22]{};
  int end = 0;
};

struct Cache {
  struct Letter {
    uint16_t cp, offset;
    int16_t bearing, advance;
    uint16_t width;
  };
#ifdef A4_CARD
  // Keep glyphs from both sides of a chapter boundary in external RAM.
  static constexpr int glyphs = 256, pairBits = 12;
  using Key = uint32_t;
  Column columns[4096]{};
#else
  static constexpr int glyphs = 128, pairBits = 10;
  using Key = uint16_t;
  Column columns[1024]{};
#endif
  Letter letters[glyphs]{};
  static constexpr int pairCount = 1 << pairBits;
  struct Pair { Key key; int16_t adjustment; };
  Pair pairs[pairCount]{};
  int used = 0, count = 0, size = 24, measured = 0;

  void reset(int px) {
    used = count = measured = 0;
    size = px;
    for (auto& letter : letters) letter = {};
    for (auto& pair : pairs) pair = {};
  }

  Pair* lookup(const Letter* a, const Letter* b) {
    // Letter slots remain fixed for this font size and passage.
    const Key key = 1 + (a - letters) * glyphs + (b - letters);
    unsigned slot = (key * 2654435761u) >> (32-pairBits);
    for (int i = 0; i < pairCount; ++i) {
      Pair& p = pairs[(slot + i) % pairCount];
      if (p.key == key) return &p;
      if (!p.key) {
        p.key = key;
        ++measured;
        return &p;
      }
    }
    return nullptr;
  }

  Letter* find(uint16_t cp) {
    for (unsigned i = 0; i < glyphs; ++i) {
      Letter& g = letters[(cp + i) % glyphs];
      if (!g.cp || g.cp == cp) return &g;
    }
    return nullptr;
  }

  template<class Font>
  Letter* get(Font& font, uint16_t cp) {
    if (!cp || (cp >= 0xd800 && cp <= 0xdfff)) return nullptr;
    Letter* g = find(cp);
    if (!g || g->cp) return g;
    // FreeInk measures with the linear advance. The hinted bitmap's
    // rounded advance can otherwise change line breaks.
    const int advance = font.advance(cp, size, 0);
    const auto* bitmap = font.rasterize(cp, size);
    if (!bitmap || int(bitmap->width) > int(sizeof columns / sizeof columns[0]) - used || advance < 0) return nullptr;
    const int top = 24 + bitmap->yoff;
    if (top < 0 || top + bitmap->height > 32) return nullptr;
    *g = {cp, uint16_t(used), int16_t(bitmap->xoff), int16_t(advance), uint16_t(bitmap->width)};
    for (int x = 0; x < bitmap->width; ++x) {
      Column& dst = columns[used++];
      dst = {};
      for (int y = 0; y < bitmap->height; ++y) {
        uint8_t a = bitmap->pixels[y * bitmap->width + x];
        const uint32_t mask = 1u << (31 - top - y);
#ifdef A4_NATIVE_CARD
        if (a >= 213) dst.black |= mask;
        else if (a >= 128) dst.gray |= mask;
        else if (a >= 43) dst.light |= mask;
#else
        if (a >= 192) dst.black |= mask;
        else if (a >= 64) dst.gray |= mask;
#endif
      }
    }
    ++count;
    return g;
  }

  // Plain paragraphs for the timing trial. Positions are UTF-16 units
  // within the fixture, never publication locators.
  template<class Font>
  int wrap(Font& font, const uint16_t* s, int n, int start, int width, Line& line) {
    while (start < n && s[start] == ' ') ++start;
    line = {start, start};
    int gap = -1, x = 0;
    Letter* last = nullptr;
    for (int i = start; i < n; ++i) {
      if (s[i] == '\n') return i + 1;
      if (s[i] == ' ') gap = i;
      Letter* g = get(font, s[i]);
      if (!g) return -1;
      if (last) {
        const int before = measured;
        Pair* pair = lookup(last, g);
        if (!pair) return -1;
        if (measured != before) pair->adjustment = font.kerning(last->cp, g->cp, size, 0);
        x += pair->adjustment;
      }
      last = g;
      x += g->advance;
      if (x > width) {
        if (i == start) return -1;
        if (gap < 0) return i;
        line.end = gap;
        return gap + 1;
      }
      line.end = i + 1;
    }
    return n;
  }

  template<class Font>
  bool layout(Font& font, const uint16_t* s, int n, int start, Page& page) {
    if (start < 0 || start >= n) return false;
    for (auto& line : page.lines) {
      start = wrap(font, s, n, start, 504, line);
      if (start < 0) return false;
    }
    page.end = start;
    return true;
  }

  void draw(const uint16_t* s, Line line, Column* row) {
    int pen = 24;
    const Letter* last = nullptr;
    for (int i = line.begin; i < line.end; ++i) {
      const Letter& g = *find(s[i]);
      if (last) pen += lookup(last, &g)->adjustment;
      last = &g;
      for (int x = 0; x < g.width; ++x) {
        const int at = pen + g.bearing + x;
        if (at < 0 || at >= 552) continue;
        auto& dst = row[at];
        const auto& src = columns[g.offset + x];
        dst.black |= src.black;
        dst.gray = (dst.gray | src.gray) & ~dst.black;
#ifdef A4_NATIVE_CARD
        dst.light = (dst.light | src.light) & ~(dst.black | dst.gray);
#endif
      }
      pen += g.advance;
    }
  }

  // Keep this stack space separate from FreeType's rasterizer scratch.
  __attribute__((noinline)) void encode(const uint16_t* s, const Page& old, const Page& next,
                                        uint8_t* plane, bool high, const uint16_t* previous = nullptr, Cache* prior = nullptr) {
    std::memset(plane, 0, 52992);
    for (int i = 0; i < 22; ++i) {
      Column a[552]{}, b[552]{};
      (prior ? prior : this)->draw(previous ? previous : s, old.lines[i], a);
      draw(s, next.lines[i], b);
      for (int x = 0; x < 552; ++x) {
        auto bits = transition(a[x], b[x]);
        // sendGray3Plane consumes wire order directly. The SDK reverses
        // framebuffer rows only for writeFrame, so portrait x is wire row x.
        int at = x * 96 + 4 * (i + 1);
        auto word = __builtin_bswap32(high ? bits.high : bits.low);
        std::memcpy(plane + at, &word, 4);
      }
    }
  }
};
}  // namespace pocket::text
