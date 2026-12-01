// Writes the CFIs the web reader's foliate makes for places in the fixture
// book, so the Go tests expect foliate's own output rather than hand-written
// values. It runs foliate's epubcfi.js on the fixture parsed as XHTML, as the
// browser parses it: places in text, and places at an image, which foliate
// writes for a page that starts with one. From the repository root, after
// TestWriteFixture, for the handoff fixture or the one named after the
// directory:
//
//	node pkg/reflowable/testdata/foliate-cfis.mjs tmp/fixture > pkg/reflowable/testdata/handoff-cfis.json
//	node pkg/reflowable/testdata/foliate-cfis.mjs tmp/fixture prefixed > pkg/reflowable/testdata/prefixed-cfis.json
import { execFileSync } from "node:child_process";
import { join } from "node:path";
import process from "node:process";

import { JSDOM } from "jsdom";

const dom = new JSDOM("");
globalThis.NodeFilter = dom.window.NodeFilter;
const CFI = await import("../../../app/libraries/foliate/epubcfi.js");

const [fixtureDir, fixture = "handoff"] = process.argv.slice(2);
// The elements drawn with no text of their own, as replacedElements in
// tree.go lists them: foliate's paginator's (REPLACED in paginator.js),
// which it goes to when a place is at or leads with one, and hr.
const REPLACED = "img, svg, video, canvas, object, embed, iframe, image, hr";
// Elements by local name, whatever their prefix, as foliate finds them.
const byName = (node, localName) => [
  ...node.getElementsByTagNameNS("*", localName),
];
const parse = (text) =>
  new dom.window.DOMParser().parseFromString(text, "application/xhtml+xml");
const entry = (archive, name) =>
  execFileSync("unzip", ["-p", archive, name], { encoding: "utf8" });

// The first thing foliate draws in el: an element in REPLACED, or text that
// isn't only whitespace. A rule counts only as el itself, as contentStart
// passes over one.
const firstDrawn = (doc, el) => {
  const walker = doc.createTreeWalker(
    el,
    dom.window.NodeFilter.SHOW_ELEMENT | dom.window.NodeFilter.SHOW_TEXT | 8,
  );
  for (let node = walker.currentNode; node; node = walker.nextNode()) {
    if (
      node.nodeType === 1
        ? node.matches(REPLACED) && (node.localName !== "hr" || node === el)
        : node.nodeValue.trim()
    )
      return node;
  }
  return null;
};

// The places at each element in REPLACED: its offset, and which of those at
// that offset it is, from 1. A page that starts with one, foliate begins at
// the outermost element wholly on the page, which may be one that leads with
// it, so every such element is a CFI foliate writes for it.
const elementPlaces = (doc, body, spineCFI, spine) => {
  const places = [];
  const walker = doc.createTreeWalker(
    body,
    dom.window.NodeFilter.SHOW_ELEMENT | dom.window.NodeFilter.SHOW_TEXT | 8,
  );
  let offset = 0;
  let last = { offset: -1, count: 0 };
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (node.nodeType !== 1) {
      offset += Array.from(node.nodeValue).length;
      continue;
    }
    if (!node.matches(REPLACED) || node.parentElement.closest(REPLACED))
      continue;
    last =
      last.offset === offset
        ? { offset, count: last.count + 1 }
        : { offset, count: 1 };
    for (
      let el = node;
      el !== body && firstDrawn(doc, el) === node;
      el = el.parentElement
    ) {
      const range = doc.createRange();
      range.setStart(el, 0);
      range.collapse(true);
      const cfi = CFI.joinIndir(spineCFI, CFI.fromRange(range));
      places.push({ spine, offset, element: last.count, cfi });
    }
  }
  return places;
};

const out = {};
for (const [variant, file] of [
  ["epub", `${fixture}.epub`],
  ["kepub", `${fixture}.kepub.epub`],
]) {
  const archive = join(fixtureDir, file);
  const opfPath = "OEBPS/content.opf";
  const opf = parse(entry(archive, opfPath));
  const itemrefs = byName(opf, "itemref");
  const spineCFIs = CFI.fromElements(itemrefs);
  const manifest = new Map(
    byName(opf, "item").map((item) => [
      item.getAttribute("id"),
      item.getAttribute("href"),
    ]),
  );
  const places = [];
  itemrefs.forEach((itemref, spine) => {
    const href = manifest.get(itemref.getAttribute("idref"));
    const doc = parse(entry(archive, "OEBPS/" + href));
    const body = byName(doc, "body")[0];
    // Every text node in the body in order, with where it starts in the
    // body's text, counted in code points as the Go side counts.
    const walker = doc.createTreeWalker(
      body,
      dom.window.NodeFilter.SHOW_TEXT | 8,
    );
    let offset = 0;
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (node.nodeType !== 3 && node.nodeType !== 4) continue;
      const points = Array.from(node.nodeValue);
      for (let i = 0; i < points.length; i++) {
        // Every few characters, and fewer in the handoff's long chapter two.
        const long = fixture === "handoff" && href === "text/two.xhtml";
        if (i % (long ? 40 : 5) !== 0) continue;
        const range = doc.createRange();
        const units = points.slice(0, i).join("").length;
        range.setStart(node, units);
        range.collapse(true);
        const cfi = CFI.joinIndir(spineCFIs[spine], CFI.fromRange(range));
        places.push({ spine, offset: offset + i, cfi });
      }
      offset += points.length;
    }
    places.push(...elementPlaces(doc, body, spineCFIs[spine], spine));
  });
  out[variant] = places;
}
const lines = Object.entries(out).map(
  ([variant, places]) =>
    `  ${JSON.stringify(variant)}: [\n` +
    places.map((place) => "    " + JSON.stringify(place)).join(",\n") +
    "\n  ]",
);
process.stdout.write("{\n" + lines.join(",\n") + "\n}\n");
