// The Go reference stream has three little-endian words per group
// (first spine item, exclusive end, length), then styled UTF-16 units.
struct ReferenceGroup {
  unsigned start, end, length;
  size_t offset;
  std::vector<unsigned> boundaries{0};
  Bytes first, last;
};

int checkBook(Font& regular, Font& italic, const Bytes& data, std::ifstream& log) {
  std::vector<ReferenceGroup> groups;
  int pair = -1, pages = 0;
  unsigned spine = 0;
  for (size_t i = 0; i < data.size();) {
    if (data.size()-i < 12) return 1;
    auto word = [&](int a) {
      return data[i+a] | unsigned(data[i+a+1]) << 8 | unsigned(data[i+a+2]) << 16 | unsigned(data[i+a+3]) << 24;
    };
    ReferenceGroup group{word(0),word(4),word(8),i+12,{0},{},{}};
    if (group.start != spine || group.end <= spine || !group.length || group.length > (data.size()-i-12)/2) return 1;
    if (pair < 0 && !groups.empty() && groups.back().start+1 < spine && spine+1 < group.end)
      pair = int(groups.size())-1;
    groups.push_back(group);
    spine = group.end;
    i += 12 + group.length*2;
  }
  if (groups.size() < 2) return 1;
  if (pair < 0) pair = 0;
  std::vector<std::string> events;
  std::string line;
  while (std::getline(log,line)) {
    for (auto key : {"NAV index=","NAV frame=","NAV group=","NAV pages=","NAV retry=","NAV reverse=","TEXT complete","CARD result="}) {
      auto at = line.find(key);
      if (at != std::string::npos) events.push_back(line.substr(at));
    }
  }
  size_t event = 0;
  auto expect = [&](const std::string& prefix) {
    if (event == events.size() || events[event].compare(0,prefix.size(),prefix)) {
      std::fprintf(stderr,"Expected %s, got %s\n",prefix.c_str(),event == events.size() ? "EOF" : events[event].c_str());
      return false;
    }
    ++event;
    return true;
  };
  if (!expect("NAV index=1 spine="+std::to_string(spine)+" groups="+std::to_string(groups.size())+" ")) return 1;
  for (size_t i = 0; i < groups.size(); ++i) {
    auto& g = groups[i];
    std::u16string text;
    std::vector<Font*> faces;
    for (size_t j = g.offset; j < g.offset+2*g.length; j+=2) {
      text.push_back(data[j] | ((data[j+1]&127)<<8));
      faces.push_back(data[j+1]&128 ? &italic : &regular);
    }
    int pos = 0;
    while (pos < int(text.size())) {
      Bytes frame(552*768,255);
      int end = draw(faces,24,text,pos,frame);
      if (end <= pos) return 1;
      if (!pos && (i == 0 || int(i) == pair || int(i) == pair+1)) g.first = frame;
      if (end == int(text.size()) && (i+1 == groups.size() || int(i) == pair)) g.last.swap(frame);
      g.boundaries.push_back(end);
      pos = end;
      ++pages;
    }
  }
  Bytes old(552*768,255);
  char expected[160];
  auto show = [&](int i, bool last) {
    auto& g = groups[i];
    int p = last ? int(g.boundaries.size())-2 : 0;
    auto& frame = last ? g.last : g.first;
    std::snprintf(expected,sizeof expected,"NAV frame=%d/%d range=%u-%u crc=%08x ",i,p,
                  g.boundaries[p],g.boundaries[p+1],checksum(old,frame));
    old = frame;
    return expect(expected);
  };
  if (!show(pair,false) || !show(pair,true) || !show(pair+1,false) || !show(pair,true) ||
      !show(pair+1,false) || !show(int(groups.size())-1,true) || !show(0,false)) return 1;
  for (size_t i = 0; i < groups.size(); ++i) {
    auto& g = groups[i];
    Bytes offsets;
    for (auto at : g.boundaries) for (int shift = 0; shift < 32; shift+=8) offsets.push_back(at >> shift);
    std::snprintf(expected,sizeof expected,"NAV group=%zu spine=%u-%u chars=%u pages=%zu crc=%08x ranges=%08x",
                  i,g.start,g.end,g.length,g.boundaries.size()-1,unsigned(crc32(0,data.data()+g.offset,g.length*2)),
                  unsigned(crc32(0,offsets.data(),offsets.size())));
    if (!expect(expected)) return 1;
  }
  if (!expect("NAV retry=1 ") || !expect("NAV pages="+std::to_string(pages)+" ") ||
      !expect("NAV reverse="+std::to_string(pages)+" ") || !expect("TEXT complete ") ||
      !expect("CARD result=1 ") || event != events.size()) return 1;
  std::printf("Matched %u spine items, %zu groups, %d page ranges and 7 two-plane display transitions\n",
              spine,groups.size(),pages);
  return 0;
}
