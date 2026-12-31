#pragma once
#include "archive.h"
#include "text.h"
#include "passage.h"

// Small, bounded EPUB 2 reader for the read-only trial. All paths are
// archive names. No link inside a book can cause a filesystem open.
namespace pocket::card {
using Path = char[256];

inline bool resolve(Path& out, const char* base, const char* href) {
  const char* slash = std::strrchr(base, '/');
  size_t n = slash ? size_t(slash - base + 1) : 0;
  if (n >= sizeof out || !*href || *href == '/' || *href == '#') return false;
  std::memcpy(out, base, n);
  while (*href && *href != '#') {
    if (!std::strncmp(href, "../", 3)) {
      if (!n) return false;
      --n;
      while (n && out[n-1] != '/') --n;
      href += 3;
      continue;
    }
    if (!std::strncmp(href, "./", 2)) { href += 2; continue; }
    const auto begin = n;
    while (*href && *href != '/' && *href != '#') {
      char c = *href++;
      if (!std::strncmp(href - 1, "%20", 3)) { c = ' '; href += 2; }
      if (n >= sizeof out - 1 || c < ' ' || c == ':' || c == '\\' || c == '%' || c == '?') return false;
      out[n++] = c;
    }
    if (n == begin || (n - begin <= 2 && out[begin] == '.' && out[n-1] == '.')) return false;
    if (*href == '/') {
      if (n >= sizeof out - 1) return false;
      out[n++] = *href++;
    }
  }
  out[n] = 0;
  return n && out[n-1] != '/';
}

struct Tag {
  const char *name, *attrs, *end;
  bool closing;
  bool is(const char* s) const {
    return size_t(attrs - name) == std::strlen(s) && !std::memcmp(name, s, attrs - name);
  }
  template<size_t N>
  bool get(const char* key, char (&out)[N]) const {
    const char* p = attrs;
    while (p < end) {
      while (p < end && *p <= ' ') ++p;
      const char* a = p;
      while (p < end && *p > ' ' && *p != '=') ++p;
      bool match = size_t(p-a) == std::strlen(key) && !std::memcmp(a,key,p-a);
      while (p < end && *p <= ' ') ++p;
      if (p == end || *p++ != '=') return false;
      while (p < end && *p <= ' ') ++p;
      if (p == end || (*p != '"' && *p != 39)) return false;
      char quote = *p++;
      const char* value = p;
      while (p < end && *p != quote) ++p;
      if (p == end) return false;
      if (match) {
        if (p == value || size_t(p-value) >= N) return false;
        std::memcpy(out, value, p-value);
        out[p-value] = 0;
        return true;
      }
      ++p;
    }
    return false;
  }
};

template<class Visit>
bool tags(const char* p, Visit visit) {
  while ((p = std::strchr(p, '<'))) {
    if (!std::strncmp(p, "<!--", 4)) {
      p = std::strstr(p+4, "-->");
      if (!p) return false;
      p += 3;
      continue;
    }
    ++p;
    bool closing = *p == '/';
    if (closing) ++p;
    const char* name = p;
    while (*p > ' ' && *p != '>' && *p != '/') {
      if (*p == ':') name = p + 1;
      ++p;
    }
    const char* attrs = p;
    char quote = 0;
    for (; *p && (quote || *p != '>'); ++p) {
      if (quote == *p) quote = 0;
      else if (!quote && (*p == '"' || *p == 39)) quote = *p;
    }
    if (!*p || !visit(Tag{name, attrs, p, closing})) return false;
    ++p;
  }
  return true;
}

struct Index {
  static constexpr int limit = 512;
  struct Item { char id[80]; Path href; };
  Item items[limit];
  int order[limit], start[limit+1];
  int total = 0, count = 0, groups = 0;
  Path opf{}, ncx{};
  const char* path(int i) const { return items[order[i]].href; }
  int find(const char* id) const {
    for (int i = 0; i < total; ++i) if (!std::strcmp(items[i].id,id)) return i;
    return -1;
  }
  bool container(const char* xml) {
    return tags(xml, [&](Tag t) {
      Path href;
      return t.closing || !t.is("rootfile") || *opf ||
             (t.get("full-path",href) && resolve(opf,"",href));
    }) && *opf;
  }
  bool package(const char* xml) {
    bool manifest = false, spine = false;
    return tags(xml, [&](Tag t) {
      char id[80];
      if (t.is("manifest")) manifest = !t.closing;
      if (t.is("spine")) {
        spine = !t.closing;
        if (spine && t.get("toc", id)) {
          int i = find(id);
          if (i < 0) return false;
          std::strcpy(ncx,items[i].href);
        }
      }
      if (t.closing) return true;
      if (manifest && t.is("item")) {
        Path href;
        if (total == limit || !t.get("id",id) || find(id) >= 0 || !t.get("href",href) ||
            !resolve(items[total].href,opf,href)) return false;
        std::strcpy(items[total++].id,id);
      }
      if (spine && t.is("itemref")) {
        if (count == limit || !t.get("idref",id)) return false;
        int i = find(id);
        if (i < 0) return false;
        order[count++] = i;
      }
      return true;
    }) && count > 0;
  }
  bool contents(const char* xml) {
    bool marked[limit]{};
    if (xml && !tags(xml, [&](Tag t) {
      if (t.closing || !t.is("content")) return true;
      Path href, target;
      if (!t.get("src",href) || !resolve(target,ncx,href)) return false;
      for (int i = 0; i < count; ++i) if (!std::strcmp(path(i),target)) marked[i] = true;
      return true;
    })) return false;
    for (int i = 0; i < count; ++i) if (!i || !xml || marked[i]) start[groups++] = i;
    start[groups] = count;
    return groups > 0;
  }
};

inline int blocks(const char* markup, uint16_t* dst, int capacity, Origins* map = nullptr, int spine = 0, int base = 0) {
  int image = -1;
  int n = paragraphs(markup, std::strlen(markup), dst, capacity, true, map, spine, base, &image);
  if (n || (!std::strstr(markup,"<img") && !std::strstr(markup,"<image"))) return n;
  if (capacity < 7 || (map && (image < 0 || !map->append(base,{spine,image,1})))) return -1;
  for (int i = 0; i < 7; ++i) dst[i] = "[Image]"[i];
  return 7;
}

// Private USB test command. Only accept a location for this fixture.
inline bool decodeTarget(const uint8_t* packet, unsigned book, unsigned pending, Origin& target) {
  if (u32(packet+12) != pending || u32(packet+16) > 1) return false;
  if (u32(packet) != book || u32(packet+4) >= Index::limit || u32(packet+8) >= Archive::limit) return false;
  target = {int(u32(packet+4)),int(u32(packet+8))};
  return true;
}

// The active group stays intact while a neighbour loads. Cache page
// boundaries on first use so a return turn needs no repeated pagination.
struct Window {
  struct Slot {
    static constexpr int capacity = 128 * 1024;
    uint16_t text[capacity];
    int group = -1, size = 0, pages = 0;
    int starts[513];
    Origins origins;
  } slots[2];
  int active = 0, page = 0;
  text::Page visible{};
  Origin anchor{};
  Slot& current() { return slots[active]; }
  void discardNeighbor() { slots[1-active].group = -1; }

