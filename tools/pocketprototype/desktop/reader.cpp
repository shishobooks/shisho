// Desktop experiment. The SDL window and the test driver share Reader and its framebuffer.
#include "../common/sleep.h"
#include "../../../pocket/reader/reading.h"
#include <css/Css.h>
#include <epub/PackageParsers.h>
#include <text/Hyphenator.h>
#include <text/hyph_en_us.h>
#include <memory>
#include "stardict.h"
#include <FreeInkBook.h>
#include <cache/PageCache.h>
#include <render/PageRenderer.h>
#ifdef POCKET_SDL
#include <SDL.h>
#endif
#include <algorithm>
#include <chrono>
#include <cctype>
#include <cstdio>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <map>
#include <set>
#include <sstream>
#include <stdexcept>
#include <vector>
#include <unistd.h>

using namespace freeink::book;
namespace fs = std::filesystem;
using Clock = std::chrono::steady_clock;
using Bytes = std::vector<uint8_t>;
constexpr int width = 552, height = 768;
constexpr int KiB = 1024;

void check(bool ok, const std::string& message) {
  if (!ok) throw std::runtime_error(message);
}

std::string jsonText(const std::string& value) {
  std::string result;
  for (unsigned char c : value) {
    if (c == '"' || c == '\\') result += '\\';
    result += c < 32 ? ' ' : char(c);
  }
  return result;
}

struct Source : BookSource {
  std::ifstream file;
  uint64_t length;
  explicit Source(const fs::path& path) : file(path, std::ios::binary | std::ios::ate) {
    check(file.tellg() > 0, "Cannot open " + path.string());
    length = file.tellg();
  }
  // Local journal key only. Stream the bytes through the existing workspace
  // so moving a file keeps its history and replacing it starts a fresh one.
  std::string journalName(Bytes& buffer) {
    uint64_t hash = 14695981039346656037ull;
    for (uint64_t pos = 0; pos < length;) {
      int n = readAt(pos, buffer.data(), buffer.size());
      check(n > 0, "Cannot read EPUB");
      for (int i = 0; i < n; ++i) hash = (hash ^ buffer[i]) * 1099511628211ull;
      pos += n;
    }
    return std::to_string(hash) + ".log";
  }
  uint64_t size() const override { return length; }
  int32_t readAt(uint64_t pos, void* dst, uint32_t n) override {
    if (pos >= length) return 0;
    file.clear();
    file.seekg(pos);
    file.read(static_cast<char*>(dst), std::min<uint64_t>(n, length - pos));
    return file.gcount();
  }
};

// Exactly one spine item on disk. Reuse the index storage after finishing the writer.
struct ChapterFile : CacheStorage {
  FILE* file = nullptr;
  uint32_t bytes = 0;
  uint64_t limit = 0;
  ~ChapterFile() override { remove(""); }
  bool exists(const char*) override { return file != nullptr; }
  bool remove(const char*) override {
    if (file) fclose(file);
    file = nullptr;
    bytes = 0;
    return true;
  }
  int64_t fileSize(const char*) override { return bytes; }
  int32_t readAt(const char*, uint32_t pos, void* dst, uint32_t n) override {
    if (!file || fseek(file, pos, SEEK_SET)) return -1;
    return fread(dst, 1, n, file);
  }
  bool beginWrite(const char*) override {
    remove("");
    file = tmpfile();
    return file != nullptr;
  }
  bool write(const void* src, uint32_t n) override {
    if (limit && bytes + uint64_t(n) > limit) throw std::runtime_error("Page cache full");
    if (fwrite(src, 1, n, file) != n) return false;
    bytes += n;
    return true;
  }
  bool endWrite() override { return fflush(file) == 0; }
};

struct Pool {
  Bytes data;
  Arena arena;
  explicit Pool(int kib) : data(kib * KiB), arena(data.data(), data.size()) {}
};

#include "family.h"

using pocket::Place;

// Each line is one checkpoint, with the optional visit it closed. Replay is
// streaming. A torn last line must not cost the previous checkpoint.
struct Journal {
  fs::path path;
  uint64_t limit = 0;
  int64_t visits = 0, seconds = 0, lastStart = 0, lastDuration = 0;
  unsigned lastPage = 0, lastCount = 0;
  bool pending = false;
  // Boot zero is trusted wall time. Other boots count monotonic seconds
  // until a trusted sample arrives during that same boot.
  unsigned boot = 0, highest = 0, lastBoot = 0;
  std::map<unsigned, int64_t> offsets;
  std::set<unsigned> unresolved;
  bool blocked() const { return boot || !unresolved.empty(); }
  const char* clockState() const { return boot ? "unset" : blocked() ? "held" : "trusted"; }

  void record(int64_t start, int64_t duration, unsigned page, unsigned count, unsigned id) {
    if (!duration) return;
    ++visits;
    seconds += duration;
    lastBoot = offsets.count(id) ? 0 : id;
    lastStart = start + (offsets.count(id) ? offsets.at(id) : 0);
    lastDuration = duration;
    lastPage = page;
    lastCount = count;
  }
  explicit Journal(fs::path name) : path(std::move(name)) {}
  struct Entry {
    Place place, old;
    int64_t at, start, duration;
    unsigned pages;
    bool dirty;
    char end;
    unsigned boot;

    bool parse(const std::string& line) {
      std::istringstream row(line);
      boot = 0;
      if (!(row >> at >> place.chapter >> place.page >> place.anchor >> place.size >> place.finished >>
              start >> duration >> old.chapter >> old.page >> pages >> old.anchor >> dirty >> end)) return false;
      if (end == '@' && !(row >> boot >> end)) return false;
      return end == '.' || end == '~';
    }
  };
  std::streamoff pendingFrom = 0;

  Place restore() {
    std::ifstream file(path);
    Place result;
    Entry e{}, provisional{};
    std::string line;
    while (std::getline(file, line)) {
      if (line.rfind("+ ", 0) == 0) {
        std::istringstream row(line);
        char tag, end;
        std::streamoff next;
        const std::streamoff after = file.eof() ? std::streamoff(fs::file_size(path)) : std::streamoff(file.tellg());
        if (pending && (row >> tag >> next >> end) && end == '.' &&
            next > pendingFrom && next < after - std::streamoff(line.size())) pendingFrom = next;
        continue;
      }
      if (!line.empty() && line[0] == '@') {
        std::istringstream row(line.substr(1));
        unsigned id;
        int64_t shift;
        char end;
        if ((row >> id >> shift >> end) && end == '.' && id && shift > 0) {
          highest = std::max(highest, id);
          apply(id, shift);
        }
        continue;
      }
      if (!e.parse(line)) continue;
      highest = std::max(highest, e.boot);
      if (e.boot && !offsets.count(e.boot)) unresolved.insert(e.boot);
      result = e.place;
      pending = e.dirty;
      if (!pending) pendingFrom = file.eof() ? std::streamoff(fs::file_size(path)) : std::streamoff(file.tellg());
      // Provisional rows replace one another. Only the last one matters if
      // power failed before the final row for this visit reached storage.
      if (e.end == '~') {
        provisional = e;
      } else {
        provisional.duration = 0;
        record(e.start, e.duration, e.old.page, e.pages, e.boot);
      }
    }
    if (provisional.duration) {
      pending = true;
      boot = provisional.boot;
      save(provisional.at, result, provisional.start, provisional.duration, provisional.old, provisional.pages);
      boot = 0;
    }
    return result;
  }

