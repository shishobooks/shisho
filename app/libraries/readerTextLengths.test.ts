import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import {
  measureByText as appMeasureByText,
  textLength,
} from "../../mobile/ios/Shisho/Reader/ReaderWeb/textlength.js";
import { measureByText } from "./readerTextLengths";

const FIXTURES = "../../internal/testgen/testdata/";

const fixture = (path: string) =>
  readFileSync(
    fileURLToPath(new URL(FIXTURES + path, import.meta.url)),
    "utf8",
  );

// The Shisho app counts each section's text itself, and the server counts it
// for the web reader, so the two must agree. These are the server's counts
// of the fixtures (TestTextLengths in pkg/reflowable), which
// hold entities, an emoji, CDATA, comments, inline markup, a stylesheet in
// the head, and elements with a namespace prefix.
describe("textLength", () => {
  it.each([
    ["handoff/OEBPS/cover.xhtml", 41],
    ["handoff/OEBPS/text/one.xhtml", 1083],
    ["handoff/OEBPS/text/two.xhtml", 4915],
    ["handoff/OEBPS/text/notes.xhtml", 44],
    ["handoff/OEBPS/text/three.xhtml", 1977],
    ["prefixed/OEBPS/text/one.xhtml", 167],
    ["prefixed/OEBPS/text/two.xhtml", 1313],
  ])("counts %s as the server does", (path, length) => {
    expect(textLength(fixture(path))).toBe(length);
  });

  // As Go's tokenizer reads them: a line break written \r\n is one
  // character, and a > inside a quoted attribute is part of the tag.
  it("counts line breaks and attributes as the server does", () => {
    expect(textLength("<html><body><p>a\r\nb\rc</p></body></html>")).toBe(5);
    expect(
      textLength(
        `<html><body><p title="a > b" alt='c > d'>x</p></body></html>`,
      ),
    ).toBe(1);
    expect(textLength(`<html><body data-label="a>b">word</body></html>`)).toBe(
      4,
    );
    expect(textLength(`<html><body data-label="a/>b">word</body></html>`)).toBe(
      4,
    );
  });

  it("counts nothing in a document with no body", () => {
    expect(textLength("<html><head><title>T</title></head></html>")).toBe(0);
    expect(textLength("<html><head/><body/></html>")).toBe(0);
  });
});

const section = (id: string, size: number, linear?: string) => ({
  id,
  size,
  linear,
});

describe.each([
  ["the web reader", measureByText],
  ["the Shisho app", appMeasureByText],
])("measureByText in %s", (_, measure) => {
  it("measures every section by its text", () => {
    const book = {
      sections: [section("a.xhtml", 9000), section("b.xhtml", 4000, "no")],
    };
    expect(measure(book, { "a.xhtml": 300, "b.xhtml": 20 })).toBe(true);
    expect(book.sections.map((s) => s.size)).toEqual([300, 20]);
  });

  it("keeps the sizes when a section isn't counted", () => {
    const book = {
      sections: [section("a.xhtml", 9000), section("b.xhtml", 4000)],
    };
    expect(measure(book, { "a.xhtml": 300 })).toBe(false);
    expect(measure(book, null)).toBe(false);
    expect(book.sections.map((s) => s.size)).toEqual([9000, 4000]);
  });

  it("keeps the sizes of a fixed-layout book", () => {
    const book = {
      sections: [section("a.xhtml", 900), section("b.xhtml", 900)],
      rendition: { layout: "pre-paginated" },
    };
    expect(measure(book, { "a.xhtml": 40, "b.xhtml": 0 })).toBe(false);
    expect(book.sections.map((s) => s.size)).toEqual([900, 900]);
  });

  it("keeps the sizes of a book with no text to read", () => {
    const book = {
      sections: [section("a.xhtml", 900), section("b.xhtml", 900)],
    };
    expect(measure(book, { "a.xhtml": 0, "b.xhtml": 0 })).toBe(false);
    expect(book.sections.map((s) => s.size)).toEqual([900, 900]);
  });
});
