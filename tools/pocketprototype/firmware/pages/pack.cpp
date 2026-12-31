// Convert one two-tone desktop screenshot to a compressed native A4 frame.
#include "../a4.h"
#include <array>
#include <fstream>
#include <string>
#include <vector>
#include <zlib.h>

int main(int argc, char **argv) {
  if (argc != 3) return 2;
  std::ifstream input(argv[1], std::ios::binary);
  std::string header, dimensions;
  std::array<uint8_t, 552 * 768 / 8> source, frame;
  if (!std::getline(input, header) || header != "P4" ||
      !std::getline(input, dimensions) || dimensions != "552 768" ||
      !input.read(reinterpret_cast<char*>(source.data()), source.size()) || input.peek() != EOF) {
    fprintf(stderr, "Expected a 552 x 768 desktop PBM capture at two tones\n");
    return 1;
  }
  frame.fill(0xff);
  for (int y = 0; y < 768; ++y)
    for (int x = 0; x < 552; ++x)
      if (source[y * 69 + x / 8] & (0x80u >> (x % 8))) pocket::inkPixel(frame.data(), x, y);

  uLongf length = compressBound(frame.size());
  std::vector<uint8_t> compressed(length);
  if (compress2(compressed.data(), &length, frame.data(), frame.size(), Z_BEST_COMPRESSION) != Z_OK)
    return 1;
  std::ofstream output(argv[2], std::ios::binary);
  output.write(reinterpret_cast<const char*>(compressed.data()), length);
  output.close();
  return output ? 0 : 1;
}