  // Look ahead one completed visit. Only a final batch may clear the
  // pending position. Earlier replies advance a durable byte offset.
  std::streamoff writeVisits(std::ostream& out) const {
    if (!pending) return 0;
    std::ifstream file(path);
    check(bool(file.seekg(pendingFrom)), "Cannot open pending history");
    std::string line;
    Entry e{};
    unsigned count = 0;
    for (;;) {
      const std::streamoff before = file.tellg();
      if (!std::getline(file, line)) break;
      if (!e.parse(line) || e.end != '.' || !e.duration) continue;
      if (count == 32) return before;
      if (count) out << ',';
      ++count;
      out << "{\"start_time\":" << (e.start + (e.boot ? offsets.at(e.boot) : 0)) << ",\"duration\":" << e.duration
          << ",\"page\":" << e.old.page << ",\"total_pages\":" << e.pages << '}';
    }
    check(file.eof() && !file.bad(), "Cannot read pending history");
    return 0;
  }

  void acknowledgePrefix(std::streamoff next) {
    append("\n+ " + std::to_string(next) + " .");
    pendingFrom = next;
  }

  void save(int64_t now, const Place& p, int64_t start, int64_t duration,
            const Place& old, unsigned pages, bool provisional = false, bool moved = false) {
    const unsigned id = duration || moved ? boot : 0;
    std::ostringstream row;
    row << '\n' << now << ' ' << p.chapter << ' ' << p.page << ' ' << p.anchor << ' '
        << p.size << ' ' << p.finished << ' ' << start << ' ' << duration << ' '
        << old.chapter << ' ' << old.page << ' ' << pages << ' ' << old.anchor << ' '
        << pending;
    if (id) row << " @" << id;
    row << (provisional ? " ~" : " .");
    append(row.str());
    if (id && !offsets.count(id)) unresolved.insert(id);
    if (!pending) pendingFrom = fs::file_size(path);
    if (!provisional) record(start, duration, old.page, pages, id);
  }

  void apply(unsigned id, int64_t shift) {
    offsets[id] = shift;
    unresolved.erase(id);
    if (lastBoot == id) {
      lastStart += shift;
      lastBoot = 0;
    }
  }

  void recover(int64_t epoch) {
    check(!boot && unresolved.size() == 1, "Need exactly one undated boot and a trusted current clock");
    const auto id = *unresolved.begin();
    append("\n@ " + std::to_string(id) + " " + std::to_string(epoch) + " .");
    apply(id, epoch);
  }

  void resolve(int64_t shift) {
    check(boot && shift > 0, "Expected a trusted timestamp after a clock reset");
    append("\n@ " + std::to_string(boot) + " " + std::to_string(shift) + " .");
    apply(boot, shift);
    boot = 0;
  }

  void append(const std::string& data) {
    if (limit && data.size() + (fs::exists(path) ? fs::file_size(path) : 0) > limit)
      throw std::runtime_error("Reading history storage full");
    FILE* file = fopen(path.c_str(), "a");
    check(file, "Cannot open reading history in " + path.string());
    bool ok = fwrite(data.data(), 1, data.size(), file) == data.size() &&
              fflush(file) == 0 && fsync(fileno(file)) == 0;
    check(fclose(file) == 0 && ok, "Cannot save reading history in " + path.string());

  }
};

struct Settings {
  int minimum = 3, idle = 90, retryMinutes = 15;
  bool explicitTones = false;
  bool syncDriver = false, syncLibrary = false, reverse = false;
  int indexKib = 64, tones = 0, initialDensity = 1;
  uint64_t cacheLimit = 0, journalLimit = 0;
  fs::path base, library, dictionary, bold, italic, boldItalic, variable;
  std::vector<fs::path> fallbacks;
  int weight = 400;
};

struct Reader : pocket::Reading {
  pocket::Turner remote;
  Settings settings;
  pocket::Retry retry;
  Source epub;
  Pool retained{256}, scratch, index;
  Family family;
  FontChain& fonts = family.chain;
  Book book;
  ChapterFile cache;
  PageCacheReader pages;
  Bytes frame;
  FrameTarget target{};
  int density = 1, contrast = 0;
  int outputTones() const { return density == 2 ? 256 : settings.tones; }
  int pixelWidth() const { return width*density; }
  int pixelHeight() const { return height*density; }

  unsigned renderText(const Page& page) {
    if (density==1) return PageRenderer::renderText(page,fonts,target);
    Page scaled = page;
    std::vector<PageTextRun> runs(page.runCount);
    for (int i=0; i<page.runCount; ++i) {
      runs[i] = page.runs[i];
      runs[i].x *= 2;
      runs[i].baselineY *= 2;
    }
    scaled.runs = runs.data();
    return PageRenderer::renderText(scaled,family.retina,target);
  }

  void renderImages(Page page) {
    if (!page.imageCount) return;
    std::vector<PageImage> scaled;
    if (density==2) {
      scaled.assign(page.images,page.images+page.imageCount);
      for (auto& im : scaled) {
        im.x *= 2; im.y *= 2; im.width *= 2; im.height *= 2;
      }
      page.images = scaled.data();
    }
    status(PageRenderer::renderImages(page,epub,book.zip(),scratch.arena,target),"image");
  }

  // These are previews of evenly spaced tones. Actual panel luminance
  // depends on the waveform, previous page, panel and lighting.
  uint8_t luminance(int x, int y) const {
    if (outputTones() == 2) return frame[y * width/8 + x/8] & (128 >> (x%8)) ? 255 : 0;
    const int levels = outputTones() - 1;
    int value = frame[y*pixelWidth()+x];
    // Preserve solid black and white while adjusting partial coverage.
    value -= contrast*value*(255-value)/510;
    const int shade = (value*levels + 127)/255;
    return uint8_t((shade*255 + levels/2)/levels);
  }

  uint32_t color(int x, int y) const {
    int gray = luminance(x,y);
    auto blend = [gray](int ink, int paper) { return ink + (gray*(paper-ink)+127)/255; };
    return 0xff000000u | (blend(25,246)<<16) | (blend(27,245)<<8) | blend(25,239);
  }
  Journal log;
  void beginVisit() {
    begin(now, settings.minimum, settings.idle, asleep);
    visitPages = pages.pageCount();
  }
  int64_t now, layoutUs = 0, drawUs = 0;
  unsigned missing = 0, repairs = 0;
  uint32_t generation = 0;
  bool asleep = false;
  fs::path dir;

