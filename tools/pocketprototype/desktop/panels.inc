// Reader members shared by the desktop window and headless commands.
std::unique_ptr<StarDict> lexicon;
int64_t lookupUs = 0;
int part = 0, parts = 1;
std::string view = "reader", word, definition;
int paragraphPct = 100, indent = 0, justify = 0, hyphenate = 0;
int spacing = 112, margin = 32, cursor = 0;
fs::path currentFile, requested;
struct Title {
  fs::path path;
  std::string title, author;
};
std::vector<Title> library;
std::vector<std::string> words;
std::map<std::string, std::string> dictionary = {
  {"station", "A place where trains stop so passengers can get on or off."},
  {"clock", "An instrument that measures and displays the time."},
  {"platform", "The raised area beside a railway track where passengers wait."},
  {"train", "A series of connected carriages travelling along a railway."},
  {"whistle", "A clear, high sound made by blowing air through a small opening."},
  {"evening", "The part of the day between afternoon and night."},
  {"carriage", "A vehicle that carries passengers as part of a train."},
  {"wind", "To turn a key or handle to tighten a spring in a mechanism."},
  {"window", "An opening that lets light or air into a room or a vehicle."}
};

void loadPreferences() {
  std::ifstream in(dir / "layout.txt");
  int a, b;
  if (in >> a >> b && a >= 96 && a <= 152 && b >= 16 && b <= 64) {
    spacing = a;
    margin = b;
    int c, d, e, f;
    if (in >> c >> d >> e >> f && c >= 0 && c <= 200 && d >= 0 && d <= 3 &&
        (e == 0 || e == 1) && (f == 0 || f == 1)) {
      paragraphPct = c; indent = d; justify = e; hyphenate = f;
    }
    int style, lines;
    bool sizes, align, space, inlineStyles, open, fixation;
    if (in >> style >> sizes >> align >> space >> inlineStyles >> open >> lines >> fixation &&
        style>=0 && style<=2 && lines>=1 && lines<=4) {
      mode=style; bookSizes=sizes; bookAlign=align; bookSpace=space;
      embedded=inlineStyles; preserveOpenings=open; widow=lines; focus=fixation;
    }
  }
  std::ifstream render(dir / "rendering.txt");
  int hint, stroke, ink, tones;
  bool ft, darken;
  if (render >> ft >> hint >> stroke >> darken >> ink >> tones &&
      hint>=0 && hint<=4 && stroke>=0 && stroke<=4 && ink>=-1 && ink<=2 &&
      (tones==2 || tones==3 || tones==4 || tones==256)) {
    family.ft = ft && hasFreeType;
    family.hint=hint; family.stroke=stroke; family.darken=darken;
    contrast=ink;
    if (!settings.explicitTones) settings.tones=tones;
  }
}

void restyle() {
  layout();
  locate(true);
  std::ofstream out(dir / "layout.txt");
  out << spacing << ' ' << margin << ' ' << paragraphPct << ' ' << indent << ' '
      << justify << ' ' << hyphenate << ' ' << mode << ' ' << bookSizes << ' ' << bookAlign
      << ' ' << bookSpace << ' ' << embedded << ' ' << preserveOpenings << ' ' << widow
      << ' ' << focus << '\n';
  out.close();
  check(out.good(), "Cannot save layout");
  checkpoint();
  draw();
}

static constexpr int shades[] = {3,4,256,2};
int nextTones(int delta) const {
  for (int i=0; i<4; ++i) if (settings.tones==shades[i]) return shades[(i+4+delta)%4];
  return 3;
}

void renderSetting(const std::string& op,int64_t n) {
  bool reflow = false;
  if (op=="retina") {
    check(n==0 || n==1,"Expected 0 or 1");
    density = n+1;
    return draw();
  }
  if (op=="tones") {
    check(n==2 || n==3 || n==4 || n==256,"Expected 2, 3, 4 or 256 tones");
    density = 1;
    settings.tones = n;
  } else if (op=="contrast") {
    check(n>=-1 && n<=2,"Expected ink level -1 to 2");
    contrast = n;
  } else {
    check(n>=0 && n<=((op=="hint" || op=="stroke") ? 4 : 1),"Invalid font option");
    if (!hasFreeType || (op=="engine" && !settings.variable.empty())) return;
    family.ft = op=="engine" ? bool(n) : true;
    if (op=="hint") family.hint = n;
    if (op=="stroke") family.stroke = n;
    if (op=="darken") family.darken = n;
    family.rebuild();
    reflow = true;
  }
  std::ofstream out(dir / "rendering.txt");
  out << family.ft << ' ' << family.hint << ' ' << family.stroke << ' ' << family.darken
      << ' ' << contrast << ' ' << settings.tones << '\n';
  out.close();
  check(out.good(),"Cannot save rendering settings");
  if (reflow) restyle();
  else draw();
}

