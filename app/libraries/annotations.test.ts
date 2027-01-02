import { describe, expect, it } from "vitest";

import type { AnnotationResponse } from "@/types";

import {
  annotationName,
  annotationText,
  bookmarkText,
  textBoundRange,
} from "./annotations";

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

  // What's on screen can end inside a word, as a hyphenated one at the
  // page's edge; the text goes on to the word's end.
  it("reads on past the range to a whole word", () => {
    const d = document.implementation.createHTMLDocument("t");
    d.body.innerHTML = "<p>The sea was calm.</p>";
    const text = d.querySelector("p")!.firstChild!;
    const range = d.createRange();
    range.setStart(text, 0);
    range.setEnd(text, 14);

    expect(bookmarkText(range, 120)).toBe("The sea was calm.");
  });

  it("reads apart blocks with no text and every block the server does", () => {
    const d = document.implementation.createHTMLDocument("t");
    d.body.innerHTML = "<div>Before<hr/>After<center>Title</center>Loose</div>";
    const range = d.createRange();
    range.selectNodeContents(d.body);

    expect(bookmarkText(range, 120)).toBe("Before After Title Loose");
  });
});

describe("bookmarkText's whole words", () => {
  const textOf = (html: string, max: number) => {
    const d = document.implementation.createHTMLDocument("t");
    d.body.innerHTML = html;
    const range = d.createRange();
    range.selectNodeContents(d.body);
    return bookmarkText(range, max);
  };

  it("keeps a whole word before punctuation", () => {
    expect(textOf("<p>Nobody spoke. The sea</p>", 12)).toBe("Nobody spoke");
  });

  it("keeps writing without spaces as it is", () => {
    expect(
      textOf("<h1>第一章</h1><p>彼は海を見ていた。波は静かだった</p>", 12),
    ).toBe("第一章 彼は海を見ていた");
  });

  it("never cuts a character in two", () => {
    const text = textOf(`<p>${"a".repeat(118)} 𠮷𠮷</p>`, 120);
    expect(text).toBe(`${"a".repeat(118)} 𠮷`);
  });

  it("leaves out styles and scripts", () => {
    expect(
      textOf(
        "<p>The sea.</p><style>p { color: red }</style><script>go()</script><p>The gulls.</p>",
        120,
      ),
    ).toBe("The sea. The gulls.");
  });

  it("keeps most of the text when one word is most of it", () => {
    expect(
      textOf("<p>A Pneumonoultramicroscopicsilicovolcanoconiosis</p>", 20),
    ).toBe("A Pneumonoultramicro");
  });
});

describe("annotationName", () => {
  const annotation = (fields: Partial<AnnotationResponse>) =>
    ({
      kind: "bookmark",
      text: null,
      page: null,
      ...fields,
    }) as AnnotationResponse;

  it("names a Bookmark by its opening words, trailing off", () => {
    expect(annotationName(annotation({ text: "The sea was" }))).toBe(
      'bookmark "The sea was…"',
    );
    expect(
      annotationName(
        annotation({ text: "The sea was calm that night, and the gulls" }),
      ),
    ).toBe('bookmark "The sea was calm that night,…"');
  });

  it("names a Highlight by its words, trailing off only when cut", () => {
    expect(
      annotationName(annotation({ kind: "highlight", text: "The sea." })),
    ).toBe('highlight "The sea."');
  });

  it("keeps a name short for text without spaces", () => {
    const name = annotationName(
      annotation({ kind: "highlight", text: "海".repeat(200) }),
    );
    expect(name).toBe(`highlight "${"海".repeat(40)}…"`);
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
