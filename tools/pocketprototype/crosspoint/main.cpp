#include <KOReaderXPath.h>
#include <ProgressMapper.h>
#include <fstream>
#include <iostream>
#include <iterator>

int main(int argc, char** argv) {
  if (argc != 2) return 1;
  std::ifstream source(argv[1]);
  if (!source) return 1;
  auto epub = std::make_shared<Epub>(std::string(std::istreambuf_iterator<char>(source), {}));
  GfxRenderer renderer;
  std::string input;
  while (std::getline(std::cin, input)) {
    if (input.empty()) continue;
    SavedProgressPosition saved{input, 0};
    if (input.front() != '/') {
      CrossPointPosition pos{};
      pos.hasVisibleTextOffset = true;
      pos.visibleTextOffset = std::stoul(input);
      saved = ProgressMapper::toSavedProgress(epub, pos);
    }
    normalizeEpubBodies(saved.xpath);
    auto resolved = ProgressMapper::toCrossPoint(epub, saved, renderer);
    std::cout << input << '\t' << saved.xpath << '\t';
    if (resolved.hasVisibleTextOffset) {
      auto regenerated = ProgressMapper::toSavedProgress(epub, resolved);
      auto second = ProgressMapper::toCrossPoint(epub, regenerated, renderer);
      std::cout << resolved.visibleTextOffset << '\t' << regenerated.xpath << '\t'
                << (second.hasVisibleTextOffset ? int64_t(second.visibleTextOffset) : -1);
    } else {
      std::cout << "-1\t\t-1";
    }
    std::cout << std::endl;
  }
}