static constexpr int rows = 8;
int rowCount() const {
  if (view=="library") return library.size();
  if (view=="dictionary") return words.size();
  if (view=="settings") return mode==2 ? 15 : 8;
  if (view=="contents") return sections.size();
  if (view=="rendering") return 7;
  return 1;
}

void adjust(int delta) {
  if (view=="rendering") {
    switch(cursor) {
      case 0: return renderSetting("engine",!family.ft);
      case 1: return renderSetting("hint",(family.hint+5+delta)%5);
      case 2: return renderSetting("stroke",std::clamp(family.stroke+delta,0,4));
      case 3: return renderSetting("darken",!family.darken);
      case 4: return renderSetting("contrast",std::clamp(contrast+delta,-1,2));
      case 5: return renderSetting("tones",nextTones(delta));
      case 6: return renderSetting("retina",density==1);
    }
  }
  if (mode==1 && cursor>=3 && cursor<=5) {
    mode=2;
    bookSizes=bookAlign=bookSpace=embedded=true;
  }
  switch(cursor) {
    case 0: place.size = std::clamp(int(place.size) + delta * 2, 16, 42); break;
    case 1: spacing = std::clamp(spacing + delta * 8, 96, 152); break;
    case 2: margin = std::clamp(margin + delta * 8, 16, 64); break;
    case 3: bookAlign=false; justify = !justify; break;
    case 4: paragraphPct = std::clamp(paragraphPct + delta * 25, 0, 200); break;
    case 5: indent = std::clamp(indent + delta, 0, 3); break;
    case 6: hyphenate = !hyphenate; break;
    case 7: mode = (mode+3+delta)%3; break;
    case 8: bookSizes = !bookSizes; break;
    case 9: bookAlign = !bookAlign; break;
    case 10: bookSpace = !bookSpace; break;
    case 11: embedded = !embedded; break;
    case 12: preserveOpenings = !preserveOpenings; break;
    case 13: widow = std::clamp(widow+delta,1,4); break;
    case 14: focus = !focus; break;
  }
  restyle();
}

void listBooks() {
  library = {{currentFile, book.metadata().title, book.metadata().author}};
  std::vector<fs::path> paths;
  if (!settings.library.empty()) {
    for (const auto& f : fs::directory_iterator(settings.library))
      if (f.is_regular_file() && f.path().extension() == ".epub") paths.push_back(f.path());
  } else {
    paths = {settings.base / "sample.epub", settings.base / "fixture.epub"};
  }
  std::sort(paths.begin(), paths.end());
  Pool meta(256);
  for (const auto& path : paths) {
    if (!fs::exists(path) || fs::equivalent(path, currentFile)) continue;
    meta.arena.reset();
    scratch.arena.reset();
    Source candidate(path);
    Book other;
    if (other.open(candidate, meta.arena, scratch.arena) != BookStatus::Ok) continue;
    auto m = other.metadata();
    library.push_back({path, *m.title ? m.title : path.stem().string(), m.author});
  }
}

