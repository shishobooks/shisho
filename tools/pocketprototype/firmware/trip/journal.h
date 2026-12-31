#pragma once
#include <cstdint>
#include <cstring>

// One small, little-endian snapshot per file. No pointers or credentials.
namespace trip {
inline uint32_t checksum(const void* ptr, unsigned length) {
  auto* bytes = static_cast<const uint8_t*>(ptr);
  uint32_t r = ~0u;
  while (length--) {
    r ^= *bytes++;
    for (int bit=0; bit<8; ++bit) r = (r>>1) ^ ((r&1) ? 0xedb88320u : 0u);
  }
  return ~r;
}

struct Record {
  uint32_t magic, run, book, original, generation, acked, count, spine, offset;
  struct Visit { uint32_t start, seconds, spine, offset; } visits[24];
  // SHR2 keeps the legacy text fields in place, using the reserved tail
  // for image ordinals. Older readers must reject records they cannot replay.
  uint16_t element, padding, elements[24];
  uint32_t reserved[9], crc;

  void seal() { crc = checksum(this,sizeof(*this)-4); }
  void begin(uint32_t id, uint32_t file, uint32_t inventory) {
    *this = {};
    magic = 0x31524853;
    run = id;
    book = file;
    original = inventory;
    seal();
  }
  bool position(uint32_t chapter, uint32_t at, uint32_t ordinal=0) {
    if (ordinal > UINT16_MAX) return false;
    if (ordinal) magic = 0x32524853;
    element = ordinal;
    spine = chapter;
    offset = at;
    ++generation;
    seal();
    return true;
  }
  bool add(uint32_t start, uint32_t seconds, uint32_t chapter, uint32_t at, uint32_t ordinal=0) {
    if (ordinal > UINT16_MAX || acked || count >= 24 || seconds < 3 || seconds > 90 || start < 1600000000 ||
        (count && start < visits[count-1].start + visits[count-1].seconds)) return false;
    elements[count] = ordinal;
    visits[count++] = {start,seconds,chapter,at};
    return position(chapter,at,ordinal);
  }
  bool acknowledge(uint32_t id, uint32_t digest) {
    if (!count || acked || run != id || crc != digest) return false;
    acked = 1;
    position(spine,offset,element);
    return true;
  }
};
static_assert(sizeof(Record)==512);
inline bool valid(const Record& r,uint32_t id,uint32_t file) {
  if (r.magic==0x31524853) {
    if (r.element) return false;
    for (auto ordinal : r.elements) if (ordinal) return false;
  } else if (r.magic!=0x32524853) return false;
  return id && r.run==id && r.book==file &&
         r.acked<=1 && r.count>0 && r.count<=24 && r.generation>=r.count &&
         r.crc==checksum(&r,sizeof r-4);
}
inline bool accept(Record& current,const Record& next,unsigned length) {
  if (length!=sizeof next || !valid(next,current.run,current.book) ||
      next.original!=current.original || next.generation<=current.generation ||
      next.count<current.count || current.acked ||
      std::memcmp(next.elements,current.elements,current.count*sizeof(uint16_t)) ||
      std::memcmp(next.visits,current.visits,current.count*sizeof(Record::Visit))) return false;
  current=next;
  return true;
}
}