  Reader(const fs::path& path, const fs::path& font, const fs::path& state,
         int kib, int64_t start, Settings options)
      : settings(options), epub(path), scratch(kib), index(options.indexKib), log(state / epub.journalName(scratch.data)),
        now(start), dir(state) {
    fs::create_directories(dir);
    currentFile = path;
    remote.reverse = settings.reverse;
    cache.limit = settings.cacheLimit;
    log.limit = settings.journalLimit;
    density = settings.initialDensity;
    loadPreferences();
    if (settings.dictionary.extension() == ".ifo") {
      lexicon = std::make_unique<StarDict>(settings.dictionary);
      dictionary.clear();
    } else if (!settings.dictionary.empty()) {
      std::ifstream input(settings.dictionary);
      check(bool(input), "Cannot open dictionary");
      std::string line;
      while (std::getline(input, line)) {
        auto tab = line.find('\t');
        if (tab && tab <= 32 && line.size() > tab+1) dictionary[line.substr(0,tab)] = line.substr(tab+1);
      }
    }
    if (settings.variable.empty()) {
      family.add(font, 0);
      family.add(settings.bold, StyleBold);
      family.add(settings.italic, StyleItalic);
      family.add(settings.boldItalic, StyleBold|StyleItalic);
    } else family.variable(settings.variable, settings.weight);
    for (const auto& fallback : settings.fallbacks) family.add(fallback, 0);
    family.rebuild();
    status(book.open(epub, retained.arena, scratch.arena), "open");
    contents();
    place = log.restore();
    if (!start) log.boot = log.highest + 1;
    layout();
    locate(true);
    draw();
    beginVisit();
  }

  void status(BookStatus s, const char* stage) {
    if (s != BookStatus::Ok) {
      throw std::runtime_error(std::string(stage) + " " + bookStatusName(s) +
        " (scratch " + std::to_string(scratch.data.size()) + " bytes, refused " +
        std::to_string(scratch.arena.failedAllocSize()) + " bytes)");
    }
  }

  void layout() {
    auto t = Clock::now();
    auto item = book.spineItem(place.chapter - 1);
    check(item, "Missing spine item");
    auto entry = book.zip().find(item->href);
    check(entry, "Missing chapter");
    LayoutParams p;
    p.pageWidth = width;
    p.pageHeight = height;
    p.baseSizePx = place.size;
    p.marginLeft = p.marginRight = margin;
    p.marginTop = 52;
    p.marginBottom = 58;
    p.lineSpacingPct = spacing;
    p.paragraphSpacingPct = paragraphPct;
    p.defaultAlign = justify ? TextAlign::Justify : TextAlign::Left;
    Hyphenator hyphenator;
    if (hyphenate) {
      check(hyphenator.init(k_hyph_en_us, k_hyph_en_us_size), "Invalid hyphenation data");
      p.hyphenator = &hyphenator;
    }
    CssStylesheet sheet;
    std::vector<CssRule> selected;
    configureStyles(p,*entry,item->href,sheet,selected);
    p.font = &fonts;
    const auto id = layoutGenerationHash(p, 1);
    scratch.arena.reset();
    index.arena.reset();
    PageCacheWriter writer;
    check(writer.begin(cache, "current", id, index.arena), "Cannot create page cache index");
    uint32_t chars = 0;
    status(ChapterLayout::layout(epub, book.zip(), *entry, item->href, p,
           scratch.arena, writer, nullptr, &chars), "layout");
    writer.setTotalChars(chars);
    check(writer.finish(), "Cannot finish page cache");
    generation = id;
    index.arena.reset();
    status(pages.open(cache, "current", id, index.arena), "page index");
    check(pages.pageCount() > 0, "No pages in chapter");
    layoutUs = std::chrono::duration_cast<std::chrono::microseconds>(Clock::now() - t).count();
  }

  unsigned first() const { return pages.charStart(place.page - 1); }
  unsigned end() const {
    return place.page == pages.pageCount() ? pages.totalChars() : pages.charStart(place.page);
  }
  void locate(bool restore) {
    // Adjacent image pages can share one text offset. Preserve a known page
    // when it still starts at the requested offset.
    if (restore && place.page && place.page <= pages.pageCount() && first() == place.anchor) return;
    place.page = 1 + pages.pageForChar(place.anchor);
    while (place.page > 1 && pages.charStart(place.page - 2) == first()) --place.page;
  }

  void label(const std::string& text, int x, int y, int size = 16, int style = 0) {
    PageTextRun run{text.data(), uint16_t(text.size()), int16_t(x), int16_t(y),
                    uint16_t(size), uint8_t(style)};
    Page line{};
    line.runs = &run;
    line.runCount = 1;
    renderText(line);
  }
  #include "publication.inc"
  #include "panels.inc"

  void draw() {
    auto t = Clock::now();
    const bool mono = outputTones() == 2;
    const int16_t stride = mono ? width/8 : pixelWidth();
    if (frame.capacity()>size_t(stride*pixelHeight())) Bytes().swap(frame);
    frame.assign(stride*pixelHeight(), 255);
    target = {frame.data(), int16_t(pixelWidth()), int16_t(pixelHeight()), stride, mono ? FrameFormat::Mono1Sharp : FrameFormat::Gray8};
    missing = 0;
    if (!asleep && view != "reader") return drawPanel();
    if (asleep) {
      label("S H I S H O", 32, 60, 19, StyleBold);
      label("Asleep", 32, 366, 44);
      label("Press S to resume", 34, 410, 22);
    } else {
      scratch.arena.reset();
      Page page{};
      if (pages.readPage(place.page - 1, scratch.arena, &page) != BookStatus::Ok) {
        ++repairs;
        layout();
        locate(true);
        scratch.arena.reset();
        status(pages.readPage(place.page - 1, scratch.arena, &page), "page");
      }
      missing = renderText(page);
      renderImages(page);
      label("S H I S H O", 32, 32, 15, StyleBold);
      auto heading = clipped(sectionTitle(),17,330);
      label(heading,154,32,17);
    }
    label(place.finished ? "Finished" : std::to_string(place.page) + " / " +
          std::to_string(pages.pageCount()), 32, 738, 17);
    label(std::to_string(place.size) + " px", 463, 738);
    for (int x = 150; x < 415; ++x) {
      const int h = (x - 150) * pages.pageCount() < place.page * 265 ? 5 : 1;
      for (int y = 0; y < h; ++y) {
        const int line = 731 + y - h/2;
        if (mono) frame[line*width/8+x/8] &= ~(128 >> (x%8));
        else for (int dy=0; dy<density; ++dy)
          for (int dx=0; dx<density; ++dx)
            frame[(line*density+dy)*pixelWidth()+x*density+dx] = 0;
      }
    }
    drawUs = std::chrono::duration_cast<std::chrono::microseconds>(Clock::now() - t).count();
  }

