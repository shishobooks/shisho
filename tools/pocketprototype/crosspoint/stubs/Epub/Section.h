#pragma once
#include <Epub.h>
#include <GfxRenderer.h>
#include <optional>

// No cached page layout. ProgressMapper must preserve the text offset independently.
class Section {
 public:
  Section(const std::shared_ptr<Epub>&, int, GfxRenderer&) {}
  std::optional<int> getCachedPageCount() { return {}; }
  std::optional<int> getPageForParagraphIndex(int) { return {}; }
  std::optional<int> getPageForVisibleTextOffset(uint32_t, bool) { return {}; }
  std::optional<int> getPageForListItemIndex(int) { return {}; }
  std::optional<int> getPageForAnchor(const std::string&) { return {}; }
};
