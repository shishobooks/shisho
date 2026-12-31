#pragma once
#include <cstdint>
#include <cstring>

namespace pocket::card {
inline unsigned u16(const uint8_t* p) { return p[0] | (unsigned(p[1]) << 8); }
inline unsigned u32(const uint8_t* p) { return u16(p) | (u16(p + 2) << 16); }

// Keep only the ZIP directory between requests. Scratch is shared by the
// optional ZIP comment scan and the compressed bytes of one member.
struct Archive {
  static constexpr unsigned limit = 128 * 1024;
  uint8_t directory[limit], scratch[limit];
  unsigned offset = 0, length = 0;

  template<class Source>
  bool open(Source& source, unsigned size) {
    if (size < 22 || !source.read(size-22, scratch, 22)) return false;
    unsigned at = 0;
    if (u32(scratch) != 0x06054b50 || u16(scratch+20)) {
      const unsigned tail = size < 65557 ? size : 65557;
      if (!source.read(size-tail, scratch, tail)) return false;
      at = tail - 22;
      while (u32(scratch+at) != 0x06054b50 || u16(scratch+at+20) != tail-at-22) {
        if (!at) return false;
        --at;
      }
    }
    const auto* end = scratch + at;
    const unsigned stop = size - 22 - u16(end+20);
    offset = u32(end+16);
    length = u32(end+12);
    if (offset > stop || length != stop-offset || length > limit || u32(end+4) ||
        u16(end+8) != u16(end+10) || !source.read(offset,directory,length)) return false;
    unsigned pos = 0;
    for (unsigned i = 0; i < u16(end+10); ++i) {
      const auto* e = directory+pos;
      if (length-pos < 46 || u32(e) != 0x02014b50 || u16(e+34)) return false;
      const unsigned n = 46 + u16(e+28) + u16(e+30) + u16(e+32);
      if (n > length-pos) return false;
      pos += n;
    }
    return pos == length;
  }

  template<class Source>
  bool extract(Source& source, const char* name, char* out, unsigned capacity) {
    const unsigned len = std::strlen(name);
    if (!len || len >= 256) return false;
    const uint8_t* entry = nullptr;
    for (unsigned pos = 0; pos < length;) {
      const auto* e = directory+pos;
      pos += 46 + u16(e+28) + u16(e+30) + u16(e+32);
      if (u16(e+28) == len && !std::memcmp(e+46,name,len)) {
        if (entry) return false;
        entry = e;
      }
    }
    if (!entry) return false;
    const unsigned local = u32(entry+42), method = u16(entry+10);
    const unsigned size = u32(entry+24), packed = u32(entry+20);
    if (!size || size >= capacity || size > limit || !packed || packed > limit ||
        (method != 0 && method != 8) || (!method && size != packed) ||
        local > offset || offset-local < 30+len || !source.read(local,scratch,30+len)) return false;
    const unsigned header = 30 + len + u16(scratch+28);
    if (u32(scratch) != 0x04034b50 || header > offset-local || u16(scratch+26) != len ||
        std::memcmp(scratch+30,name,len) || u16(scratch+8) != method ||
        ((u16(entry+8) | u16(scratch+6)) & 1) || packed > offset-local-header) return false;
    if (method) {
      if (!source.read(local+header,scratch,packed) || !source.inflate(out,size,scratch,packed)) return false;
    } else if (!source.read(local+header,out,size)) return false;
    out[size] = 0;
    return source.crc(out,size) == u32(entry+16) && !std::memchr(out,0,size);
  }
};
}  // namespace pocket::card
