// Compress independent strips in controller transfer order. The pure-RAM
// probe cannot allocate the SDK's usual full-page history in PSRAM.
#include "tones.h"
#include <cstdio>
#include <fstream>
#include <string>
#include <vector>
#include <zlib.h>

int main(int argc, char** argv) {
  if (argc != 3) return 2;
  std::ifstream input(argv[1], std::ios::binary);
  std::string header, dimensions, max;
  std::vector<uint8_t> source(552 * 768);
  if (!std::getline(input, header) || header != "P5" || !std::getline(input, dimensions) ||
      dimensions != "552 768" || !std::getline(input, max) || max != "255" ||
      !input.read(reinterpret_cast<char*>(source.data()), source.size()) || input.peek() != EOF) {
    fprintf(stderr, "Expected a 552 x 768 desktop PGM capture at 256 tones\n");
    return 1;
  }
  std::ofstream output(argv[2], std::ios::binary);
  uint8_t strip[pocket::stripBytes];
  std::vector<uint8_t> compressed(compressBound(sizeof strip));
  for (int x = 0; x < 552; x += pocket::stripRows) {
    int at = 0;
    for (int i = x; i < x + pocket::stripRows; ++i) {
      for (int y = 0; y < 768; y += 2) {
        // Reserve the empty right end of the desktop header for the mode.
        auto sample = [&](int row) -> uint8_t {
          if (i < 504 || i >= 519 || row < 18 || row >= 39) return pocket::graySample(source[row * 552 + i]);
          constexpr uint8_t three[] = {30, 1, 1, 14, 1, 1, 30};
          constexpr uint8_t four[] = {2, 6, 10, 18, 31, 2, 2};
          const int bit = 16 >> ((i - 504) / 3), r = (row - 18) / 3;
          return ((three[r] & bit) ? 0 : 3) | ((four[r] & bit) ? 0 : 12);
        };
        strip[at++] = sample(y) * 16 + sample(y + 1);
      }
    }
    uLongf length = compressed.size();
    if (compress2(compressed.data(), &length, strip, sizeof strip, Z_BEST_COMPRESSION) != Z_OK ||
        length > 65535)
      return 1;
    output.put(char(length & 255));
    output.put(char(length >> 8));
    output.write(reinterpret_cast<const char*>(compressed.data()), length);
  }
  output.close();
  return output ? 0 : 1;
}
