import { describe, expect, it, vi } from "vitest";

import { placeChapters } from "../../mobile/ios/Shisho/Reader/ReaderWeb/contents.js";

// The Shisho app's reader names the book under the page only once it hears
// where the chapters start, so a link or a section it can't read must leave
// out no more than its own chapters, and must never leave it unanswered.

const doc = (body: string) =>
  new DOMParser().parseFromString(
    `<html><head></head><body>${body}</body></html>`,
    "text/html",
  );

const viewOf = (createDocument: () => Document) => ({
  book: {
    sections: [{ createDocument }, { createDocument }],
    resolveHref: (href: string) => {
      if (href === "broken") throw new Error("not a link");
      const [path, hash] = href.split("#");
      return {
        index: path === "one.xhtml" ? 0 : 1,
        anchor: (doc: Document) => {
          if (hash === "bad") throw new Error("not an anchor");
          return hash ? doc.getElementById(hash) : 0;
        },
      };
    },
  },
  getSectionFractions: () => [0, 0.5, 1],
});
const half = () => doc(`<p>12345</p><p id="half">12345</p>`);
const links = (...hrefs: string[]) => hrefs.map((href) => ({ href }));

describe("placeChapters", () => {
  it("places a chapter by the text before it in its section", async () => {
    const chapters = links("one.xhtml", "two.xhtml#half");
    expect(await placeChapters(viewOf(half), chapters, true, vi.fn())).toEqual([
      { target: "one.xhtml", position: 0 },
      { target: "two.xhtml#half", position: 0.75 },
    ]);
  });

  it("leaves out only the chapter whose link can't be read", async () => {
    const chapters = links("one.xhtml", "broken", "two.xhtml");
    expect(await placeChapters(viewOf(half), chapters, false, vi.fn())).toEqual(
      [
        { target: "one.xhtml", position: 0 },
        { target: null, position: null },
        { target: "two.xhtml", position: 0.5 },
      ],
    );
  });

  it("starts chapters with their section when their place in it can't be found", async () => {
    const chapters = links("one.xhtml#half", "two.xhtml#bad");
    expect(await placeChapters(viewOf(half), chapters, true, vi.fn())).toEqual([
      { target: "one.xhtml#half", position: 0.25 },
      { target: "two.xhtml#bad", position: 0.5 },
    ]);
    const unreadable = viewOf(() => {
      throw new Error("not a document");
    });
    const placed = await placeChapters(unreadable, chapters, true, vi.fn());
    expect(placed.map((entry) => entry.position)).toEqual([0, 0.5]);
  });

  it("answers with no chapter placed when none can be", async () => {
    const view = viewOf(half);
    view.getSectionFractions = () => {
      throw new Error("no sections");
    };
    const log = vi.fn();
    expect(
      await placeChapters(view, links("one.xhtml", "two.xhtml"), true, log),
    ).toEqual([
      { target: null, position: null },
      { target: null, position: null },
    ]);
    expect(log).toHaveBeenCalledOnce();
  });
});
