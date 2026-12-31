// Host reference for the A4 trial. Render ordinary portrait pixels with
// uncached FreeType, then translate every pixel to a panel transition.
#include <FtFont.h>
#include "tones.h"
#include <algorithm>
#include <cstdio>
#include <fstream>
#include <iterator>
#include <string>
#include <vector>
#include <zlib.h>

using Font = freeink::font::FtFont;
using Bytes = std::vector<uint8_t>;

Bytes readAll(const char* path) {
  std::ifstream input(path, std::ios::binary);
  return {std::istreambuf_iterator<char>(input), {}};
}

int draw(const std::vector<Font*>& faces, int px, const std::u16string& text, int pos, Bytes& frame) {
  const int n = int(text.size());
  for (int line = 0; line < 22 && pos < n; ++line) {
    while (pos < n && text[pos] == ' ') ++pos;
    int right = pos, space = -1, width = 0;
    for (; right < n && text[right] != '\n'; ++right) {
      if (text[right] == ' ') space = right;
      Font& font = *faces[right];
      if (right > pos && faces[right-1] == &font) width += font.kerning(text[right-1], text[right], px, 0);
      width += font.advance(text[right], px, 0);
      if (width > 504) {
        if (space >= 0) right = space;
        break;
      }
    }
    int x = 24;
    for (int i = pos; i < right; ++i) {
      Font& font = *faces[i];
      if (i > pos && faces[i-1] == &font) x += font.kerning(text[i-1], text[i], px, 0);
      auto* g = font.rasterize(text[i], px);
      if (!g) return -1;
      for (int y = 0; y < g->height; ++y) {
        for (int j = 0; j < g->width; ++j) {
          const int dx = x + g->xoff + j, dy = 56 + 32 * line + g->yoff + y;
          if (dx < 0 || dx >= 552 || dy < 0 || dy >= 768) return -1;
          auto& pixel = frame[dy * 552 + dx];
          pixel = std::min(pixel, uint8_t(255 - g->pixels[y * g->width + j]));
        }
      }
      x += font.advance(text[i], px, 0);
    }
    pos = right;
    if (pos < n && (text[pos] == ' ' || text[pos] == '\n')) ++pos;
  }
  return pos;
}

unsigned checksum(const Bytes& old, const Bytes& frame) {
  Bytes planes(52992 * 2);
  for (int y = 0; y < 768; ++y) {
    for (int x = 0; x < 552; ++x) {
      // Model the monochrome driver's bottom-first transfer for both planes.
      const int framebufferRow = 551 - x;
      const int i = y * 552 + x, at = (551 - framebufferRow) * 96 + y / 8;
      auto code = pocket::grayTransition(pocket::graySample(old[i]) & 3, pocket::graySample(frame[i]) & 3);
      const int mask = 128 >> (y % 8);
      if (code & 2) planes[at] |= mask;
      if (code & 1) planes[52992 + at] |= mask;
    }
  }
  return crc32(0, planes.data(), planes.size());
}

#include "check-book.h"

int main(int argc, char** argv) {
  bool book = argc == 6 && std::string(argv[1]) == "--book";
  if (book) { --argc; ++argv; }
  if (argc != 4 && argc != 5) return 2;
  auto file = readAll(argv[1]), data = readAll(argv[2]);
  if (file.empty() || data.empty() || data.size() % 2) return 2;
  Bytes alternate;
  Font font, italic;
  Font::RenderOptions options;
  options.hinting = Font::HintingMode::Light;
  if (!font.init(file.data(), file.size(), 24) || !font.setRenderOptions(options)) return 2;

  if (argc == 5) {
    alternate = readAll(argv[4]);
    if (alternate.empty() || !italic.init(alternate.data(), alternate.size(), 24) ||
        !italic.setRenderOptions(options)) return 2;
  }
  std::ifstream log(argv[3]);
  if (book) return checkBook(font,italic,data,log);
  std::u16string text;
  std::vector<Font*> faces;
  bool emphasis = false;
  for (size_t i = 0; i < data.size(); i += 2) {
    char16_t cp = data[i] | (data[i+1] << 8);
    if (argc == 5 && cp == '*') {
      emphasis = !emphasis;
      continue;
    }
    text.push_back(cp);
    faces.push_back(emphasis && cp > ' ' ? &italic : &font);
  }
  if (emphasis) return 2;
  std::string line;
  bool fromCard = false;
  for (int px : {24, 20}) {
    Bytes old(552 * 768, 255);
    int start[4]{}, turn = 0;
    for (int page : {0, 1, 2, 1, 0, 1, 2, 1, 0}) {
      Bytes frame(552 * 768, 255);
      int end = draw(faces, px, text, start[page], frame);
      if (end <= start[page]) return 1;
      start[page+1] = end;
      unsigned expected = checksum(old, frame);
      do {
        if (!std::getline(log, line)) return 1;
        if (line.find("CARD psram=") != std::string::npos) fromCard = true;
      } while (line.find("TEXT px=") == std::string::npos);
      char prefix[100], crc[24];
      std::snprintf(prefix, sizeof prefix, "TEXT px=%d page=%d ahead=%d range=%d-%d ",
                    px, page+1, turn > 4, start[page], end);
      std::snprintf(crc, sizeof crc, " crc=%08x", expected);
      if (line.find(prefix) == std::string::npos || line.find(crc) == std::string::npos) {
        std::fprintf(stderr, "Expected %s%s, got %s\n", prefix, crc, line.c_str());
        return 1;
      }
      old.swap(frame);
      ++turn;
    }
  }
  int checked = 0;
  if (fromCard) {
    // The card program also draws every page in memory, without refreshing
    // the physical panel for the rest of the chapter.
    for (int px : {24, 20}) {
      Bytes old(552 * 768, 255);
      int page = 0, pos = 0;
      while (pos < int(text.size())) {
        Bytes frame(552 * 768, 255);
        int end = draw(faces, px, text, pos, frame);
        if (end <= pos) return 1;
        char expected[100];
        std::snprintf(expected, sizeof expected, "CHAPTER px=%d page=%d range=%d-%d crc=%08x",
                      px, ++page, pos, end, checksum(old, frame));
        do {
          if (!std::getline(log, line) || line.find("TEXT complete") != std::string::npos) return 1;
        } while (line.find("CHAPTER ") == std::string::npos);
        if (line.find(expected) == std::string::npos) {
          std::fprintf(stderr, "Expected %s, got %s\n", expected, line.c_str());
          return 1;
        }
        old.swap(frame);
        pos = end;
        ++checked;
      }
    }
  }
  bool complete = false;
  while (std::getline(log, line)) {
    if (line.find("TEXT px=") != std::string::npos || line.find("CHAPTER ") != std::string::npos) return 1;
    if (line.find("TEXT complete") != std::string::npos) complete = true;
    if (complete && (!fromCard || line.find("CARD result=1 ") != std::string::npos)) {
      puts("All 18 displayed page ranges and two-plane checksums match the host reference");
      if (fromCard) std::printf("Also verified %d in-memory chapter frames\n", checked);
      return 0;
    }
  }
  return 1;
}
