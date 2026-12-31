#pragma once

namespace pocket::card {
// Zero-based spine item and Unicode code-point offset in its original body.
// No line breaks inserted by the renderer count towards the source offset.
struct Origin {
  int spine = -1, offset = -1, element = 0;
  bool operator==(Origin other) const { return spine == other.spine && offset == other.offset && element == other.element; }
};

struct Origins {
  // Consecutive source characters need just one record. Split only at a
  // file boundary, a synthetic line break, or a change in whitespace.
  struct Run { int start, end; Origin source; };
  Run runs[4096];
  int count = 0;

  bool append(int at, Origin pos) {
    if (count) {
      auto& last = runs[count-1];
      if (!pos.element && !last.source.element && last.end == at && last.source.spine == pos.spine &&
          last.source.offset + at - last.start == pos.offset) {
        ++last.end;
        return true;
      }
    }
    if (count == 4096) return false;
    runs[count++] = {at,at+1,pos};
    return true;
  }

  Origin at(int i) const {
    int lo = 0, hi = count;
    while (lo < hi) {
      int mid = (lo+hi)/2;
      if (runs[mid].end <= i) lo = mid+1;
      else hi = mid;
    }
    if (lo == count) return {};
    auto& r = runs[lo];
    return {r.source.spine,r.source.offset + (i > r.start ? i-r.start : 0),r.source.element};
  }

  int locate(Origin p) const {
    int earlier = -1;
    for (int i = 0; i < count; ++i) {
      const auto& r = runs[i];
      if (r.source.spine != p.spine || r.source.element != p.element) continue;
      if (p.element) {
        if (r.source == p) return r.start;
        continue;
      }
      if (p.offset < r.source.offset) return earlier < 0 ? r.start : earlier;
      int delta = p.offset-r.source.offset;
      if (delta < r.end-r.start) return r.start+delta;
      earlier = r.end-1;
    }
    return -1;
  }
};
}  // namespace pocket::card
