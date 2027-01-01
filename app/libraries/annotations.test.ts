import { describe, expect, it } from "vitest";

import { textBoundRange } from "./annotations";

describe("textBoundRange", () => {
  const doc = () => {
    const d = document.implementation.createHTMLDocument("t");
    d.body.innerHTML = "<p>One two.</p><p>Three <em>four</em> five.</p>";
    return d;
  };

  // A whole paragraph selected, as a triple click selects it, ends on the
  // paragraph itself.
  it("moves ends on an element into the text they hold", () => {
    const d = doc();
    const p = d.querySelectorAll("p")[1];
    const range = d.createRange();
    range.selectNodeContents(p);

    const bound = textBoundRange(range);

    expect(bound.startContainer.nodeType).toBe(Node.TEXT_NODE);
    expect(bound.endContainer.nodeType).toBe(Node.TEXT_NODE);
    expect(bound.toString()).toBe("Three four five.");
  });

  it("leaves ends already in text alone", () => {
    const d = doc();
    const text = d.querySelector("p")!.firstChild!;
    const range = d.createRange();
    range.setStart(text, 4);
    range.setEnd(text, 7);

    const bound = textBoundRange(range);

    expect(bound.startOffset).toBe(4);
    expect(bound.endOffset).toBe(7);
    expect(bound.toString()).toBe("two");
  });
});
