import { describe, expect, it } from "vitest";

import {
  preferStandardFont,
  standardFontCSS,
  type StandardFont,
} from "../../mobile/ios/Shisho/Reader/ReaderWeb/standardfont.js";

// The Shisho app's Android reader draws Times, a generic serif, and a book
// that names no font in Tinos, as iOS and the web draw them in Times
// (StandardFont in the Android app's core). WebView only takes installed
// fonts as its default ones, so the page declares Tinos itself.

const TINOS: StandardFont = {
  family: "Tinos",
  fallback: "serif",
  aliases: ["Times New Roman", "Times"],
  faces: [
    {
      src: "https://reader.example/fonts/tinos/Tinos-Regular.woff2",
      format: "woff2",
      weight: "normal",
      style: "normal",
    },
    {
      src: "https://reader.example/fonts/tinos/Tinos-Italic.woff2",
      format: "woff2",
      weight: "normal",
      style: "italic",
    },
  ],
};

const squash = (css: string) => css.replace(/\s+/g, " ").trim();

// A section's document, in a frame as foliate shows it.
const bookDoc = (head: string, body = "<p>Text</p>") => {
  const frame = document.createElement("iframe");
  document.body.append(frame);
  const doc = frame.contentDocument!;
  doc.open();
  doc.write(`<html><head>${head}</head><body>${body}</body></html>`);
  doc.close();
  return doc;
};

// A font-family list's names, unquoted: engines serialize quotes
// differently.
const names = (value: string) =>
  value.split(",").map((name) => name.trim().replace(/^["']|["']$/g, ""));

const fontFamilies = (doc: Document) =>
  Array.from(doc.styleSheets).flatMap((sheet) =>
    Array.from(sheet.cssRules).map((rule) =>
      names((rule as CSSStyleRule).style.fontFamily),
    ),
  );

describe("standardFontCSS", () => {
  it("declares Tinos under its own name and Times's, and sets it for the page", () => {
    const css = squash(standardFontCSS(TINOS));
    for (const name of ["Tinos", "Times New Roman", "Times"]) {
      expect(css).toContain(
        `@font-face { font-family: "${name}"; src: url("https://reader.example/fonts/tinos/Tinos-Italic.woff2") format("woff2"); font-weight: normal; font-style: italic; font-display: block; }`,
      );
    }
    // Without !important: it goes before the book's styles, so any font
    // the book names wins.
    expect(css).toContain('html { font-family: "Tinos", serif; }');
    expect(css).not.toContain("!important");
  });
});

describe("preferStandardFont", () => {
  it("puts Tinos before a generic serif in the book's rules", () => {
    const doc = bookDoc(
      `<style>
        body { font-family: Georgia, serif; }
        h1 { font: bold 2em "Palatino Linotype", serif; }
        @media screen { p { font-family: serif !important; } }
        .sans { font-family: Verdana, sans-serif; }
      </style>`,
    );
    preferStandardFont(doc, "Tinos");
    const rules = doc.styleSheets[0].cssRules;
    const family = (rule: CSSRule) =>
      names((rule as CSSStyleRule).style.fontFamily);
    expect(family(rules[0])).toEqual(["Georgia", "Tinos", "serif"]);
    expect(family(rules[1])).toEqual(["Palatino Linotype", "Tinos", "serif"]);
    const media = (rules[2] as CSSMediaRule).cssRules[0] as CSSStyleRule;
    expect(family(media)).toEqual(["Tinos", "serif"]);
    expect(media.style.getPropertyPriority("font-family")).toBe("important");
    // Not a sans-serif.
    expect(family(rules[3])).toEqual(["Verdana", "sans-serif"]);
  });

  it("puts Tinos before a generic serif in inline styles", () => {
    const doc = bookDoc(
      "",
      `<p style="font-family: 'Book Antiqua', serif">Text</p><p style="color: red">Plain</p>`,
    );
    preferStandardFont(doc, "Tinos");
    const [antiqua, plain] = Array.from(doc.querySelectorAll("p"));
    expect(names(antiqua.style.fontFamily)).toEqual([
      "Book Antiqua",
      "Tinos",
      "serif",
    ]);
    expect(plain.getAttribute("style")).toBe("color: red");
  });

  it("leaves a book's own fonts, and lists already naming Tinos, alone", () => {
    const doc = bookDoc(
      `<style>
        body { font-family: "Book Font"; }
        p { font-family: Tinos, serif; }
        .serifish { font-family: "Serif Book"; }
      </style>`,
    );
    preferStandardFont(doc, "Tinos");
    expect(fontFamilies(doc)).toEqual([
      ["Book Font"],
      ["Tinos", "serif"],
      ["Serif Book"],
    ]);
  });
});