  // Stream the actual layout to the desktop harness one page at a time.
  // Inspecting an alternate layout must never manufacture reading activity.
  void exportLayout(int64_t size) {
    check(!asleep && size >= 16 && size <= 42, "Export needs an awake reader and a size of 16 to 42");
    auto saved = place;
    std::ofstream out(dir / ("layout-" + std::to_string(size) + ".tsv"));
    place.size = size;
    for (place.chapter = 1; place.chapter <= book.spineCount(); ++place.chapter) {
      layout();
      for (place.page = 1; place.page <= pages.pageCount(); ++place.page) {
        draw();
        scratch.arena.reset();
        Page page{};
        status(pages.readPage(place.page-1, scratch.arena, &page), "export");
        out << place.chapter << '\t' << place.page << '\t' << first() << '\t' << end()
            << '\t' << missing << '\t' << book.spineItem(place.chapter-1)->href << '\t';
        for (int i = 0; i < page.runCount; ++i) {
          const auto& run = page.runs[i];
          if (i) out.put(' ');
          for (unsigned j = 0; j < run.len; ++j)
            out.put(static_cast<unsigned char>(run.text[j]) < 32 ? ' ' : run.text[j]);
        }
        out.put('\n');
      }
    }
    out.close();
    check(out.good(), "Cannot write page layout");
    place = saved;
    layout();
    draw();
  }

  void screenshot() {
    bool mono = outputTones() == 2;
    std::ofstream out(dir / (mono ? "screen.pbm" : "screen.pgm"), std::ios::binary);
    if (mono) {
      out << "P4\n" << width << ' ' << height << '\n';
      for (auto b : frame) out.put(char(~b));
    } else {
      out << "P5\n" << pixelWidth() << ' ' << pixelHeight() << "\n255\n";
      for (int y = 0; y < pixelHeight(); ++y)
        for (int x = 0; x < pixelWidth(); ++x) out.put(char(luminance(x,y)));
    }
    check(out.good(), "Cannot save screen");
  }

  int64_t duration() const {
    return asleep || view != "reader" ? 0 : elapsed(now, settings.minimum, settings.idle);
  }

  void checkpoint() {
    auto elapsed = duration();
    log.save(now, place, since, elapsed, visitStart, visitPages, elapsed > 0);
  }

  // The test adapter binds each local key to an OPDS document. Each
  // reply acknowledges one batch from just that journal.
  unsigned waiting = 0;
  bool pendingWork() const { return (log.pending && !log.blocked()) || waiting; }

  bool acknowledged() {
    std::string reply;
    check(bool(std::getline(std::cin, reply)), "Missing sync reply");
    check(reply == "ok" || reply == "retry", "Expected ok or retry");
    return reply == "ok";
  }

  static std::streamoff writeBatch(const Journal& journal) {
    std::cout << ",\"pending_visits\":[";
    auto next = journal.writeVisits(std::cout);
    std::cout << "],\"more_visits\":" << (next ? "true" : "false");
    return next;
  }

  void otherBooks(const char* reason) {
    if (!settings.syncLibrary) return;
    waiting = 0;
    for (auto& f : fs::directory_iterator(dir)) {
      const auto& path = f.path();
      auto key = path.stem().string();
      if (path == log.path || path.extension() != ".log" || key.empty() ||
          key.find_first_not_of("0123456789") != std::string::npos ||
          f.is_symlink() || !f.is_regular_file()) continue;
      Journal other(path);
      other.limit = settings.journalLimit;
      const auto p = other.restore();
      if (!other.pending || other.blocked()) continue;
      if (!reason) { ++waiting; continue; }
      while (other.pending) {
        std::cout << "{\"key\":\"" << key << "\",\"sync\":\"" << reason << "\",\"pending\":true"
          << ",\"chapter\":" << p.chapter << ",\"page\":" << p.page << ",\"anchor\":" << p.anchor
          << ",\"finished\":" << (p.finished ? "true" : "false")
          << ",\"last_start\":" << other.lastStart << ",\"last_duration\":" << other.lastDuration
          << ",\"at\":" << now;
        const auto next = writeBatch(other);
        std::cout << "}" << std::endl;
        if (!acknowledged()) { ++waiting; break; }
        if (next) other.acknowledgePrefix(next);
        else {
          other.pending = false;
          other.save(now, p, now, 0, p, 0);
        }
      }
    }
  }

  void sync(const char* reason) {
    if (!settings.syncDriver) return;
    if (!log.blocked() && (log.pending || !asleep)) {
      for (;;) {
        const auto next = report(reason);
        if (!acknowledged() || !log.pending) break;
        if (!next) { command("ack"); break; }
        log.acknowledgePrefix(next);
      }
    }
    // Opening drains the foreground book. Closed journals also drain
    // on sleep, timer, wake or an explicit sync.
    otherBooks(std::strcmp(reason, "open") ? reason : nullptr);
    if (asleep && !pendingWork()) retry.due = 0;
  }

  void advanceTo(int64_t time) {
    while (nextCheckpoint && nextCheckpoint <= time) {
      now = nextCheckpoint;
      checkpoint();
      checkpointed(now, settings.idle);
    }
    while (retry.due && retry.due <= time) {
      now = retry.due;
      retry.advance(now);
      sync("timer");
    }
    now = time;
  }

  void adopt(Place p) {
    check(!fs::exists(log.path) && p.chapter && p.chapter <= book.spineCount() &&
          p.size >= 16 && p.size <= 42, "Expected a fresh edition and valid place");
    place = p;
    layout();
    check(p.page && p.page <= pages.pageCount() && p.anchor >= first() &&
          (p.anchor == first() || p.anchor < end()), "Anchor outside destination page");
    draw();
    beginVisit();
    log.save(now, place, now, 0, place, pages.pageCount());
  }

  void fragment(const std::string& id, int64_t delta) {
    uint32_t offset = 0;
    check(!id.empty() && pages.charForAnchor(ZipCatalog::hashPath(id.c_str()), &offset),
          "No cached chapter fragment: " + id);
    check(delta >= 0 && delta < pages.totalChars(), "Invalid fragment offset");
    command("seek", offset + delta);
  }

  void hid(unsigned usagePage, unsigned usage) {
    const int step = remote.report(usagePage, usage);
    if (!asleep && view == "reader" && step) command(step > 0 ? "next" : "prev");
  }