  template<class Load, class Font>
  bool select(int group, int target, int groups, Load& load, text::Cache& cache, Font& font, const Origin* seekTo = nullptr) {
    if (group < 0 || group >= groups) return false;
    int dest = current().group == group ? active : 1-active;
    auto& slot = slots[dest];
    if (slot.group != group) {
      slot.group = -1;
      slot.origins.count = 0;
      slot.size = load(group,slot.text,slot.capacity,slot.origins);
      if (slot.size <= 0 || slot.size > slot.capacity) return false;
      slot.group = group;
      slot.pages = slot.starts[0] = 0;
    }
    text::Page next{};
    int i = target < 0 ? (slot.pages ? slot.pages-1 : 0) : target;
    int offset = -1;
    if (seekTo) {
      offset = slot.origins.locate(*seekTo);
      if (offset < 0) return false;
      i = 0;
      while (i < slot.pages && slot.starts[i+1] <= offset) ++i;
    }
    for (;;) {
      if (i > slot.pages || i >= 512 ||
          !cache.layout(font,slot.text,slot.size,slot.starts[i],next) || next.end <= slot.starts[i]) return false;
      slot.starts[i+1] = next.end;
      if (i == slot.pages) ++slot.pages;
      if (seekTo ? next.end > offset : (target >= 0 || next.end == slot.size)) break;
      ++i;
    }
    active = dest;
    page = i;
    visible = next;
    int first = slot.starts[i];
    while (first < next.end && slot.text[first] <= ' ') ++first;
    anchor = seekTo ? *seekTo : slot.origins.at(first);
    return true;
  }
  template<class Load, class Font>
  bool seek(Origin p, const Index& idx, Load& load, text::Cache& cache, Font& font) {
    if (p.spine < 0 || p.offset < 0 || p.spine >= idx.count) return false;
    int g = 0;
    while (g < idx.groups && p.spine >= idx.start[g+1]) ++g;
    return select(g,0,idx.groups,load,cache,font,&p);
  }
  template<class Load, class Font>
  bool jump(int group, int groups, Load& load, text::Cache& cache, Font& font) {
    return select(group,0,groups,load,cache,font);
  }
  template<class Load, class Font>
  bool turn(int dir, int groups, Load& load, text::Cache& cache, Font& font) {
    if (dir != 1 && dir != -1) return false;
    const bool crossing = dir > 0 ? visible.end == current().size : !page;
    return select(current().group + (crossing ? dir : 0), crossing ? (dir > 0 ? 0 : -1) : page+dir,
                  groups,load,cache,font);
  }
};

struct Book {
  Archive zip;
  Index index;
  char markup[Archive::limit+1];
  template<class Source>
  bool open(Source& source, unsigned size) {
    auto get = [&](const char* name) { return zip.extract(source,name,markup,sizeof markup); };
    return zip.open(source,size) && get("META-INF/container.xml") && index.container(markup) &&
           get(index.opf) && index.package(markup) &&
           (*index.ncx ? get(index.ncx) && index.contents(markup) : index.contents(nullptr));
  }
  template<class Source>
  int load(Source& source, int group, uint16_t* out, int capacity, Origins* map = nullptr) {
    int n = 0;
    for (int i = index.start[group]; i < index.start[group+1]; ++i) {
      if (!zip.extract(source,index.path(i),markup,sizeof markup)) return -1;
      if (n >= capacity) return -1;
      int base = n+int(n>0);
      int count = blocks(markup,out+base,capacity-base,map,i,base);
      if (count < 0) return -1;
      if (!count) continue;
      if (n) out[n++] = '\n';
      n += count;
    }
    return n;
  }
};
}  // namespace pocket::card
