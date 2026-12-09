import { describe, expect, it } from "vitest";

import {
  documentHrefs,
  readAhead,
  stylesheetHrefs,
} from "../../mobile/ios/Shisho/Reader/ReaderWeb/readahead.js";

// foliate's loader loads what a chapter names one after another, waiting
// for each (Loader.loadReplaced in epub.js), so the Shisho app's reader
// reads a chapter's photos ahead, a few at a time, as the web reader
// fetches them ahead (rangeEpub.ts).

// Reads that finish when the test says, counting each.
const reads = () => {
  const asked: string[] = [];
  const held = new Map<string, (value: string) => void>();
  const failing = new Set<string>();
  const read = (name: string) => {
    asked.push(name);
    return new Promise<string>((resolve, reject) => {
      if (failing.has(name)) reject(new Error(`no ${name}`));
      else held.set(name, resolve);
    });
  };
  const finish = async (name: string) => {
    held.get(name)!(`data of ${name}`);
    held.delete(name);
    await new Promise((r) => setTimeout(r, 0));
  };
  return { asked, read, finish, failing };
};

describe("readAhead", () => {
  it("reads a chapter's resources a few at a time, in order", async () => {
    const io = reads();
    const ahead = readAhead(io.read, 2);
    ahead.start(["a", "b", "c", "d"]);
    expect(io.asked).toEqual(["a", "b"]);
    await io.finish("a");
    expect(io.asked).toEqual(["a", "b", "c"]);
  });

  it("hands foliate the read already made", async () => {
    const io = reads();
    const ahead = readAhead(io.read, 2);
    ahead.start(["a", "b"]);
    const a = ahead.take("a");
    await io.finish("a");
    expect(await a).toBe("data of a");
    expect(io.asked).toEqual(["a", "b"]);
  });

  it("reads what foliate asks for first at once, and only once", async () => {
    const io = reads();
    const ahead = readAhead(io.read, 1);
    ahead.start(["a", "b", "c"]);
    const c = ahead.take("c");
    expect(io.asked).toEqual(["a", "c"]);
    await io.finish("a");
    await io.finish("c");
    expect(await c).toBe("data of c");
    expect(io.asked).toEqual(["a", "c", "b"]);
  });

  it("lets an earlier chapter's unasked reads go", async () => {
    const io = reads();
    const ahead = readAhead(io.read, 1);
    ahead.start(["a", "b"]);
    ahead.start(["x"]);
    await io.finish("a");
    expect(io.asked).toEqual(["a", "x"]);
    ahead.take("a");
    expect(io.asked).toEqual(["a", "x", "a"]);
  });

  it("adds what a chapter's stylesheet names, keeping the chapter's reads", async () => {
    const io = reads();
    const ahead = readAhead(io.read, 1);
    ahead.start(["a", "b"]);
    ahead.add(["b", "font"]);
    await io.finish("a");
    await io.finish("b");
    expect(io.asked).toEqual(["a", "b", "font"]);
    expect(await ahead.take("a")).toBe("data of a");
    expect(io.asked).toEqual(["a", "b", "font"]);
  });

  it("reads again what failed ahead", async () => {
    const io = reads();
    io.failing.add("a");
    const ahead = readAhead(io.read, 2);
    ahead.start(["a"]);
    await new Promise((r) => setTimeout(r, 0));
    io.failing.delete("a");
    const a = ahead.take("a");
    await new Promise((r) => setTimeout(r, 0));
    await io.finish("a");
    expect(await a).toBe("data of a");
    expect(io.asked).toEqual(["a", "a"]);
  });
});

describe("documentHrefs", () => {
  it("finds what foliate's loader loads with a chapter, resolved as it resolves them", () => {
    const text = `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:xlink="http://www.w3.org/1999/xlink">
<head><link rel="stylesheet" href="../css/book.css"/></head>
<body>
  <img src="../images/one%20photo.jpg"/>
  <img srcset="../images/small.jpg 1x, ../images/large.jpg 2x"/>
  <svg><image xlink:href="../images/drawing.png"/></svg>
  <p style="background: url('../images/paper.png')">text</p>
  <a href="c02.xhtml#recipe">a link</a>
  <img src="https://example.com/far.jpg"/>
</body>
</html>`;
    expect(documentHrefs(text, "OEBPS/xhtml/c01.xhtml")).toEqual([
      "OEBPS/css/book.css",
      "OEBPS/images/one photo.jpg",
      "OEBPS/images/drawing.png",
      "OEBPS/images/small.jpg",
      "OEBPS/images/large.jpg",
      "OEBPS/images/paper.png",
    ]);
  });

  it("reads a chapter that isn't valid XHTML as HTML", () => {
    expect(
      documentHrefs("<p><img src=photo.jpg><br></p>", "OEBPS/c01.html"),
    ).toEqual(["OEBPS/photo.jpg"]);
  });
});

describe("stylesheetHrefs", () => {
  it("finds a stylesheet's url()s", () => {
    expect(
      stylesheetHrefs(
        `@font-face { src: url("../fonts/Serif.otf"); } p { background: url(paper.png) }`,
        "OEBPS/css/book.css",
      ),
    ).toEqual(["OEBPS/fonts/Serif.otf", "OEBPS/css/paper.png"]);
  });
});
