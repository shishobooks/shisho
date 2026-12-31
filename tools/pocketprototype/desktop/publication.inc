// A journal position always refers to a spine file and text offset. A visible
// section can span many files or start at a fragment halfway through one.
struct Section {
  unsigned spine;
  std::string title, fragment;
  unsigned depth;
};
std::vector<Section> sections;

void contents() {
  std::map<std::string,unsigned> spine;
  for (unsigned i=0; i<book.spineCount(); ++i) spine.emplace(book.spineItem(i)->href,i+1);
  for (size_t i=0; i<book.tocCount(); ++i) {
    const auto* e = book.tocEntry(i);
    auto it = spine.find(e->href);
    if (it == spine.end() || !*e->title) continue;
    sections.push_back({it->second,e->title,e->fragment ? e->fragment : "",e->depth});
  }
  if (sections.empty()) {
    for (unsigned i=1; i<=book.spineCount(); ++i)
      sections.push_back({i,"Section "+std::to_string(i),"",0});
  } else {
    std::stable_sort(sections.begin(),sections.end(),[](const Section& a,const Section& b) {
      return a.spine < b.spine;
    });
    if (sections.front().spine > 1 || !sections.front().fragment.empty())
      sections.insert(sections.begin(),{1,"Beginning","",0});
  }
}

uint32_t sectionOffset(const Section& s) const {
  uint32_t offset = 0;
  if (!s.fragment.empty()) pages.charForAnchor(ZipCatalog::hashPath(s.fragment.c_str()),&offset);
  return std::min(offset,pages.totalChars());
}
int sectionIndex() const {
  int result = 0;
  for (int i=0; i<int(sections.size()); ++i) {
    const auto& s = sections[i];
    if (s.spine > place.chapter) break;
    if (s.spine < place.chapter || sectionOffset(s) <= place.anchor) result = i;
  }
  return result;
}
const std::string& sectionTitle() const { return sections[sectionIndex()].title; }

// Inspect only the chapter head. A manifest may contain mutually conflicting
// stylesheets intended for different pages. Only load linked ZIP entries.
struct Links : XmlHandler {
  std::vector<std::string> paths;
  void onStartElement(const char* name,const char** attributes) override {
    const char* colon = std::strrchr(name,':');
    if (colon) name = colon+1;
    if (!std::strcmp(name,"body")) stopParse = true;
    if (std::strcmp(name,"link") || paths.size()>=16) return;
    const char* href = nullptr;
    bool css = false;
    for (auto a=attributes; *a; a+=2) {
      if (!std::strcmp(a[0],"href")) href = a[1];
      if (!std::strcmp(a[0],"rel") && !std::strcmp(a[1],"stylesheet")) css = true;
    }
    if (css && href && !std::strchr(href,':') && std::strlen(href)<1024) paths.emplace_back(href);
  }
};

int mode = 0, widow = 2;
bool bookSizes = false, bookAlign = false, bookSpace = true, embedded = true, focus = false;
bool preserveOpenings = true;
int rules = 0, skipped = 0;
static constexpr const char* modeNames[] = {"Reader","Publisher","Custom"};

void configureStyles(LayoutParams& p,const ZipEntry& entry,const char* href,
                     CssStylesheet& sheet,std::vector<CssRule>& selected) {
  const bool publisher = mode == 1, custom = mode == 2;
  const bool keepSizes = publisher || (custom && bookSizes);
  const bool keepAlignment = publisher || (custom && bookAlign);
  const bool keepSpace = !custom || bookSpace;
  p.embeddedStyles = !custom || embedded;
  p.focusReading = custom && focus;
  p.widowLines = p.orphanLines = custom ? widow : 2;
  if (publisher) {
    p.defaultAlign = TextAlign::Left;
    p.paragraphSpacingPct = 100;
  }
  Links links;
  scratch.arena.reset();
  XmlSax::parseEntry(epub,entry,scratch.arena,links,true);
  const int em = publisher ? 0 : indent;
  rules = skipped = 0;
  if (links.paths.empty() && !em) return;
  scratch.arena.reset();
  CssStylesheetBuilder builder;
  check(builder.begin(scratch.arena),"Cannot allocate paragraph styles");
  char base[1024];
  if (dirName(href,base,sizeof(base))) {
    for (const auto& path : links.paths) {
      const auto mark = scratch.arena.mark();
      const char* fragment = nullptr;
      auto* resolved = resolveHref(scratch.arena,base,path.c_str(),&fragment);
      auto* item = resolved ? book.zip().find(resolved) : nullptr;
      if (!item || builder.addSheet(epub,*item,scratch.arena)!=BookStatus::Ok) ++skipped;
      scratch.arena.release(mark);
    }
  }
  skipped += builder.skippedSheets();
  rules = builder.finish().ruleCount;
  if (em) {
    const auto css = "p {text-indent: "+std::to_string(em)+"em}";
    builder.addText(css.data(),css.size());
  }
  sheet = builder.finish();
  if (!sheet.ruleCount) return;
  // The builder lives in scratch, which layout reuses. Keep only the parsed
  // rules through this layout call. Inline declarations still have priority.
  selected.assign(sheet.rules,sheet.rules+sheet.ruleCount);
  for (auto& rule : selected) {
    auto& d = rule.decl;
    // Reader retains headings and small print while normalizing body sizes.
    if (!keepSizes && (custom || (d.sizePct>=80 && d.sizePct<=115))) d.sizePct = 0;
    if (!keepAlignment && (d.align==TextAlign::Justify || d.align==TextAlign::Left ||
                            d.align==TextAlign::Right)) d.align = TextAlign::Inherit;
    if (!keepSpace) d.marginTopPct = d.marginBottomPct = d.marginLeftPct = -1;
    if (em && (d.textIndentPct>0 || (d.textIndentPct==0 && custom && !preserveOpenings)))
      d.textIndentPct = em*100;
  }
  sheet.rules = selected.data();
  p.stylesheet = &sheet;
}