  void command(const std::string& op, int64_t n = -1) {
    if (op == "state") return;
    if (op == "mode") {
      check(n>=0 && n<=2,"Unknown styling mode");
      mode = n;
      if (view=="settings") cursor = std::min(cursor,rowCount()-1);
      return restyle();
    }
    if (op=="tones" || op=="engine" || op=="hint" || op=="stroke" || op=="contrast" ||
        op=="darken" || op=="retina") return renderSetting(op,n);
    if (op == "justify" || op == "paragraph" || op == "indent" || op == "hyphenate") {
      check(!asleep && n >= 0 && n <= (op == "paragraph" ? 200 : op == "indent" ? 3 : 1),
            "Invalid typography setting");
      if (op == "justify") justify = n;
      if (op == "paragraph") paragraphPct = n;
      if (op == "indent") indent = n;
      if (op == "hyphenate") hyphenate = n;
      return restyle();
    }
    if (op == "library" || op == "settings" || op == "dictionary" || op == "sync-info" || op == "contents" || op == "rendering") return panel(op);
    if (!asleep && view != "reader" && (op == "up" || op == "down" || op == "left" ||
        op == "right" || op == "select" || op == "back")) return navigate(op);
    if (op == "corrupt-cache") {
      check(!asleep && view == "reader" && cache.file && !fseek(cache.file, 0, SEEK_SET) &&
            fputc(0, cache.file) != EOF && !fflush(cache.file), "Cannot damage test cache header");
      index.arena.reset();
      check(pages.open(cache, "current", generation, index.arena) == BookStatus::Stale,
            "Damaged cache should be rejected");
      ++repairs;
      layout();
      locate(true);
      return draw();
    }
    if (op == "export") return exportLayout(n);
    if (op == "sync") return sync("manual");
    if (op == "screenshot") return screenshot();
    if (op == "text") {
      check(!asleep, "No page while asleep");
      scratch.arena.reset();
      Page page{};
      status(pages.readPage(place.page - 1, scratch.arena, &page), "text");
      std::ofstream out(dir / "screen.txt");
      for (int i = 0; i < page.runCount; ++i)
        out.write(page.runs[i].text, page.runs[i].len).put('\n');
      check(out.good(), "Cannot save page text");
      return;
    }
    if (op == "wait") {
      check(n >= 0 && n <= 31536000, "Invalid wait");
      advanceTo(now + n);
      return;
    }
    if (op == "low" || op == "charged") {
      retry.low = op == "low";
      retry.arm(now, asleep && pendingWork());
      return;
    }
    if (op == "recover-clock") {
      check(n >= 946684800 && n <= now, "Expected the original boot time");
      log.recover(n);
      retry.arm(now, asleep && pendingWork());
      return;
    }
    if (op == "clock") {
      check(n >= 946684800 && n < 4102444800LL, "Invalid UTC sample");
      const int64_t shift = n - now;
      log.resolve(shift);
      now = n;
      this->shift(shift);
      retry.arm(now, asleep && pendingWork());
      return;
    }
    if (op == "ack") {
      check(!log.blocked(), "Cannot acknowledge undated history");
      log.pending = false;
      checkpoint();
      if (!waiting) retry.due = 0;
      return;
    }
    if (op == "wake") {
      if (asleep) {
        asleep = false;
        retry.due = 0;
        beginVisit();
        draw();
        sync("wake");
      }
      return;
    }
    if (asleep) return;
    const int64_t elapsed = duration();
    const Place old = place;
    unsigned count = pages.pageCount();
    bool closeVisit = true;
    if (op == "sleep") {
      view = "reader";
      word.clear();
      asleep = true;
    } else if (op == "finish") {
      if (place.finished) return;
      place.finished = true;
    } else if (op == "size") {
      check(n >= 16 && n <= 42, "Size must be 16 to 42");
      if (place.size == n) return;
      place.size = n;
      layout();
      locate(false);
      closeVisit = false;
    } else if (op=="next-section" || op=="previous-section" || op=="section") {
      int i = sectionIndex();
      if (op == "section") {
        check(n>=1 && n<=int64_t(sections.size()),"Section outside book");
        i = int(n)-1;
      } else i += op=="next-section" ? 1 : -1;
      if (i<0 || i>=int(sections.size())) return;
      const auto& s = sections[i];
      if (place.chapter != s.spine) {
        place.chapter = s.spine;
        layout();
      }
      place.anchor = sectionOffset(s);
      place.page = 1;
      locate(true);
      if (old.chapter==place.chapter && old.page==place.page && old.anchor==place.anchor) return;
    } else if (op == "seek") {
      check(n >= 0 && n < pages.totalChars(), "Offset outside chapter");
      place.anchor = n;
      locate(false);
    } else if (op == "chapter" || op == "next" || op == "prev" || op == "last" || op == "first") {
      if (op == "chapter") {
        check(n > 0 && unsigned(n) <= book.spineCount(), "Chapter outside book");
        place.chapter = n;
        place.page = 1;
      } else if (op == "next" || op == "prev") {
        auto action = pocket::turn(place, op == "next" ? 1 : -1, count, book.spineCount());
        if (action == pocket::Turn::Stay) return;
        if (action == pocket::Turn::Finish) return command("finish");
      } else place.page = op == "first" ? 1 : count;
      if (old.chapter != place.chapter) {
        layout();
        if (op == "prev") place.page = pages.pageCount();
      } else if (old.page == place.page) return;
      place.anchor = first();
    } else throw std::runtime_error("Unknown command " + op);
    draw();
    if (!closeVisit) return checkpoint();
    log.pending |= elapsed > 0 || !asleep;
    log.save(now, place, since, elapsed, visitStart, visitPages, false, !asleep);
    if (asleep) {
      if (pendingWork() && !retry.low) sync("sleep");
      retry.delay = settings.retryMinutes * 60;
      retry.arm(now, pendingWork());
    }
    beginVisit();
  }

