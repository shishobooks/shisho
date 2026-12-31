// Exercise Shisho's Foliate implementation on each generated CFI.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import process from "node:process";

import { JSDOM } from "jsdom";

const dir = process.argv[2];
const chapter = readFileSync(join(dir, "chapter.xhtml"), "utf8");
const { window } = new JSDOM(chapter, { contentType: "application/xhtml+xml" });
globalThis.NodeFilter = window.NodeFilter;
const CFI = await import("../../app/libraries/foliate/epubcfi.js");
const doc = window.document;
const starts = new Map();
const walker = doc.createTreeWalker(doc.body, window.NodeFilter.SHOW_TEXT);
let pos = 0;
for (let n = walker.nextNode(); n; n = walker.nextNode()) {
  starts.set(n, pos);
  pos += Array.from(n.data).length;
}
const places = readFileSync(join(dir, "places.tsv"), "utf8").trim().split("\n");
for (const line of places) {
  const [offset, cfi] = line.split("\t");
  const parts = CFI.parse(cfi).slice(1);
  const range = CFI.toRange(doc, parts);
  const node = range.startContainer;
  const actual =
    starts.get(node) + Array.from(node.data.slice(0, range.startOffset)).length;
  if (
    actual !== Number(offset) ||
    CFI.compare(CFI.fromRange(range), parts) !== 0
  ) {
    throw new Error(`Expected ${offset}, got ${actual} from ${cfi}`);
  }
}
process.stdout.write(
  `Foliate resolved and regenerated ${places.length} chapter locations.\n`,
);
