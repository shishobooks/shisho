// The serif a book is drawn in where it names no font, names Times, or
// asks for a generic serif, when the app sends one: Android's WebView has no
// Times and draws its own serif much wider, so the Android app sends Tinos,
// which matches Times New Roman's widths (StandardFont in its core). The iOS
// app sends none, as WebKit there draws Times itself. WebView only takes an
// installed font as a default one, so the page declares Tinos itself.
//
// font is the standardFont of the app's settings: the family, its
// fallback, the other names it's declared under, and its faces.

import { fontFaces } from "./styles.js";

// The stylesheet that goes before the book's own (foliate's first style
// element), so anything the book sets wins: its own fonts, and its own
// @font-face for a family named Times.
export const standardFontCSS = (font) => `
  ${[font.family, ...font.aliases].map((name) => fontFaces(name, font.faces)).join("\n")}
  html {
    font-family: "${font.family}", ${font.fallback};
  }
`;

// The names in a font-family list, as the page serializes it: split at
// the commas outside quotes.
const families = (value) => value.match(/(?:"[^"]*"|'[^']*'|[^,])+/g) ?? [];
const unquoted = (name) =>
  name
    .trim()
    .replace(/^(["'])(.*)\1$/, "$2")
    .toLowerCase();

// value with family before its generic serif, or null when it has none or
// already names family. A quoted "serif" is a font's name, not the generic.
const withFamily = (value, family) => {
  const names = families(value).map((name) => name.trim());
  const serif = names.findIndex((name) => name.toLowerCase() === "serif");
  if (
    serif < 0 ||
    names.some((name) => unquoted(name) === family.toLowerCase())
  )
    return null;
  names.splice(serif, 0, `"${family}"`);
  return names.join(", ");
};

const preferIn = (style, family) => {
  const value = style?.getPropertyValue("font-family");
  if (!value) return;
  const next = withFamily(value, family);
  if (next)
    style.setProperty(
      "font-family",
      next,
      style.getPropertyPriority("font-family"),
    );
};

const preferInRules = (rules, family) => {
  for (const rule of rules ?? []) {
    preferIn(rule.style, family);
    // @media, @supports, and nested rules hold rules of their own, and an
    // @import a sheet.
    if (rule.cssRules) preferInRules(rule.cssRules, family);
    if (rule.styleSheet) preferInSheet(rule.styleSheet, family);
  }
};

const preferInSheet = (sheet, family) => {
  try {
    preferInRules(sheet.cssRules, family);
  } catch {
    // A sheet the page can't read.
  }
};

// Puts family before the generic serif in the book's rules and inline
// styles, so a book asking for Georgia, serif gets it where Georgia isn't
// installed, as on iOS it gets Times. A generic family can't be pointed at
// a font the page declares. Run as a section loads, before it's laid out.
export const preferStandardFont = (doc, family) => {
  for (const sheet of doc.styleSheets) preferInSheet(sheet, family);
  for (const el of doc.querySelectorAll("[style]")) preferIn(el.style, family);
};