  std::streamoff report(const char* reason = nullptr) const {
    std::cout << "{\"chapter\":" << place.chapter << ",\"chapters\":" << book.spineCount()
      << ",\"page\":" << place.page << ",\"pages\":" << pages.pageCount()
      << ",\"anchor\":" << place.anchor << ",\"first\":" << first() << ",\"end\":" << end()
      << ",\"key\":\"" << log.path.stem().string() << "\",\"waiting\":" << waiting
      << ",\"view\":\"" << view << "\",\"spacing\":" << spacing << ",\"word\":\"" << jsonText(word) << "\""
      << ",\"size\":" << place.size << ",\"at\":" << now
      << ",\"finished\":" << (place.finished ? "true" : "false")
      << ",\"sleeping\":" << (asleep ? "true" : "false")
      << ",\"seconds\":" << log.seconds << ",\"visits\":" << log.visits
      << ",\"pending\":" << (log.pending ? "true" : "false")
      << ",\"clock\":\"" << log.clockState() << "\""
      << ",\"last_start\":" << (log.lastBoot ? 0 : log.lastStart) << ",\"last_duration\":" << log.lastDuration
      << ",\"last_page\":" << log.lastPage << ",\"last_pages\":" << log.lastCount
      << ",\"attempts\":" << retry.attempts << ",\"retry_in\":" << (retry.due ? retry.due - now : 0)
      << ",\"definition\":\"" << jsonText(view == "dictionary" ? definition : "") << "\""
      << ",\"dictzip\":" << (lexicon && lexicon->compressed() ? "true" : "false")
      << ",\"part\":" << part+1 << ",\"parts\":" << parts
      << ",\"dict_index_bytes\":" << (lexicon ? lexicon->bytes() : 0) << ",\"lookup_us\":" << lookupUs
      << ",\"repairs\":" << repairs
      << ",\"missing_glyphs\":" << missing << ",\"frame_bytes\":" << frame.size() << ",\"tones\":" << settings.tones
      << ",\"section\":\"" << jsonText(sectionTitle()) << "\",\"sections\":" << sections.size()
      << ",\"mode\":\"" << modeNames[mode] << "\",\"rules\":" << rules << ",\"skipped_css\":" << skipped
      << ",\"engine\":\"" << (family.ft ? "FreeType" : "stb") << "\",\"hint\":" << family.hint
      << ",\"stroke\":" << family.stroke << ",\"contrast\":" << contrast << ",\"density\":" << density
      << ",\"darken\":" << family.darken << ",\"font_heap_peak\":" << FontHeap::peak
      << ",\"metrics_hits\":" << family.metricsHits()
      << ",\"faces\":" << family.count
      << ",\"font_bytes\":" << family.bytes << ",\"scratch_peak\":" << scratch.arena.highWater()
      << ",\"index_peak\":" << index.arena.highWater() << ",\"glyph_peak\":" << family.peak()
      << ",\"book_peak\":" << retained.arena.highWater() << ",\"cache_disk_bytes\":" << cache.bytes
      << ",\"layout_us\":" << layoutUs << ",\"draw_us\":" << drawUs;
    std::streamoff next = 0;
    if (reason) {
      std::cout << ",\"sync\":\"" << reason << "\"";
      next = writeBatch(log);
    }
    std::cout << "}" << std::endl;
    return next;
  }
};

#ifdef POCKET_SDL
// SDL window units are points on Retina. Work in drawable pixels so that
// every source pixel occupies a whole square even during live resizing.
struct Viewport {
  int pointsW, pointsH, pixelsW, pixelsH, scale;
  SDL_Rect page;

  Viewport(SDL_Window* win, SDL_Renderer* renderer) {
    SDL_GetWindowSize(win, &pointsW, &pointsH);
    check(SDL_GetRendererOutputSize(renderer, &pixelsW, &pixelsH) == 0, SDL_GetError());
    check(pointsW > 0 && pointsH > 0 && pixelsW > 0 && pixelsH > 0, "Empty drawable");
    scale = std::max(1, std::min(pixelsW / width, pixelsH / height));
    page = {(pixelsW - width*scale)/2, (pixelsH - height*scale)/2, width*scale, height*scale};
  }

  void resize(SDL_Window* win, int n) const {
    SDL_SetWindowSize(win, (width*n*pointsW + pixelsW-1)/pixelsW,
                      (height*n*pointsH + pixelsH-1)/pixelsH);
  }

  bool hit(int& x, int& y) const {
    const int px = x*pixelsW/pointsW - page.x, py = y*pixelsH/pointsH - page.y;
    if (px < 0 || py < 0 || px >= page.w || py >= page.h) return false;
    x = px/scale;
    y = py/scale;
    return true;
  }

  void verifyPixels(SDL_Renderer* renderer, const Reader& r) const {
    check(page.x >= 0 && page.y >= 0, "Page exceeds test drawable");
    std::vector<uint32_t> out(page.w * page.h);
    check(SDL_RenderReadPixels(renderer, &page, SDL_PIXELFORMAT_ARGB8888,
                               out.data(), page.w*4) == 0, SDL_GetError());
    for (int y = 0; y < page.h; ++y)
      for (int x = 0; x < page.w; ++x)
        if (out[y*page.w+x] != r.color(x*r.density/scale,y*r.density/scale))
          throw std::runtime_error("Desktop pixels differ from page");
    int x = pointsW/2, y = pointsH/2;
    check(hit(x,y) && x == width/2 && y == height/2, "Page pointer mapping failed");
    if (page.x > 0 && page.y > 0) {
      x = y = 0;
      check(!hit(x,y), "Letterbox should ignore pointer events");
    }
    std::cout << SDL_GetCurrentVideoDriver() << " " << pixelsW << "x" << pixelsH
              << " at " << scale << "x, " << out.size() << " matching pixels" << std::endl;
  }
};

