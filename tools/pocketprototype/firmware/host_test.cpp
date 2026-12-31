// Compile against the exact same state transitions as the A4 image.
#include "../common/sleep.h"
#include "../../../pocket/reader/reading.h"
#include "a4.h"
#include "bench.h"
#include "pages/tones.h"
#include "pages/text.h"
#include "card/passage.h"
#include "card/book.h"
#include <cassert>
#include <cstring>
#include <type_traits>
#include <initializer_list>

using namespace pocket;

struct TestFont {
  struct Bitmap {
    uint8_t pixels[3] = {255, 128, 0};
    int width = 3, height = 1, xoff = 0, yoff = -1, advance = 11;
  } bitmap;
  int calls = 0, pairs = 0;
  int advance(uint32_t, int, int) { return 10; }
  int kerning(uint32_t a, uint32_t b, int, int) {
    ++pairs;
    return a == 'A' && b == 'B' ? -2 : 0;
  }
  const Bitmap* rasterize(uint32_t cp, int) {
    ++calls;
    return cp == '?' ? nullptr : &bitmap;
  }
};

void testText() {
  uint16_t marked[] = {'A', '*', 'A', 'B', '*', 'B'};
  uint16_t styled[6]{};
  assert(text::emphasis(marked, 6, styled) == 4);
  assert(styled[0] == 'A' && styled[1] == ('A' | 0x8000) && styled[2] == ('B' | 0x8000) && styled[3] == 'B');
  assert(text::emphasis(marked, 4, styled) == -1);
  TestFont normal, italic;
  text::Family<TestFont> family{normal, &italic};
  text::Cache mixed{};
  text::Line run{};
  assert(mixed.wrap(family, styled, 4, 0, 504, run) == 4);
  assert(normal.calls == 2 && italic.calls == 2);
  assert(normal.pairs == 0 && italic.pairs == 1);
  for (unsigned old : {0u, 1u, 3u}) {
    for (unsigned next : {0u, 1u, 3u}) {
      auto col = [](unsigned shade) {
        return text::Column{unsigned(shade == 0), unsigned(shade == 1)};
      };
      const auto bits = text::transition(col(old), col(next));
      assert(bits.high * 2 + bits.low == grayTransition(old, next));
    }
  }
  const uint16_t sample[] = {'A','A',' ','B','B','\n','A','A','A','B'};
  TestFont font;
  text::Cache cache{};
  text::Line line{};
  assert(cache.wrap(font, sample, 10, 0, 40, line) == 3 && line.end == 2);
  assert(cache.wrap(font, sample, 10, 3, 40, line) == 6 && line.end == 5);
  assert(cache.wrap(font, sample, 10, 6, 30, line) == 9 && line.end == 9);
  assert(cache.wrap(font, sample, 10, 9, 30, line) == 10 && line.end == 10);
  assert(font.calls == 3);
  const uint16_t pair[] = {'A', 'B'};
  text::Line together{};
  assert(cache.wrap(font, pair, 2, 0, 18, together) == 2 && together.end == 2);
  int measured = font.pairs;
  assert(cache.wrap(font, pair, 2, 0, 18, together) == 2 && font.pairs == measured);
  text::Column joined[552]{};
  cache.draw(pair, together, joined);
  assert(joined[32].black == (1u << 8));
  assert(cache.get(font, '?') == nullptr);
  text::Column row[552]{};
  cache.draw(sample, line, row);
  assert(row[24].black == (1u << 8) && row[25].gray == (1u << 8));
  assert(row[26].black == 0 && row[26].gray == 0);
  text::Page blank{}, page{};
  page.lines[0] = line;
  uint8_t plane[52992];
  // Compare the direct gray transfer to the known upright monochrome
  // path. Uc8279cA4Driver::writeFrame sends SDK rows bottom first.
  uint8_t mono[52992]{};
  std::memset(mono,0xff,sizeof mono);
  inkPixel(mono,24,55);
  auto upright = [&]() {
    for (int row = 0; row < 552; ++row)
      for (int col = 0; col < 96; ++col)
        assert(plane[row*96+col] == uint8_t(~mono[(551-row)*96+col]));
  };
  const int left = 24 * 96 + 6;
  cache.encode(sample, blank, page, plane, true);
  upright();
  text::Cache empty{};
  empty.encode(sample,page,blank,plane,true,sample,&cache);
  assert(plane[left] == 1 && plane[left+96] == 1);
  cache.encode(sample, blank, page, plane, true);
  assert(plane[left] == 1 && plane[left + 96] == 0);
  cache.encode(sample, blank, page, plane, false);
  assert(plane[left] == 0 && plane[left + 96] == 1);
  for (bool high : {true, false}) {
    cache.encode(sample, page, blank, plane, high);
    assert(plane[left] == 1 && plane[left + 96] == 1);
  }
}

