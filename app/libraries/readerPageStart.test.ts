import { describe, expect, it } from "vitest";

import {
  shareBefore,
  sharesBefore,
} from "../../mobile/ios/Shisho/Reader/ReaderWeb/textlength.js";

// The Shisho app's reader names the chapter a page is in, and counts the
// pages left in it, by comparing where the page starts with where each
// chapter starts. The chapters are placed by the text before them, so the
// page has to be measured the same way: by its pages, a section of photos
// put a page a chapter or more away from its text, and a recipe's first
// page read "Last page in chapter" under the recipe before.

const section = (body: string) =>
  new DOMParser().parseFromString(
    `<html><head></head><body>${body}</body></html>`,
    "text/html",
  );

describe("shareBefore", () => {
  const doc = section(
    `<p>Earl Grey and Apricot Hamantaschen</p><img src="photo.jpg"/>` +
      `<p id="next">Peanut Butter and Concord Grape Sandwich Cookies</p><p>Makes 24</p>`,
  );
  const total = doc.body.textContent!.length;
  const next = doc.getElementById("next")!;

  it("is the share of the section's text before a place on the page", () => {
    expect(shareBefore(doc.body, next.firstChild!, 0)).toBeCloseTo(
      "Earl Grey and Apricot Hamantaschen".length / total,
    );
    expect(shareBefore(doc.body, next.firstChild!, 6)).toBeCloseTo(
      ("Earl Grey and Apricot Hamantaschen".length + 6) / total,
    );
  });

  it("measures a page that starts at a chapter as the chapter's start", () => {
    const chapter = sharesBefore(doc, [next]).get(next);
    expect(shareBefore(doc.body, next.firstChild!, 0)).toBe(chapter);
    // A page that starts at the photo before it is still in the chapter
    // before.
    const photo = doc.querySelector("img")!;
    expect(shareBefore(doc.body, doc.body, 1)).toBe(
      sharesBefore(doc, [photo]).get(photo),
    );
    expect(shareBefore(doc.body, doc.body, 1)).toBeLessThanOrEqual(chapter!);
  });

  it("counts CDATA in an XHTML section, as the chapters are measured", () => {
    const xhtml = new DOMParser().parseFromString(
      `<html xmlns="http://www.w3.org/1999/xhtml"><head/><body>` +
        `<p>A<![CDATA[BCDE]]></p><p id="next">FG</p></body></html>`,
      "application/xhtml+xml",
    );
    const next = xhtml.getElementById("next")!;
    expect(shareBefore(xhtml.body, next.firstChild!, 0)).toBeCloseTo(5 / 7);
    expect(sharesBefore(xhtml, [next]).get(next)).toBeCloseTo(5 / 7);
  });

  it("is nothing for a section without text", () => {
    const empty = section(`<img src="photo.jpg"/>`);
    expect(shareBefore(empty.body, empty.body, 1)).toBe(0);
  });
});