// Match a point against the same glyph advances and kerning as rendering.
void wordAt(int x, int y) {
  if (asleep || view != "reader") return;
  scratch.arena.reset();
  Page p{};
  status(pages.readPage(place.page-1, scratch.arena, &p), "word selection");
  for (int i = 0; i < p.runCount; ++i) {
    const auto& run = p.runs[i];
    int top = run.baselineY - fonts.ascent(run.sizePx);
    if (y < top || y >= top + fonts.lineHeight(run.sizePx) || x < run.x) continue;
    int pen = run.x;
    uint32_t previous = 0;
    std::string token;
    bool selected = false;
    for (int j = 0; j < run.len;) {
      const int from = j;
      uint32_t cp = uint8_t(run.text[j++]);
      if (cp >= 192) {
        int tail = cp >= 240 ? 3 : cp >= 224 ? 2 : 1;
        cp &= 0x3f >> tail;
        while (tail-- && j < run.len) cp = (cp << 6) | (run.text[j++] & 63);
      }
      if (previous) pen += fonts.kerning(previous,cp,run.sizePx,run.styleFlags);
      const int end = pen + fonts.advance(cp,run.sizePx,run.styleFlags);
      if (cp >= 128 ? !(cp >= 0x2000 && cp < 0x2070) : std::isalnum(int(cp))) {
        if (cp < 128) token += char(std::tolower(int(cp)));
        else token.append(run.text+from,j-from);
        selected |= x >= pen && x < end;
      } else {
        if (selected) break;
        token.clear();
      }
      pen = end;
      previous = cp;
    }
    if (selected) return panel("dictionary",token);
  }
}

void lookup(std::string query) {
  scratch.arena.reset();
  Page p{};
  status(pages.readPage(place.page-1, scratch.arena, &p), "dictionary");
  words.clear();
  if (!query.empty()) { words.push_back(query); return; }
  for (int i = 0; i < p.runCount; ++i) {
    std::string token;
    for (int j = 0; j <= p.runs[i].len; ++j) {
      unsigned char c = j < p.runs[i].len ? p.runs[i].text[j] : ' ';
      if (std::isalpha(c) || c >= 128) token += char(std::tolower(c));
      else if (!token.empty()) {
        if (std::find(words.begin(), words.end(), token) == words.end() &&
            (lexicon ? !lexicon->find(token,true).empty() : dictionary.count(token)))
          words.push_back(token);
        token.clear();
      }
    }
  }
  if (words.empty()) words.push_back("");
}

void panel(const std::string& name, const std::string& query = "") {
  if (asleep) return;
  if (view == "reader" && name != "reader") {
    const auto elapsed = duration();
    log.pending |= elapsed > 0;
    log.save(now, place, since, elapsed, visitStart, visitPages);
    nextCheckpoint = 0;
  }
  view = name;
  cursor = 0;
  word.clear();
  part = 0;
  if (name == "contents") cursor = sectionIndex();
  if (name == "dictionary") lookup(query);
  if (name == "library") listBooks();
  if (name == "reader") beginVisit();
  draw();
}

void navigate(const std::string& op) {
  const int count = rowCount();
  if (op == "back") return panel("reader");
  if (view == "dictionary" && (op == "up" || op == "down")) {
    part = std::clamp(part + (op == "up" ? -1 : 1), 0, parts-1);
    return draw();
  }
  if (op == "select") {
    if (view=="contents") {
      int section = cursor+1;
      panel("reader");
      return command("section",section);
    }
    if (view == "library" && cursor) {
      requested = library[cursor].path;
      return command("sleep");
    }
    if (view == "sync-info" && settings.syncDriver) sync("manual");
    else return panel("reader");
  } else if ((view=="settings" || view=="rendering") && (op=="left" || op=="right")) {
    return adjust(op=="left" ? -1 : 1);
  } else if (view=="contents" && (op=="left" || op=="right")) {
    cursor = std::clamp(cursor+(op=="left" ? -rows : rows),0,count-1);
  } else {
    part = 0;
    cursor = (cursor + count + (op == "up" || op == "left" ? -1 : 1)) % count;
  }
  draw();
}

void invert(int x, int y, int w, int h) {
  for (int row = y*density; row < (y+h)*density; ++row)
    for (int col = x*density; col < (x+w)*density; ++col)
      if (outputTones() == 2) frame[row * width / 8 + col / 8] ^= (128 >> (col % 8));
      else frame[row * pixelWidth() + col] ^= 255;
}

std::string clipped(std::string text, int px, int limit) {
  int used = 0;
  for (size_t i = 0; i < text.size(); ++i) {
    auto c = static_cast<unsigned char>(text[i]);
    if ((c & 192) == 128) continue;
    used += c < 128 ? fonts.advance(c, px, 0) : px;
    if (used > limit) return text.substr(0, i) + "...";
  }
  return text;
}