void testPassage() {
  const char html[] = "<head>skip</head><p class='a'> A  <em>B</em> C’s </p><p>D</p>";
  uint16_t text[12]{};
  assert(card::paragraphs(html, sizeof html - 1, text, 12) == 9);
  assert(text[0] == 'A' && text[1] == ' ' && text[2] == ('B' | 0x8000) && text[3] == ' ');
  assert(text[5] == 0x2019 && text[7] == '\n' && text[8] == 'D');
  assert(card::paragraphs(html, sizeof html - 1, text, 5) == -1);
  assert(card::paragraphs("<p>abc<", 7, text, 12) == -1);
  assert(card::paragraphs("<p>abc</p>", 10, text, 12) == 3);

  // Minimal one-member ZIP directory. Exercise both local and central bounds.
  uint8_t zip[103]{};
  std::memcpy(zip, "PK\003\004", 4);
  zip[26] = 1;
  zip[30] = 'x';
  std::memcpy(zip + 31, "abc", 3);
  auto* entry = zip + 34;
  std::memcpy(entry, "PK\001\002", 4);
  entry[20] = entry[24] = 3;
  entry[28] = 1;
  entry[16] = 0xc2; entry[17] = 0x41; entry[18] = 0x24; entry[19] = 0x35;
  entry[46] = 'x';
  auto* end = entry + 47;
  std::memcpy(end, "PK\005\006", 4);
  end[8] = end[10] = 1;
  end[12] = 47;
  end[16] = 34;
  struct Source {
    const uint8_t* data;
    int bytes = 0;
    bool inflate(char*, unsigned, const uint8_t*, unsigned) { return false; }
    uint32_t crc(const char* data, unsigned) { return !memcmp(data,"abc",3) ? 0x352441c2 : 0; }
    bool read(unsigned at, void* out, unsigned n) {
      assert(at <= 103 && n <= 103 - at);
      bytes += n;
      std::memcpy(out, data + at, n);
      return true;
    }
  } source{zip};
  card::Archive archive;
  assert(archive.open(source, sizeof zip));
  assert(source.bytes == 69);
  char result[4]{};
  assert(archive.extract(source,"x",result,sizeof result) && !strcmp(result,"abc"));
  zip[33] = 'd';
  assert(!archive.extract(source,"x",result,sizeof result));
  zip[33] = 'c';
  assert(!archive.extract(source,"y",result,sizeof result));
  for (unsigned n = 0; n < sizeof zip; ++n) assert(!archive.open(source,n));
  assert(archive.open(source,sizeof zip));
  zip[26] = 255;
  assert(!archive.extract(source,"x",result,sizeof result));
  zip[26] = 1;
  entry[23] = 255;
  assert(archive.open(source,sizeof zip));
  assert(!archive.extract(source,"x",result,sizeof result));
}

