import { describe, expect, it } from "vitest";

import type { AnnotationResponse } from "@/types";

import { annotationText, bookmarkText, textBoundRange } from "./annotations";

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

describe("bookmarkText", () => {
  it("reads blocks apart and stops at a whole word", () => {
    const d = document.implementation.createHTMLDocument("t");
    d.body.innerHTML =
      "<h1>Chapter One</h1><p>The sea was <em>calm</em>.<br/>The gulls were quiet.</p>";
    const range = d.createRange();
    range.selectNodeContents(d.body);

    expect(bookmarkText(range, 200)).toBe(
      "Chapter One The sea was calm. The gulls were quiet.",
    );
    expect(bookmarkText(range, 24)).toBe("Chapter One The sea was");
  });
});

describe("annotationText", () => {
  const annotation = (fields: Partial<AnnotationResponse>) =>
    ({
      kind: "bookmark",
      text: null,
      page: null,
      ...fields,
    }) as AnnotationResponse;

  it("shows a Bookmark's text as the start of what follows", () => {
    expect(annotationText(annotation({ text: "The sea was" }))).toBe(
      "The sea was…",
    );
  });

  it("shows a Highlight's text as it is", () => {
    expect(
      annotationText(annotation({ kind: "highlight", text: "The sea." })),
    ).toBe("The sea.");
  });

  it("has nothing without text", () => {
    expect(annotationText(annotation({}))).toBeNull();
  });
});