void window(Reader& r, int verify) {
  if (SDL_Init(SDL_INIT_VIDEO) != 0) throw std::runtime_error(SDL_GetError());
  const int w = verify == 2 ? 1172 : verify == 4 ? width*2 : width, h = verify == 2 ? 1598 : verify == 4 ? height*2 : height;
  SDL_Window* win = SDL_CreateWindow(r.book.metadata().title, SDL_WINDOWPOS_CENTERED, SDL_WINDOWPOS_CENTERED,
    w, h, verify && verify != 3 ? SDL_WINDOW_HIDDEN : SDL_WINDOW_RESIZABLE | SDL_WINDOW_ALLOW_HIGHDPI | (verify ? SDL_WINDOW_HIDDEN : 0));
  check(win, SDL_GetError());
  auto renderer = SDL_CreateRenderer(win, -1, 0);
  check(renderer, SDL_GetError());
  const Viewport initial(win,renderer);
  SDL_SetWindowMinimumSize(win, (width*initial.pointsW + initial.pixelsW-1)/initial.pixelsW,
                           (height*initial.pointsH + initial.pixelsH-1)/initial.pixelsH);
  SDL_Texture* texture = nullptr;
  int density = 0;
  if (verify==4) r.command("retina",1);
  SDL_SetRenderDrawColor(renderer, 59, 59, 59, 255);
  const auto start = Clock::now();
  const auto epoch = r.now;
  bool quit = false;
  std::string previousTitle;
  while (!quit && r.requested.empty()) {
    const Viewport viewport(win,renderer);
    if (r.density != density) {
      density = r.density;
      if (texture) SDL_DestroyTexture(texture);
      texture = SDL_CreateTexture(renderer,SDL_PIXELFORMAT_ARGB8888,SDL_TEXTUREACCESS_STREAMING,
                                  r.pixelWidth(),r.pixelHeight());
      check(texture, SDL_GetError());
      check(SDL_SetTextureScaleMode(texture, SDL_ScaleModeNearest)==0,SDL_GetError());
      if (density==2 && viewport.scale<2) viewport.resize(win,2);
    }
    const std::string title = std::string(r.book.metadata().title) + "   /   " +
        (density==2 ? "Retina" : "A4") + "   /   " + std::to_string(viewport.scale) + "x   /   " +
        std::to_string(r.outputTones()) + " tones   /   " + (r.family.ft ? "FreeType" : "stb");
    if (title != previousTitle) {
      SDL_SetWindowTitle(win,title.c_str());
      previousTitle = title;
    }
    void* pixels;
    int pitch;
    check(SDL_LockTexture(texture, nullptr, &pixels, &pitch) == 0, SDL_GetError());
    for (int y = 0; y < r.pixelHeight(); ++y) {
      auto row = reinterpret_cast<uint32_t*>(static_cast<uint8_t*>(pixels) + y * pitch);
      for (int x = 0; x < r.pixelWidth(); ++x) row[x] = r.color(x,y);
    }
    SDL_UnlockTexture(texture);
    if (SDL_RenderClear(renderer) || SDL_RenderCopy(renderer, texture, nullptr, &viewport.page))
      throw std::runtime_error(SDL_GetError());
    if (verify) viewport.verifyPixels(renderer,r);
    SDL_RenderPresent(renderer);
    if (verify) break;
    SDL_Event e;
    do {
      int timeout = r.nextCheckpoint ? int((r.nextCheckpoint - r.now) * 1000) : -1;
      int received = SDL_WaitEventTimeout(&e, timeout);
      r.advanceTo(epoch + std::chrono::duration_cast<std::chrono::seconds>(Clock::now() - start).count());
      if (!received) {
        check(timeout >= 0, SDL_GetError());
        e.type = 0;
      }
    } while (e.type != SDL_QUIT && e.type != SDL_KEYDOWN && e.type != SDL_MOUSEBUTTONDOWN &&
             !(e.type == SDL_WINDOWEVENT && (e.window.event == SDL_WINDOWEVENT_EXPOSED ||
               e.window.event == SDL_WINDOWEVENT_SIZE_CHANGED)));
    if (e.type == SDL_QUIT) quit = true;
    if (e.type == SDL_MOUSEBUTTONDOWN) {
      if (!viewport.hit(e.button.x, e.button.y)) continue;
      if (r.view == "reader" && e.button.button == SDL_BUTTON_RIGHT) r.wordAt(e.button.x,e.button.y);
      else if (r.view == "reader") r.command(r.asleep ? "wake" : e.button.x < width / 3 ? "prev" : "next");
      else if (e.button.y > 690) r.command("back");
      else if (r.view == "library" && e.button.y >= 164) {
        int row = r.cursor/5*5 + (e.button.y-164)/104;
        if (row < int(r.library.size())) { r.cursor = row; r.command("select"); }
      } else if ((r.view=="settings" || r.view=="rendering" || r.view=="contents") && e.button.y>=154) {
        int row = (e.button.y-154)/(r.view=="contents" ? 64 : 52);
        int i = r.cursor/Reader::rows*Reader::rows+row;
        if (row<Reader::rows && i<r.rowCount()) {
          r.cursor = i;
          r.command(r.view=="contents" ? "select" : e.button.x<405 ? "left" : "right");
        } else if (r.view=="settings" && r.mode==2) {
          r.cursor = r.cursor<Reader::rows ? Reader::rows : 0;
          r.draw();
        }
      } else if (r.view == "dictionary") r.command(e.button.x < width/2 ? "left" : "right");
    }
    if (e.type != SDL_KEYDOWN) continue;
    auto key = e.key.keysym.sym;
    if (key == SDLK_1 || key == SDLK_2) {
      if (key==SDLK_1 && r.density==2) r.command("retina",0);
      viewport.resize(win, key == SDLK_1 ? 1 : 2);
      continue;
    }
    if (!e.key.repeat && (key==SDLK_g || key==SDLK_h || key==SDLK_v)) {
      if (key==SDLK_g) r.command("tones",r.nextTones(1));
      if (key==SDLK_h) r.command("retina",r.density==1);
      if (key==SDLK_v) r.command("engine",!r.family.ft);
      continue;
    }
    if (key==SDLK_r || key==SDLK_t || key==SDLK_c) {
      const char* name = key==SDLK_r ? "rendering" : key==SDLK_t ? "settings" : "contents";
      r.command(r.view==name ? "back" : name);
      continue;
    }
    if (r.view != "reader") {
      if (key == SDLK_ESCAPE) { r.command("back"); continue; }
      if (key == SDLK_RETURN || key == SDLK_SPACE) { r.command("select"); continue; }
      if (key == SDLK_UP || key == SDLK_DOWN) { r.command(key == SDLK_UP ? "up" : "down"); continue; }
      if (key == SDLK_LEFT || key == SDLK_RIGHT) { r.command(key == SDLK_LEFT ? "left" : "right"); continue; }
      if (key != SDLK_l && key != SDLK_t && key != SDLK_d && key != SDLK_i &&
          key != SDLK_s && key != SDLK_p && key != SDLK_q) continue;
    }
    switch (key) {
      case SDLK_l: r.command("library"); break;
      case SDLK_d: r.command("dictionary"); break;
      case SDLK_i: r.command("sync-info"); break;
      case SDLK_q: case SDLK_ESCAPE: quit = true; break;
      case SDLK_RIGHT: case SDLK_PAGEDOWN: case SDLK_SPACE: r.command("next"); break;
      case SDLK_LEFT: case SDLK_PAGEUP: r.command("prev"); break;
      case SDLK_HOME: r.command("first"); break;
      case SDLK_END: r.command("last"); break;
      case SDLK_UP: r.command("previous-section"); break;
      case SDLK_DOWN: r.command("next-section"); break;
      case SDLK_MINUS: r.command("size", std::max(16, int(r.place.size) - 2)); break;
      case SDLK_PLUS: case SDLK_EQUALS: r.command("size", std::min(42, int(r.place.size) + 2)); break;
      case SDLK_s: r.command(r.asleep ? "wake" : "sleep"); break;
      case SDLK_f: r.command("finish"); break;
      case SDLK_p: r.screenshot(); r.report(); break;
    }
  }
  if (!verify) r.command("sleep");
  SDL_DestroyTexture(texture);
  SDL_DestroyRenderer(renderer);
  SDL_DestroyWindow(win);
  SDL_Quit();
}
#endif