void testBook() {
  using namespace card;
  Index idx{};
  const char* container = "<c:rootfile full-path='OPS/content.opf'/>";
  assert(idx.container(container) && !strcmp(idx.opf, "OPS/content.opf"));
  const char* opf = "<!-- <itemref idref='bad'/> --><manifest>"
    "<item id='toc' href='nav/toc.ncx'/><item id='a' href='first.xhtml'/>"
    "<item id='b' href='last.xhtml'/><item id='c' href='body.xhtml'/></manifest>"
    "<spine toc = 'toc'><itemref idref='a'/><itemref idref='c'/><itemref idref='b'/></spine>";
  assert(idx.package(opf) && !strcmp(idx.ncx, "OPS/nav/toc.ncx"));
  assert(idx.count == 3 && !strcmp(idx.path(1), "OPS/body.xhtml"));
  assert(idx.contents("<content src='../first.xhtml'/><content src='../first.xhtml#id'/>"
                      "<content src='../last.xhtml'/>"));
  assert(idx.groups == 2 && idx.start[0] == 0 && idx.start[1] == 2 && idx.start[2] == 3);
  Index invalid{};
  assert(!invalid.container("<rootfile full-path='../outside'/>"));
  assert(!invalid.package("<spine><itemref idref='missing'/></spine>"));
  char path[256]{};
  assert(!resolve(path, "a/b", "../../x"));
  assert(!resolve(path, "a/b", "http://bad"));
  assert(resolve(path, "a/b", "./x%20y#anchor") && !strcmp(path,"a/x y"));
  uint16_t text[20]{};
  const char* markup = "<h1>First</h1><p>A&amp;<em>B</em><br/>C</p>";
  assert(blocks(markup, text, 20) == 11);
  assert(text[5] == '\n' && text[7] == '&' && text[8] == (0x8000 | 'B') && text[9] == '\n');
  assert(blocks("<p>&unknown;</p>", text, 20) < 0);
  assert(blocks("<img src='x'/>", text, 20) == 7);
  assert(blocks(markup, text, 9) < 0);
}

void testOrigins() {
  using namespace card;
  Origins map{};
  uint16_t text[90]{};
  const char* body = "<html><head>omit</head><body>  <p>A   B&amp;<em>é</em></p> <p>C</p></body></html>";
  assert(blocks(body,text,90,&map,5,0)==7);
  assert((map.at(0)==Origin{5,2}));
  assert((map.at(2)==Origin{5,6}));
  assert((map.at(3)==Origin{5,7}));
  assert((map.at(4)==Origin{5,8}));
  assert((map.at(6)==Origin{5,10}));
  assert(map.locate({5,6})==2 && map.locate({5,4})==0);
  assert(map.locate({6,1})<0);
  assert(blocks("<body><p>X</p></body>",text+8,82,&map,6,8)==1);
  assert((map.at(8)==Origin{6,0}));
  assert(map.locate({6,0})==8 && map.locate({6,2})<0);
  assert(map.locate({5,10})==6);
  assert(map.count<=4);
  assert(blocks("<body> \n<div><img src='test'/></div></body>",text,90,&map,7,10)==7);
  assert((map.at(10)==Origin{7,2,1}));
  assert(map.locate({7,2,1})==10 && map.locate({7,2})<0);
  assert(map.locate({7,2,2})<0);
  uint8_t packet[20] = {0x78,0x56,0x34,0x12,12,0,0,0,0xf1,6,0,0,4,0,0,0,1,0,0,0};
  Origin remote;
  assert(decodeTarget(packet,0x12345678,4,remote) && (remote == Origin{12,1777}));
  assert(!decodeTarget(packet,0x12345679,4,remote));
  assert(!decodeTarget(packet,0x12345678,3,remote));
  packet[16] = 9;
  assert(!decodeTarget(packet,0x12345678,4,remote));
}

void testSeek() {
  using namespace card;
  Window w{};
  TestFont font;
  text::Cache cache{};
  Index idx{};
  idx.groups = 2;
  idx.start[1] = 2;
  idx.start[2] = idx.count = 3;
  auto load = [](int g, uint16_t* text, int, Origins& map) {
    for (int i = 0; i < 1300; ++i) {
      text[i] = 'A';
      assert(map.append(i,g ? Origin{2,i} : i < 20 ? Origin{0,i} : Origin{1,i-20}));
    }
    return 1300;
  };
  assert(w.seek({1,1110},idx,load,cache,font));
  assert(w.page == 1 && (w.anchor == Origin{1,1110}));
  assert(!w.seek({2,1400},idx,load,cache,font));
  assert(w.page == 1 && w.current().group == 0 && (w.anchor == Origin{1,1110}));
  assert(w.turn(-1,2,load,cache,font) && (w.anchor == Origin{0,0}));
  assert(w.turn(1,2,load,cache,font) && (w.anchor == Origin{1,1080}));
  assert(w.seek({1,1079},idx,load,cache,font) && w.page == 0);
  assert(w.seek({2,0},idx,load,cache,font) && w.current().group == 1);
  assert(!w.seek({3,0},idx,load,cache,font));
  assert(!w.seek({1,-1},idx,load,cache,font));
}

