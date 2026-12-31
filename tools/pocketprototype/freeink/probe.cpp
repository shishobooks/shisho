// Host-only probe for the one-chapter pocketprototype fixture.
#include <FreeInkBook.h>
#include <cache/PageCache.h>
#include <render/PageRenderer.h>

#include <algorithm>
#include <cassert>
#include <cstring>
#include <fstream>
#include <iomanip>
#include <iostream>
#include <iterator>
#include <string>
#include <vector>

using namespace freeink::book;
using Bytes = std::vector<uint8_t>;

struct File : BookSource {
  Bytes bytes;
  explicit File(const char* filename) {
    std::ifstream file(filename, std::ios::binary);
    bytes.assign(std::istreambuf_iterator<char>(file), {});
    assert(!bytes.empty());
  }
  uint64_t size() const override { return bytes.size(); }
  int32_t readAt(uint64_t offset, void* dst, uint32_t len) override {
    if (offset >= size()) return 0;
    len = std::min<uint64_t>(len, size() - offset);
    std::memcpy(dst, bytes.data() + offset, len);
    return len;
  }
};

// A single in-memory cache file per font size, reopened after layout.
struct Cache : CacheStorage {
  Bytes data;
  bool exists(const char*) override { return !data.empty(); }
  bool remove(const char*) override { data.clear(); return true; }
  int64_t fileSize(const char*) override { return data.size(); }
  int32_t readAt(const char*, uint32_t pos, void* dst, uint32_t len) override {
    if (pos >= data.size()) return 0;
    len = std::min<size_t>(len, data.size() - pos);
    std::memcpy(dst, data.data() + pos, len);
    return len;
  }
  bool beginWrite(const char*) override { data.clear(); return true; }
  bool write(const void* src, uint32_t len) override {
    auto p = static_cast<const uint8_t*>(src);
    data.insert(data.end(), p, p + len);
    return true;
  }
  bool endWrite() override { return true; }
};

constexpr int width = 552, height = 768;
static uint8_t retained[512 * 1024], scratch[512 * 1024], glyphs[128 * 1024];

struct Layout {
  Cache cache;
  uint8_t index[64 * 1024];
  Arena indexArena{index, sizeof(index)};
  PageCacheReader reader;

  void build(File& epub, Book& book, FontChain& fonts, int px) {
    LayoutParams params;
    params.pageWidth = width;
    params.pageHeight = height;
    params.baseSizePx = px;
    params.font = &fonts;
    const auto generation = layoutGenerationHash(params, 1);
    auto entry = book.zip().find(book.spineItem(0)->href);
    assert(entry);
    Arena work(scratch, sizeof(scratch));
    PageCacheWriter writer;
    assert(writer.begin(cache, "probe", generation, work));
    uint32_t chars = 0;
    assert(ChapterLayout::layout(epub, book.zip(), *entry, entry->name, params,
                                 work, writer, nullptr, &chars) == BookStatus::Ok);
    writer.setTotalChars(chars);
    assert(writer.finish());
    assert(reader.open(cache, "probe", generation, indexArena) == BookStatus::Ok);
    assert(reader.pageCount() > 0 && reader.totalChars() == chars);
    std::cout << px << "px: " << reader.pageCount() << " pages, " << chars
              << " characters, layout scratch peak " << work.highWater() << " bytes\n";
  }

  void inspect(FontChain& fonts, const std::string& stem, uint32_t offset) {
    assert(offset < reader.totalChars());
    uint32_t selected = reader.pageForChar(offset);
    std::ofstream csv(stem + ".csv");
    csv << "page,start,end_exclusive,first_run,last_run\n";
    for (uint32_t i = 0; i < reader.pageCount(); i++) {
      Arena work(scratch, sizeof(scratch));
      Page page{};
      assert(reader.readPage(i, work, &page) == BookStatus::Ok);
      assert(page.runCount && page.charStart == reader.charStart(i));
      const auto end = i + 1 < reader.pageCount() ? reader.charStart(i + 1) : reader.totalChars();
      assert(page.charStart < end);
      assert(reader.pageForChar(page.charStart) == i && reader.pageForChar(end - 1) == i);
      auto run = [&](int n) { return std::string(page.runs[n].text, page.runs[n].len); };
      csv << i + 1 << ',' << page.charStart << ',' << end << ','
          << std::quoted(run(0)) << ',' << std::quoted(run(page.runCount - 1)) << '\n';
      if (i != selected) continue;
      std::cout << "  offset " << offset << " -> page " << i + 1 << " [" << page.charStart
                << ", " << end << "), starts '" << run(0) << "'\n";
      Bytes frame(width * height, 255);
      FrameTarget target{frame.data(), width, height, width, FrameFormat::Gray8};
      assert(PageRenderer::renderText(page, fonts, target) == 0 && !page.imageCount);
      assert(*std::min_element(frame.begin(), frame.end()) < 128);
      std::ofstream pgm(stem + ".pgm", std::ios::binary);
      pgm << "P5\n" << width << ' ' << height << "\n255\n";
      pgm.write(reinterpret_cast<const char*>(frame.data()), frame.size());
      assert(pgm);
    }
    assert(csv);
  }
};

int main(int argc, char** argv) {
  assert(argc == 4 || argc == 5);
  File font(argv[1]), epub(argv[2]);
  Arena fontArena(glyphs, sizeof(glyphs)), bookArena(retained, sizeof(retained)),
      work(scratch, sizeof(scratch));
  TtfFont face;
  FontChain fonts;
  assert(face.init(font.bytes.data(), font.size(), fontArena) && fonts.add(&face));
  Book book;
  assert(book.open(epub, bookArena, work) == BookStatus::Ok && book.spineCount() == 1);
  Layout small, large;
  small.build(epub, book, fonts, 24);
  large.build(epub, book, fonts, 32);
  assert(small.reader.totalChars() == large.reader.totalChars());
  auto offset = argc == 5 ? std::stoul(argv[4]) : small.reader.charStart(small.reader.pageCount() / 2);
  std::string base = std::string(argv[3]) + "/freeink-";
  small.inspect(fonts, base + "24", offset);
  large.inspect(fonts, base + "32", offset);
  auto snapped = large.reader.charStart(large.reader.pageForChar(offset));
  std::cout << "Returning to 24px with the original offset lands on page "
            << small.reader.pageForChar(offset) + 1 << ". Replacing it with "
            << snapped << " (32px page start) lands on page " << small.reader.pageForChar(snapped) + 1 << ".\n";
}