int main(int argc, char** argv) try {
  FontHeap::install();
  auto base = fs::absolute(argv[0]).parent_path();
  if (base.filename() == "MacOS") base = base.parent_path().parent_path().parent_path();
  fs::path file = base / "sample.epub", dir = base / "state";
  fs::path font = base / "sdk/libs/book/FreeInkBook/test/fixtures/fonts/DejaVuSans.ttf";
  int kib = 256;
  Settings settings;
  settings.base = base;
  int64_t start = std::time(nullptr);
  bool headless = false;
  [[maybe_unused]] int verify = 0;
  for (int i = 1; i < argc; ++i) {
    std::string opt = argv[i];
    if (opt == "--reverse-turner") settings.reverse = true;
    else if (opt == "--headless") headless = true;
    else if (opt == "--sync-library") settings.syncLibrary = true;
    else if (opt == "--sync-driver") settings.syncDriver = true;
    else if (opt == "--check-window") verify = 1;
    else if (opt == "--check-resize") verify = 2;
    else if (opt == "--check-retina") verify = 3;
    else if (opt == "--check-detail") verify = 4;
    else if (opt == "--help") {
      std::cout << "mise pocket [--file BOOK.epub] [--state DIR] [--font FONT.ttf] [--scratch-kib N]\n"
        "Left/right or click to turn, up/down for chapters, +/- size, S sleep/wake, F finish, P capture, Q quit.\n"
        "L library, T typography, D dictionary or right-click a word, I sync status. Arrows navigate, Enter selects, Esc returns.\n"
        "--library DIR adds local EPUBs. --dictionary FILE accepts a StarDict .ifo or a tab-separated word list.\n"
        "C contents, R rendering, V toggle rasterizer, H Retina detail. Up/down follow the table of contents.\n"
        "contents, section N, next-section, previous-section, rendering, mode 0..2, engine 0|1, hint 0..4,\n"
        "stroke 0..4, darken 0|1, contrast -1..2, retina 0|1.\n"
        "1 and 2 set the drawable pixel scale. G cycles 3, 4, 256 and 2 tones. --tones N sets the initial preview.\n"
        "--bold FILE --italic FILE --bold-italic FILE --fallback FILE, or --variable FILE --weight 400.\n"
        "--index-kib N, --cache-limit BYTES and --journal-limit BYTES constrain the test reader.\n"
        "justify 0|1, hyphenate 0|1, indent 0..3, paragraph 0..200, hid PAGE USAGE, corrupt-cache\n"
        "--sync-library scans closed journals in an isolated --state directory with --sync-driver.\n"
        "--minimum 3 --idle 90 set the visit limits in seconds. --retry-min 15 sets the first retry (0 disables).\n"
        "--headless [--start UNIX] reads one command per line and prints one JSON object per command.\n"
        "--sync-driver adds sync requests in headless mode. Reply ok or retry to each request. Use sync for a manual attempt.\n"
        "library, settings, dictionary [WORD], word-at X Y, sync-info, up, down, left, right, select, back, clock UNIX (after --start 0), recover-clock BOOT_UNIX\n"
        "state, next, prev, first, last, chapter N, seek N, fragment ID [DELTA], export SIZE, size N, wait SECONDS, sleep, wake, finish, text, screenshot, low, charged, ack\n";
      return 0;
    } else {
      check(i+1 < argc, "Missing value for " + opt);
      std::string value = argv[++i];
      if (opt == "--file") file = value;
      else if (opt == "--library") settings.library = value;
      else if (opt == "--dictionary") settings.dictionary = value;
      else if (opt == "--state") dir = value;
      else if (opt == "--bold") settings.bold = value;
      else if (opt == "--italic") settings.italic = value;
      else if (opt == "--bold-italic") settings.boldItalic = value;
      else if (opt == "--variable") settings.variable = value;
      else if (opt == "--tones") settings.tones = std::stoi(value);
      else if (opt == "--weight") settings.weight = std::stoi(value);
      else if (opt == "--fallback") settings.fallbacks.emplace_back(value);
      else if (opt == "--font") font = value;
      else if (opt == "--scratch-kib") kib = std::stoi(value);
      else if (opt == "--cache-limit") settings.cacheLimit = std::stoull(value);
      else if (opt == "--journal-limit") settings.journalLimit = std::stoull(value);
      else if (opt == "--index-kib") settings.indexKib = std::stoi(value);
      else if (opt == "--minimum") settings.minimum = std::stoi(value);
      else if (opt == "--idle") settings.idle = std::stoi(value);
      else if (opt == "--retry-min") settings.retryMinutes = std::stoi(value);
      else if (opt == "--start") start = std::stoll(value);
      else throw std::runtime_error("Unknown option " + opt);
    }
  }
  settings.explicitTones = settings.tones != 0;
  if (!settings.tones) settings.tones = headless ? 2 : 3;
  check(settings.tones == 2 || settings.tones == 3 || settings.tones == 4 || settings.tones == 256,
        "Expected 2, 3, 4 or 256 tones");
  check(start >= 0 && start < 4102444800LL && (headless || start > 0), "Invalid start time");
  check(settings.indexKib > 0 && settings.indexKib <= 4096, "Invalid index allocation");
  check(kib > 0 && kib <= 4096, "Expected 1 to 4096 KiB of scratch");
  check(settings.minimum >= 1 && settings.minimum <= settings.idle && settings.idle <= 3600,
        "Visit bounds must be 1 to 3600 seconds");
  check(settings.retryMinutes >= 0 && settings.retryMinutes <= 120, "Expected 0 to 120 minutes");
  check(!settings.syncLibrary || settings.syncDriver, "--sync-library requires --sync-driver");
  check(headless || !settings.syncDriver, "--sync-driver requires --headless");
  bool switched = false;
  for (;;) {
    Reader r(file, font, dir, kib, start, settings);
    if (headless) {
      r.sync("open");
      if (switched) r.report();
      std::string line, op;
      while (std::getline(std::cin, line)) {
        std::istringstream in(line);
        int64_t n = -1;
        if (!(in >> op)) continue;
        if (op == "word-at") {
          int x, y;
          check(bool(in >> x >> y), "Expected word coordinates");
          r.wordAt(x,y);
        } else if (op == "hid") {
          unsigned usagePage, usage;
          check(bool(in >> usagePage >> usage), "Expected a usage page and usage");
          r.hid(usagePage, usage);
        } else if (op == "dictionary") {
          std::string query;
          in >> query;
          for (auto& c : query) {
            check(query.size() <= 255, "Expected a short word");
            c = char(std::tolower(static_cast<unsigned char>(c)));
          }
          r.panel(op, query);
        } else if (op == "adopt") {
          Place p;
          check(bool(in >> p.chapter >> p.page >> p.anchor >> p.size >> std::boolalpha >> p.finished),
                "Invalid edition position");
          r.adopt(p);
        } else if (op == "fragment") {
          std::string id;
          in >> id;
          int64_t delta = 0;
          if (in >> std::ws && !in.eof()) check(bool(in >> delta), "Invalid fragment offset");
          r.fragment(id, delta);
        } else {
          in >> n;
          r.command(op, n);
        }
        if (!r.requested.empty()) break;
        r.report();
      }
    } else {
#ifdef POCKET_SDL
      window(r, verify);
#else
      throw std::runtime_error("Build with SDL2 to display the reader");
#endif
    }
    if (r.requested.empty()) break;
    settings.tones = r.settings.tones;
    settings.initialDensity = r.density;
    start = r.log.boot ? 0 : r.now;
    switched = true;
    file = r.requested;
  }
  return 0;
} catch (const std::exception& e) {
  std::cerr << "Pocket reader: " << e.what() << '\n';
  return 1;
}