void testTurns() {
  card::Window w{};
  TestFont font;
  text::Cache cache{};
  int loads = 0;
  auto load = [&](int group, uint16_t* text, int, card::Origins&) {
    ++loads;
    if (group == 2) return -1;
    const int n = group ? 4 : 1120;
    for (int i = 0; i < n; ++i) text[i] = group ? 'B' : 'A';
    return n;
  };
  assert(w.jump(0,3,load,cache,font));
  assert(!w.turn(-1,3,load,cache,font) && loads == 1);
  assert(w.turn(1,3,load,cache,font) && w.page == 1 && loads == 1);
  assert(w.turn(1,3,load,cache,font) && w.current().group == 1 && w.page == 0);
  assert(w.turn(-1,3,load,cache,font) && w.current().group == 0 && w.page == 1 && loads == 2);
  assert(w.turn(1,3,load,cache,font) && loads == 2);
  assert(!w.turn(1,2,load,cache,font) && loads == 2);
  assert(!w.turn(1,3,load,cache,font) && w.current().group == 1 && w.page == 0);
  assert(w.turn(-1,3,load,cache,font) && w.page == 1 && loads == 4);
  // A two-group book still has the last group cached after a jump home.
  // Force the fault trial through the loader even in this case.
  int failures = 0;
  auto fail = [&](int, uint16_t*, int, card::Origins&) { ++failures; return -1; };
  w.discardNeighbor();
  assert(!w.turn(1,2,fail,cache,font) && failures == 1);
  assert(w.current().group == 0 && w.page == 1);
  assert(w.turn(1,2,load,cache,font) && loads == 5);
}

