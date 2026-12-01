import { describe, expect, it } from "vitest";

import {
  bandSize,
  clearLeadingBreaks,
  gapSize,
  Paginator,
} from "@/libraries/foliate/paginator.js";

// useLocationHistory calls settled() only where it exists, since the
// fixed-layout renderer has none, so losing the patch would fail nothing
// else: history moves made during a page turn would just be dropped again.
describe("the paginator's settled() patch", () => {
  it("is there", () => {
    expect(typeof Paginator.prototype.settled).toBe("function");
  });
});

// The iOS reader (mobile/ios/Shisho/Reader/ReaderWeb/reader.js) counts the
// pages to the next chapter with pageOf() where it exists, and falls back to
// an estimate where it doesn't, so losing the patch would fail nothing else.
describe("the paginator's pageOf() patch", () => {
  it("is there", () => {
    expect(typeof Paginator.prototype.pageOf).toBe("function");
  });
});

// A chapter's file often opens with `page-break-before: always` on its first
// element, which WebKit honors in the paginator's columns by leaving the
// section's first page blank. Every section starts on a page of its own, so
// breaks before its first content are cleared; later ones stay.
describe("the paginator's leading-break patch", () => {
  const breakBefore = (el: Element | null) =>
    (el as HTMLElement | null)?.style.getPropertyValue("break-before");

  it("clears forced breaks before the section's first content", () => {
    const doc = new DOMParser().parseFromString(
      `<html><body>
        <a id="top"></a>
        <div class="chapter" style="page-break-before: always">
          <a id="page8"></a>
          <div class="head" style="break-before: page"><h2>2</h2></div>
          <p>Text</p>
          <div class="later" style="break-before: page">Later</div>
        </div>
      </body></html>`,
      "text/html",
    );
    clearLeadingBreaks(doc);
    expect(breakBefore(doc.querySelector(".chapter"))).toBe("auto");
    expect(breakBefore(doc.querySelector(".head"))).toBe("auto");
    expect(breakBefore(doc.querySelector(".later"))).toBe("page");
  });

  it("looks past text that isn't drawn", () => {
    const doc = new DOMParser().parseFromString(
      `<html><body><span style="display: none">page 8</span>
        <h2 class="head" style="break-before: page">Two</h2></body></html>`,
      "text/html",
    );
    clearLeadingBreaks(doc);
    expect(breakBefore(doc.querySelector(".head"))).toBe("auto");
  });

  it("walks on past a wrapper whose only text isn't drawn", () => {
    const doc = new DOMParser().parseFromString(
      `<html><body><div class="wrap"><span hidden>page 8</span></div>
        <h2 class="head" style="break-before: page">Two</h2></body></html>`,
      "text/html",
    );
    clearLeadingBreaks(doc);
    expect(breakBefore(doc.querySelector(".head"))).toBe("auto");
  });

  it("leaves a break after content alone", () => {
    const doc = new DOMParser().parseFromString(
      `<html><body>Intro<div class="chapter" style="break-before: page">Two</div></body></html>`,
      "text/html",
    );
    clearLeadingBreaks(doc);
    expect(breakBefore(doc.querySelector(".chapter"))).toBe("page");
  });

  it("leaves a break after an image alone", () => {
    const doc = new DOMParser().parseFromString(
      `<html><body><p><img src="a.png"></p><div class="chapter" style="break-before: page">Two</div></body></html>`,
      "text/html",
    );
    clearLeadingBreaks(doc);
    expect(breakBefore(doc.querySelector(".chapter"))).toBe("page");
  });
});

// The readers set their margins in pixels (readerLayout in
// app/libraries/readerSettings.ts), which upstream's paginator would read as
// a percentage: 32px would be a margin of a third of the page.
describe("the paginator's pixel gap patch", () => {
  it("takes a gap in pixels as it is, whatever the page's size", () => {
    expect(gapSize("32px", 400)).toBe(32);
    expect(gapSize("32px", 1400)).toBe(32);
  });

  it("still takes a percentage of the page", () => {
    // Upstream widens the gap between columns to match the outer margin,
    // which is a share of a larger box.
    expect(gapSize("7%", 1000)).toBeCloseTo((0.07 / 0.93) * 1000);
  });
});

// The band above and below the text is the reader's vertical margin, up to
// 120px, which in a short window would leave no room for the text.
describe("the paginator's band cap patch", () => {
  it("keeps the band the reader set when there's room", () => {
    expect(bandSize(48, 900)).toBe(48);
    expect(bandSize(0, 900)).toBe(0);
  });

  it("caps each band at a fifth of the reader's height", () => {
    expect(bandSize(120, 400)).toBe(80);
  });

  // foliate's own band, which the web's search panel needs above the text.
  it("never caps a band below foliate's default 48px", () => {
    expect(bandSize(120, 220)).toBe(48);
    expect(bandSize(48, 100)).toBe(48);
  });
});
