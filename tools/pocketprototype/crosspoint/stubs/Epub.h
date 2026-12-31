#pragma once
#include <Print.h>
#include <algorithm>
#include <memory>
#include <string>

class Epub {
  std::string chapter;
 public:
  explicit Epub(std::string data) : chapter(std::move(data)) {}
  struct SpineItem { std::string href; };
  int getSpineItemsCount() const { return 1; }
  SpineItem getSpineItem(int i) const { return {i == 0 ? "chapter.xhtml" : ""}; }
  size_t getBookSize() const { return chapter.size(); }
  int getSpineIndexForSize(size_t) const { return 0; }
  size_t getCumulativeSpineItemSize(int) const { return chapter.size(); }
  float calculateProgress(int, float progress) const { return progress; }
  bool getItemSize(const std::string& href, size_t* size) const {
    *size = chapter.size();
    return href == getSpineItem(0).href;
  }
  bool readItemContentsToStream(const std::string& href, Print& out, size_t chunk, bool = false) const {
    if (href != getSpineItem(0).href) return false;
    for (size_t i = 0; i < chapter.size(); i += chunk) {
      out.write(reinterpret_cast<const uint8_t*>(chapter.data()+i), std::min(chunk, chapter.size()-i));
    }
    return true;
  }
};