void paragraph(const std::string& text, int x, int y, int px, int step, int bottom) {
  std::istringstream in(text);
  std::string line, part;
  while (in >> part) {
    auto next = line.empty() ? part : line + " " + part;
    if (clipped(next, px, width-2*x-8) != next && !line.empty()) {
      label(line, x, y, px);
      y += step;
      if (y > bottom) return;
      line = part;
    } else line = next;
  }
  label(clipped(line, px, width-2*x-8), x, y, px);
}

void drawPanel() {
  using std::to_string;
  label("S H I S H O", 32, 47, 18, StyleBold);
  label("P O C K E T", 419, 47, 17);
  invert(32, 67, 488, 2);
  std::string hint;
  if (view == "library") {
    label("Library", 30, 132, 49, StyleBold);
    label(to_string(library.size()) + " on device", 392, 129, 21);
    int start = cursor / 5 * 5;
    for (int i = start; i < std::min(start+5, int(library.size())); ++i) {
      int y = 164 + 104 * (i-start);
      const auto& b = library[i];
      label(i ? to_string(i+1) : ">", 47, y+55, 22, StyleBold);
      label(clipped(b.title, 27, 387), 94, y+41, 27, StyleBold);
      auto detail = i ? (b.author.empty() ? b.path.filename().string() : b.author) :
          "Open   /   " + sectionTitle();
      if (b.path.filename()=="fixture.epub") detail = "Pagination test   /   120 paragraphs";
      label(clipped(detail, 20, 389), 94, y+72, 20);
      if (cursor == i) invert(32, y, 488, 96);
      else invert(32, y+95, 488, 1);
    }
    hint = "Up / down    Choose      Enter    Open";
  } else if (view=="contents") {
    label("Contents",30,130,44,StyleBold);
    label(to_string(cursor+1)+" / "+to_string(sections.size()),400,128,19);
    int start=cursor/rows*rows;
    for (int i=start; i<std::min(start+rows,rowCount()); ++i) {
      int y=154+64*(i-start), x=52+std::min(3u,sections[i].depth)*16;
      label(clipped(sections[i].title,24,478-x),x,y+40,24,i==sectionIndex()?StyleBold:0);
      if (i==sectionIndex()) label("*",488,y+40,23);
      invert(32,i==cursor?y:y+61,488,i==cursor?62:1);
    }
    hint="Arrows    Browse      Enter    Go to section";
  } else if (view=="settings" || view=="rendering") {
    const bool render = view=="rendering", pub=mode==1;
    auto toggle=[](bool on) { return on ? "On" : "Off"; };
    const char* hints[]={"Default","None","Auto","Light","Native"};
    const char* weights[]={"Normal","+ 1/8 px","+ 1/4 px","+ 3/8 px","+ 1/2 px"};
    const char* inks[]={"Lighter","Normal","Darker","Darkest"};
    using Row = std::pair<std::string,std::string>;
    std::vector<Row> items;
    if (render) {
      items={{"Rasterizer",family.ft?"FreeType":"stb"},
             {"Hinting",family.ft?hints[family.hint]:"FT only"},
             {"Stroke",family.ft?weights[family.stroke]:"FT only"},
             {"Stem darkening",family.ft?toggle(family.darken):"FT only"},
             {"Ink",inks[contrast+1]},{"Tones",to_string(outputTones())},
             {"Preview",density==2?"Retina":"A4"}};
    } else {
      items={{"Text size",to_string(place.size)+" px"},{"Line spacing",to_string(spacing)+"%"},
             {"Side margins",to_string(margin)+" px"},
             {"Alignment",pub || (mode==2 && bookAlign)?"Book":justify?"Justify":"Left"},
             {"Paragraph space",pub?"Book":to_string(paragraphPct)+"%"},
             {"First line",pub || !indent?"Book":to_string(indent)+" em"},
             {"Hyphens (English)",toggle(hyphenate)},{"Style",modeNames[mode]},
             {"Publisher sizes",toggle(bookSizes)},{"Publisher alignment",toggle(bookAlign)},
             {"Publisher margins",toggle(bookSpace)},{"Embedded CSS",toggle(embedded)},
             {"Keep flush openings",toggle(preserveOpenings)},{"Widows / orphans",to_string(widow)},
             {"Focus reading",toggle(focus)}};
    }
    label(render?"Rendering":"Typography",30,128,41,StyleBold);
    if (mode==2 && !render) label(to_string(cursor/rows+1)+" / 2",450,126,19);
    int start=cursor/rows*rows;
    for (int i=start; i<std::min(start+rows,rowCount()); ++i) {
      int y=154+(i-start)*52;
      label(items[i].first,46,y+33,21,StyleBold);
      label("<  "+items[i].second+"  >",334,y+33,18);
      invert(32,i==cursor?y:y+49,488,i==cursor?50:1);
    }
    if (render) {
      label("Aa  Bb  Ff  123     Morning light",34,558,26);
      label("A quiet evening by the river.",34,600,26,StyleItalic);
      label("Chapter one",34,642,26,StyleBold);
      hint="Arrows    Adjust      R    Return to book";
    } else {
      label(mode==2?"CUSTOM    /    15 OPTIONS":"R    RENDERING",32,604,16,StyleBold);
      label(clipped("At nine thirty every evening, the station clock stopped.",place.size,448),32,659,place.size);
      hint="Up / down    Choose      Left / right    Adjust";
    }
  } else if (view == "dictionary") {
    word = words[cursor];
    auto started = Clock::now();
    auto found = dictionary.find(word);
    definition = lexicon ? lexicon->find(word) : found == dictionary.end() ? "" : found->second;
    lookupUs = std::chrono::duration_cast<std::chrono::microseconds>(Clock::now()-started).count();
    if (definition.empty()) definition = "No entry in the local word list.";
    label("Dictionary", 30, 132, 49, StyleBold);
    label("OFFLINE", 413, 124, 18, StyleBold);
    invert(396, 98, 124, 38);
    label("O N   T H I S   P A G E", 32, 213, 17, StyleBold);
    label(word.empty() ? "No matches" : clipped(word, 54, 445), 30, 290, 54, StyleBold);
    std::istringstream input(definition);
    std::string line, token;
    int lines = 0;
    auto emit = [&]() {
      if (lines/6 == part) label(clipped(line, 26, 456), 32, 346 + (lines%6)*35, 26);
      ++lines;
      line.clear();
    };
    while (input >> token) {
      if (!line.empty() && clipped(line+" "+token,26,456) != line+" "+token) emit();
      if (!line.empty()) line += ' ';
      line += token;
    }
    if (!line.empty()) emit();
    parts = std::max(1, (lines+5)/6);
    if (parts > 1) label(to_string(part+1)+" / "+to_string(parts), 428, 211, 20);
    invert(32, 577, 488, 1);
    label("Word " + to_string(cursor+1) + " of " + to_string(words.size()), 32, 626, 23);
    if (words.size() > 1) label(clipped("Next    " + words[(cursor+1)%words.size()] + "   >",22,198), 292, 626, 22);
    hint = parts > 1 ? "Left / right    Words      Up / down    Definition" : "Left / right    Browse words";
  } else {
    label("Sync", 30, 132, 49, StyleBold);
    label(log.blocked() ? "Waiting for time" : log.pending ? "Changes saved locally" : "No pending changes", 51, 214, 30, StyleBold);
    label(settings.syncDriver ? "Test server connected through driver" : "Local preview   /   No server connected", 51, 255, 21);
    invert(32, 163, 488, 128);
    auto row = [&](int y, const std::string& name, const std::string& value) {
      label(name, 32, y, 23);
      label(value, 328, y, 23, StyleBold);
      invert(32, y+24, 488, 1);
    };
    row(355, "Time in this book", to_string(log.seconds/60)+" min "+to_string(log.seconds%60)+" sec");
    row(433, "Page visits", to_string(log.visits));
    row(511, "Clock", log.clockState());
    row(589, "First sleep retry", settings.retryMinutes ? to_string(settings.retryMinutes)+" min" : "Off");
    hint = settings.syncDriver ? "Enter    Sync now" : "Enter    Resume reading";
  }
  invert(32, 695, 488, 2);
  label(hint, 32, 736, 18);
  label("Esc    Back", 431, 736, 17, StyleBold);
}
