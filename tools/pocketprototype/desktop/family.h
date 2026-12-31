// Owned font data must outlive the faces referred to by FreeInk's FontChain.
#pragma once
#include <cstdlib>
#include <cstddef>
#ifdef POCKET_FREETYPE
#include <FtFont.h>
using FtFace = freeink::font::FtFont;
constexpr bool hasFreeType = true;
#else
constexpr bool hasFreeType = false;
#endif

// Measure the SDK's actual FreeType requests, including the shared library.
// The host allocator's padding and bookkeeping are outside this measurement.
struct FontHeap {
  static inline size_t used = 0, peak = 0;
  struct alignas(std::max_align_t) Header { size_t size; };

  static void* resize(void*, void* ptr, size_t, size_t size) {
    auto* block = ptr ? static_cast<Header*>(ptr)-1 : nullptr;
    size_t old = block ? block->size : 0;
    if (!size) {
      used -= old;
      std::free(block);
      return nullptr;
    }
    if (size > SIZE_MAX-sizeof(Header)) return nullptr;
    block = static_cast<Header*>(std::realloc(block,sizeof(Header)+size));
    if (!block) return nullptr;
    block->size = size;
    used = used-old+size;
    peak = std::max(peak,used);
    return block+1;
  }
  static void install() {
#ifdef POCKET_FREETYPE
    FtFace::MemoryCallbacks callbacks;
    callbacks.allocate = [](void* ctx,size_t n) { return resize(ctx,nullptr,0,n); };
    callbacks.deallocate = [](void* ctx,void* p) { resize(ctx,p,0,0); };
    callbacks.reallocate = resize;
    check(FtFace::configureMemory(&callbacks),"Cannot measure font allocations");
#endif
  }
};

// Redraw outlines at twice the resolution while keeping every glyph origin
// on the device's layout grid. Independent 2x advances would drift across a line.
struct RetinaFace : RenderFont {
  RenderFont* face;
  explicit RetinaFace(RenderFont* f) : face(f) {}
  bool hasGlyph(uint32_t cp) const override { return face->hasGlyph(cp); }
  int16_t advance(uint32_t cp,uint16_t px,uint8_t flags) override {
    return 2*face->advance(cp,px,flags);
  }
  int16_t kerning(uint32_t a,uint32_t b,uint16_t px,uint8_t flags) override {
    return 2*face->kerning(a,b,px,flags);
  }
  int16_t lineHeight(uint16_t px) override { return 2*face->lineHeight(px); }
  int16_t ascent(uint16_t px) override { return 2*face->ascent(px); }
  const GlyphBitmap* rasterize(uint32_t cp,uint16_t px) override {
    return face->rasterize(cp,2*px);
  }
};

#ifdef POCKET_FREETYPE
// FreeType loads an outline for each advance. Reuse measurements across
// line breaking and painting. The face is rebuilt when its options change.
struct MeasuredFace : FtFace {
  struct Metric {
    uint32_t cp;
    uint16_t size;
    int16_t width;
  };
  Metric metrics[256]{};
  size_t hits = 0;
  int16_t advance(uint32_t cp,uint16_t px,uint8_t flags) override {
    auto& m = metrics[(cp+px*31)%256];
    if (m.cp==cp && m.size==px) ++hits;
    else m = {cp,px,FtFace::advance(cp,px,flags)};
    return m.width;
  }
};
#endif

struct Family {
  struct StaticFace {
    Bytes bytes;
    uint8_t style;
    std::unique_ptr<Pool> cache;
    std::unique_ptr<RenderFont> face;
  };
  std::vector<StaticFace> resident;
#ifdef POCKET_FREETYPE
  std::unique_ptr<Source> stream;
  std::vector<std::unique_ptr<FtFace>> streamed;
#endif
  FontChain chain, retina;
  std::vector<std::unique_ptr<RetinaFace>> scaled;
  size_t bytes = 0;
  unsigned count = 0;
  bool ft = false, darken = false;
  int hint = 0, stroke = 0;

  void add(const fs::path& path, uint8_t style) {
    if (path.empty()) return;
    Source source(path);
    check(source.size() <= 2 * 1024 * KiB && bytes + source.size() <= 6 * 1024 * KiB,
          "Resident fonts exceed the desktop budget");
    auto& f = resident.emplace_back();
    f.style = style;
    f.bytes.resize(source.size());
    check(source.readAt(0, f.bytes.data(), f.bytes.size()) == int(f.bytes.size()), "Cannot read font");
    bytes += source.size();
    ++count;
  }

  void attach(RenderFont* face, uint8_t style) {
    scaled.push_back(std::make_unique<RetinaFace>(face));
    check(chain.add(face,style) && retina.add(scaled.back().get(),style), "Too many faces");
  }
#ifdef POCKET_FREETYPE
  void tune(FtFace& face) {
    FtFace::RenderOptions options;
    options.hinting = static_cast<FtFace::HintingMode>(hint);
    options.embolden26_6 = stroke*8;
    options.stemDarkening = darken;
    check(face.setRenderOptions(options), "Unsupported font settings");
  }
#endif
  void rebuild() {
    chain = {};
    retina = {};
    scaled.clear();
    for (auto& f : resident) {
      f.face.reset();
      f.cache.reset();
    }
    FontHeap::peak = FontHeap::used;
#ifdef POCKET_FREETYPE
    for (size_t i = 0; i < streamed.size(); ++i) {
      tune(*streamed[i]);
      attach(streamed[i].get(),i);
    }
#endif
    for (auto& f : resident) {
#ifdef POCKET_FREETYPE
      if (ft) {
        auto face = std::make_unique<MeasuredFace>();
        check(face->init(f.bytes.data(),f.bytes.size(),24), "Cannot initialize FreeType face");
        tune(*face);
        f.face = std::move(face);
      } else
#endif
      {
        f.cache = std::make_unique<Pool>(128);
        auto face = std::make_unique<TtfFont>();
        check(face->init(f.bytes.data(),f.bytes.size(),f.cache->arena), "Cannot load TTF font");
        f.face = std::move(face);
      }
      attach(f.face.get(),f.style);
    }
  }

  size_t metricsHits() const {
    size_t total=0;
#ifdef POCKET_FREETYPE
    if (ft) for (auto& f : resident) total += static_cast<MeasuredFace*>(f.face.get())->hits;
#endif
    return total;
  }

  size_t peak() const {
    size_t total = 0;
    for (const auto& f : resident) if (f.cache) total += f.cache->arena.highWater();
    return total;
  }

  void variable(const fs::path& path, int weight) {
#ifdef POCKET_FREETYPE
    ft = true;
    stream = std::make_unique<Source>(path);
    check(weight >= 100 && weight <= 1000, "Invalid font weight");
    auto read = [](void* ptr, unsigned long offset, unsigned char* data, unsigned long length) -> unsigned long {
      auto& source = *static_cast<Source*>(ptr);
      if (!length) return offset > source.size() ? 1 : 0;
      if (length > UINT32_MAX) return 0;
      return source.readAt(offset, data, uint32_t(length));
    };
    for (unsigned style = 0; style < 4; ++style) {
      auto face = std::make_unique<FtFace>();
      int w = (style & StyleBold) ? std::min(weight+300,1000) : weight;
      check(face->initStream(read, stream.get(), stream->size(), 24, w, style & StyleItalic),
            "Cannot load streamed font");
      ++count;
      streamed.push_back(std::move(face));
    }
#else
    (void)path;
    (void)weight;
    throw std::runtime_error("Variable fonts need pkg-config and freetype2");
#endif
  }
};