int main() {
  testSeek();
  testOrigins();
  testTurns();
  testBook();
  testPassage();
  testText();
  // A row is the previous shade, a column the new shade, darkest first.
  // Hold, gray, black and clear are 0..3. The extra bit requests lightening.
  constexpr int codes[4][4] = {{2,1,5,3}, {2,0,4,3}, {2,1,0,3}, {2,1,5,0}};
  for (int old = 0; old < 4; ++old)
    for (int next = 0; next < 4; ++next)
      assert(grayTransition(old, next) == codes[old][next]);
  for (int v = 0; v < 256; ++v) {
    int q = graySample(v);
    int three = (2 * v + 127) / 255;
    assert((q & 3) == (three == 2 ? 3 : three));
    assert((q >> 2) == (3 * v + 127) / 255);
  }
  uint8_t frame[52992];
  memset(frame, 0xff, sizeof frame);
  inkPixel(frame, 0, 0);
  inkPixel(frame, 551, 767);
  assert(frame[551*96] == 0x7f && frame[95] == 0xfe);
  assert(frame[0] == 0xff && frame[52991] == 0xff);

  SideButton button;
  int clicks = 0;
  // Two distinct presses during one 800 ms refresh, plus bounce and a hold.
  for (int ms = 0; ms < 800; ms += 10) {
    bool down = ms == 20 || (ms >= 50 && ms < 100) || ms >= 210;
    if (button.sample(down)) ++clicks;
  }
  assert(clicks == 2);
  // Two quick advances after the first page has started painting.
  PageTarget burst{1, 5};
  assert(burst.turn(1) && burst.turn(1) && burst.page == 3);
  assert(burst.turn(1) && !burst.turn(1) && burst.page == 4);
  assert(burst.turn(-1) && burst.page == 3);
  PageTarget start{0, 5};
  assert(!start.turn(-1) && start.turn(1) && start.page == 1);
  assert(start.turn(-1) && start.page == 0);

  Reading session;
  session.begin(100, 3, 90, false);
  assert(session.elapsed(102, 3, 90) == 0);
  assert(session.elapsed(103, 3, 90) == 3);
  assert(session.elapsed(301, 3, 90) == 90);
  assert(session.nextCheckpoint == 115);
  session.shift(500);
  assert(session.since == 600 && session.nextCheckpoint == 615);
  Turner remote;
  assert(remote.report(7, 78) == 1);
  assert(remote.report(7, 78) == 0);
  assert(remote.report(7, 0) == 0);
  assert(remote.report(7, 75) == -1);
  static_assert(std::is_trivially_copyable_v<Trial>);
  static_assert(sizeof(Trial) < 128);
  // Two real failed associations, then a lost acknowledgment and a retry.
  Bench bench{};
  Trial pending{};
  assert(bench.start(pending, 123));
  assert(!bench.start(pending, 456));
  for (int i = 0; i < 4; ++i) {
    assert(bench.step(pending) == (i < 2 ? Step::offline : i == 2 ? Step::busy : Step::ack));
    assert(bench.record(pending, i ? 10000 << (i-1) : 0, i < 2 ? -1 : i == 2 ? 503 : 204));
    pending.sent(i == 3);
    assert(pending.dueIn() == (i < 3 ? 10 << i : 0));
  }
  assert(bench.step(pending) == Step::stop && !pending.pending);
  assert(!bench.record(pending, 0, 204));
  assert(bench.start(pending, 456));
  assert(!bench.record(pending, 0, 0)); // Setup failure is not a failed association.
  pending.id = 789;
  assert(bench.step(pending) == Step::stop);
  Trial t{};
  assert(!t.dueIn());
  assert(!t.start(123, 0));
  assert(t.start(123, 15));
  assert(t.allowed({0, 80}));
  t.sent(false);
  assert(t.pending && t.attempts == 1 && t.dueIn() == 15);
  Trial reboot{};
  std::memcpy(&reboot, &t, sizeof t);
  assert(reboot.id == 123 && reboot.dueIn() == 15);
  reboot.sent(false);
  assert(reboot.dueIn() == 30);
  reboot.sent(false);
  assert(reboot.dueIn() == 60);
  reboot.sent(true);
  assert(!reboot.pending && !reboot.dueIn() && !reboot.allowed({0, 90}));
  assert(!t.allowed({0, 10}) && !t.allowed({0, -1}));
  t.pause();
  assert(t.pending && !t.dueIn());
  assert(!t.start(124, 30)); // Cannot overwrite an unacknowledged visit.
  assert(t.allowed({0, 80}));
  t.sent(true);
  assert(t.start(124, 3600));
  for (int i = 0; i < 4; ++i) {
    t.sent(false);
    assert(t.dueIn() == (i ? 7200 : 3600));
  }
  t.sent(false);
  assert(t.pending && t.dueIn() == 0);
  const unsigned char sample[4] = {0x32, 0x00, 65, 128};
  auto reading = gauge(sample, 0);
  assert(reading.mv == 3904 && reading.percent == 66);
  assert(gauge(sample, 0xc0).percent == -1);
  const unsigned char invalid[4] = {0x32, 0, 101, 0};
  assert(gauge(invalid, 0).percent == -1);
  assert(legacyVoltage(2450).mv == 3820);
  assert(legacyVoltage(0).mv == 0);
  assert(legacyVoltage(3200).mv == 0);
  assert(!hasCharge({3700, -1}));
  assert(hasCharge({3820, -1}));
  assert(!hasCharge({4100, 10}));
  assert(!hasCharge({0, -1}));
  assert(!validTarget("010.2.3.4", 80));
  assert(!validTarget("10.00.1.2", 80));
  assert(validTarget("192.168.1.1", 51000));
  assert(validTarget("172.31.2.2", 8000));
  assert(!validTarget("172.32.0.1", 8000));
  assert(!validTarget("10.0.2.3/secret", 80));
  assert(!validTarget("10.0.0.3", 65536));
}
