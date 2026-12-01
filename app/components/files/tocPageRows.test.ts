import { describe, expect, it } from "vitest";

import type { ParseTOCPagesResponse, TOCPageRow } from "@/types";

import {
  addRow,
  editPrintedPage,
  fromResponse as fromResponseOf,
  mergeResponse,
  moveAll,
  moveRow,
  pageMap,
  pickStartPage,
  removeRow,
  rowFlags,
  rowProblem,
  toChapters,
  updateRow,
} from "./tocPageRows";

const row = (
  title: string,
  printed: number | null,
  start: number | null,
  extra: Partial<TOCPageRow> = {},
): TOCPageRow => ({
  title,
  printed_page: printed === null ? undefined : String(printed),
  printed_page_number: printed ?? undefined,
  start_page: start ?? undefined,
  checked: printed !== null,
  flags: [],
  lines: [],
  front_matter: false,
  ...extra,
});

const response = (
  rows: TOCPageRow[],
  offset = 3,
  spreads: number[] = [],
): ParseTOCPagesResponse => ({
  pages: [{ page: 1, source: "client", unclear: false, alternate_used: false }],
  rows,
  page_offset: offset,
  page_offset_source: "after_toc_pages",
  spread_pages: spreads,
  skipped_lines: [],
});

const fromResponse = (r: ParseTOCPagesResponse) => fromResponseOf(r, 40);

const starts = (state: ReturnType<typeof fromResponse>) =>
  state.rows.map((r) => r.startPage);

describe("tocPageRows", () => {
  const base = response([
    row("Part One", null, null, { flags: ["no_page"] }),
    row("The Storm", 1, 3),
    row("Ashes", 10, 12),
    row("Smoke", 20, 22),
  ]);

  it("keeps where page labels placed each row as the offset moves", () => {
    // Labels place Smoke a page later than the offset would, past an
    // unnumbered insert.
    const labeled = fromResponse({
      ...response(
        [row("The Storm", 1, 5), row("Ashes", 3, 7), row("Smoke", 6, 11)],
        5,
      ),
      page_offset_source: "page_labels",
    });
    expect(starts(labeled)).toEqual([5, 7, 11]);
    expect(starts(moveAll(labeled, 1))).toEqual([6, 8, 12]);
    // A Printed page edited on the row keeps the row's own offset.
    expect(starts(editPrintedPage(labeled, 2, "7"))).toEqual([5, 7, 12]);
  });

  it("moves every row with the offset control", () => {
    const state = moveAll(fromResponse(base), 3);
    expect(state.offset).toBe(6);
    expect(starts(state)).toEqual([null, 6, 15, 25]);
  });

  it("moves every row by the same amount from the first checked row", () => {
    const state = pickStartPage(fromResponse(base), 1, 5);
    expect(state.offset).toBe(5);
    expect(starts(state)).toEqual([null, 5, 14, 24]);
  });

  it("moves a later row and every row after it", () => {
    const state = pickStartPage(fromResponse(base), 2, 16);
    expect(state.offset).toBe(3);
    expect(starts(state)).toEqual([null, 3, 16, 26]);
    // A Printed page edited after the move keeps that row's own offset.
    expect(editPrintedPage(state, 3, "21").rows[3].startPage).toBe(27);
  });

  it("sets the start page of a row with no Printed page alone", () => {
    const state = pickStartPage(fromResponse(base), 0, 2);
    expect(starts(state)).toEqual([2, 3, 12, 22]);
  });

  it("recomputes the start page from an edited Printed page", () => {
    const state = editPrintedPage(fromResponse(base), 2, "11");
    expect(state.rows[2].startPage).toBe(13);
    expect(state.rows[2].printedPage).toBe("11");
    expect(editPrintedPage(state, 2, "x").rows[2].startPage).toBeNull();
  });

  it("adds a checked row at the end", () => {
    const state = addRow(fromResponse(base));
    expect(state.rows).toHaveLength(5);
    expect(state.rows[4]).toMatchObject({
      checked: true,
      title: "",
      printedPage: "",
      startPage: null,
    });
  });

  it("names what keeps a checked row from applying", () => {
    expect(rowProblem({ checked: true, startPage: 40 }, 40)).toBe("past_end");
    expect(rowProblem({ checked: true, startPage: -1 }, 40)).toBe(
      "before_start",
    );
    expect(rowProblem({ checked: true, startPage: null }, 40)).toBe(
      "no_start_page",
    );
    expect(rowProblem({ checked: false, startPage: 40 }, 40)).toBeNull();
    expect(rowProblem({ checked: true, startPage: 39 }, 40)).toBeNull();
  });

  it("applies the checked rows, title-cased unless kept as printed", () => {
    const state = fromResponse(
      response([
        row("THE STORM", 1, 3, { title_case: "The Storm" }),
        row("Ashes", 10, 12, { checked: false }),
      ]),
    );
    expect(toChapters(state, false)).toEqual([
      { title: "The Storm", start_page: 3, children: [] },
    ]);
    expect(toChapters(state, true)).toEqual([
      { title: "THE STORM", start_page: 3, children: [] },
    ]);
  });

  // A second table of contents page moves the server's offset on by a page.
  const twoPages = response(
    [
      row("Part One", null, null, { flags: ["no_page"] }),
      row("The Storm", 1, 4),
      row("Ashes", 10, 13),
      row("Smoke and Fire", 20, 23),
      row("Embers", 30, 33),
    ],
    4,
  );

  it("follows the server's offset on the next page until rows are moved", () => {
    let state = fromResponse(base);
    state = {
      ...state,
      rows: state.rows.map((r, i) => (i === 1 ? { ...r, title: "Storm" } : r)),
    };
    state = addRow(state);

    const merged = mergeResponse(state, twoPages);
    expect(merged.rows.map((r) => r.title)).toEqual([
      "Part One",
      "Storm",
      "Ashes",
      "Smoke and Fire",
      "Embers",
      "",
    ]);
    expect(merged.offset).toBe(4);
    expect(starts(merged)).toEqual([null, 4, 13, 23, 33, null]);
  });

  it("keeps rows where the user moved them when the next page is added", () => {
    // The user moves every row on a page, then corrects the drift after
    // Ashes by two more.
    let state = moveAll(fromResponse(base), 1);
    state = pickStartPage(state, 2, 15);

    const merged = mergeResponse(state, twoPages);
    expect(merged.offset).toBe(4);
    // Rows the user placed stay put, and the new page's rows continue from
    // the row before them.
    expect(starts(merged)).toEqual([null, 4, 15, 25, 35]);
  });

  it("keeps where page labels placed new rows when the next page is added", () => {
    const labeled = response([row("The Storm", 1, 5), row("Smoke", 6, 11)], 5);
    // Labels place Embers a page past the offset too.
    const next = response(
      [row("The Storm", 1, 5), row("Smoke", 6, 11), row("Embers", 8, 13)],
      5,
    );
    expect(starts(mergeResponse(fromResponse(labeled), next))).toEqual([
      5, 11, 13,
    ]);
    expect(
      starts(mergeResponse(moveAll(fromResponse(labeled), 1), next)),
    ).toEqual([6, 12, 14]);
  });

  it("keeps a Roman numeral where its label placed it when the next page is added", () => {
    const preface = row("Preface", null, 4, {
      printed_page: "iv",
      checked: false,
    });
    const first = response([preface], 3);
    // The next page's first chapter moves the server's offset on.
    const next = response([preface, row("The Storm", 1, 8)], 8);
    expect(starts(mergeResponse(fromResponse(first), next))).toEqual([4, 8]);
  });

  it("keeps a row's start page cleared with its Printed page when the next page is added", () => {
    const first = response([row("The Storm", 1, 4), row("Ashes", 10, 13)], 3);
    const next = response(
      [row("The Storm", 1, 5), row("Ashes", 10, 14), row("Embers", 30, 34)],
      4,
    );
    const cleared = editPrintedPage(fromResponse(first), 1, "");
    expect(starts(mergeResponse(cleared, next))).toEqual([5, null, 34]);
  });

  it("treats a move of no pages as no move", () => {
    const state = fromResponse(base);
    expect(moveAll(state, 0)).toBe(state);
    expect(pickStartPage(state, 1, 3)).toBe(state);
  });

  it("keeps edits to a title that wraps onto the next page", () => {
    const first = response([
      row("The Storm", 1, 3),
      row("A Very Long Title That", null, null, { flags: ["no_page"] }),
    ]);
    let state = fromResponse(first);
    state = updateRow(state, 1, { title: "A Very Long Title", checked: true });
    state = pickStartPage(state, 1, 22);

    const merged = mergeResponse(
      state,
      response(
        [row("The Storm", 1, 4), row("A Very Long Title That Wraps", 20, 23)],
        4,
      ),
    );
    expect(merged.rows[1].title).toBe("A Very Long Title");
    expect(merged.rows[1].startPage).toBe(22);
    expect(merged.rows[1].printedPage).toBe("20");
  });

  it("names a start page that isn't a whole page as missing", () => {
    expect(rowProblem({ checked: true, startPage: Number.NaN }, 40)).toBe(
      "no_start_page",
    );
  });

  it("flags a row that goes backward as printed pages are edited", () => {
    let state = fromResponse(base);
    expect(rowFlags(state.rows)[3]).toEqual([]);

    state = editPrintedPage(state, 3, "5");
    expect(rowFlags(state.rows)[3]).toEqual(["goes_backward"]);

    state = editPrintedPage(state, 3, "25");
    expect(rowFlags(state.rows)[3]).toEqual([]);
    // Flags that describe the page as read stay with their rows.
    expect(rowFlags(state.rows)[0]).toEqual(["no_page"]);
  });

  it("counts the offset in the pages a user sees", () => {
    const state = fromResponse(response([row("Ashes", 5, null)], 0));
    // Printed page 5 with no offset is the File's fifth page.
    expect(state.rows[0].startPage).toBe(4);
    expect(editPrintedPage(state, 0, "7").rows[0].startPage).toBe(6);
    // Picking the File's tenth page (index 9) for Printed page 5 is an
    // offset of 5.
    expect(pickStartPage(state, 0, 9).rows[0].offset).toBe(5);
  });

  it("removes a row, and keeps it removed when the next page is added", () => {
    let state = fromResponse(base);
    state = addRow(state);
    state = removeRow(state, 3);
    state = removeRow(state, 3);
    expect(state.rows.map((r) => r.title)).toEqual([
      "Part One",
      "The Storm",
      "Ashes",
    ]);

    const merged = mergeResponse(
      state,
      response([...base.rows, row("Embers", 30, 33)], 4),
    );
    expect(merged.rows.map((r) => r.title)).toEqual([
      "Part One",
      "The Storm",
      "Ashes",
      "Embers",
    ]);
  });

  it("maps pages to positions, a spread taking two", () => {
    const pages = pageMap(5, [1, 3]);
    expect([0, 1, 2, 3, 4, 5].map(pages.position)).toEqual([1, 2, 4, 5, 7, 8]);
    expect([1, 2, 3, 4, 5, 6, 7, 8].map(pages.page)).toEqual([
      0, 1, 1, 2, 3, 3, 4, 5,
    ]);
    // Past either end, every position is a page.
    expect(pages.page(0)).toBe(-1);
    expect(pages.page(-2)).toBe(-3);
    expect(pages.position(-1)).toBe(0);
    expect(pages.page(10)).toBe(7);
    expect(pages.position(7)).toBe(10);
  });

  // Page 5 holds Printed pages 6 and 7 side by side, so with an offset of
  // 0 Printed page 8 is page 6.
  const spread = response(
    [row("The Storm", 1, 0), row("Ashes", 6, 5), row("Smoke", 10, 8)],
    0,
    [5],
  );

  it("counts a spread as two pages", () => {
    const state = fromResponseOf(spread, 40);
    expect(editPrintedPage(state, 1, "7").rows[1].startPage).toBe(5);
    expect(editPrintedPage(state, 1, "8").rows[1].startPage).toBe(6);

    // Moving every row a page puts Ashes on Printed page 7's half of the
    // spread, and Smoke a page on.
    const moved = moveAll(state, 1);
    expect(starts(moved)).toEqual([1, 5, 9]);
    expect(starts(moveAll(moved, -1))).toEqual([0, 5, 8]);
  });

  it("places a picked page across a spread", () => {
    const state = fromResponseOf(spread, 40);
    // Picking page 7 for Smoke (Printed page 10) moves it and nothing
    // before it.
    const picked = pickStartPage(state, 2, 7);
    expect(starts(picked)).toEqual([0, 5, 7]);
    expect(picked.rows[2].offset).toBe(-1);
    // Picking the page a row already shows, the spread, moves nothing.
    const onSecondHalf = moveAll(state, 1);
    expect(pickStartPage(onSecondHalf, 1, 5)).toBe(onSecondHalf);
    // A row with no Printed page moves a page at a time, past a spread.
    const untitled = pickStartPage(addRow(state), 3, 4);
    expect(starts(moveAll(moveAll(untitled, 1), 1))[3]).toBe(6);
  });

  it("keeps the lines the server skipped from the latest response", () => {
    const skipped = { ...base, skipped_lines: [{ page: 1, index: 0 }] };
    const state = fromResponse(skipped);
    expect(state.skippedLines).toEqual([{ page: 1, index: 0 }]);
    const merged = mergeResponse(state, {
      ...twoPages,
      skipped_lines: [
        { page: 1, index: 0 },
        { page: 2, index: 3 },
      ],
    });
    expect(merged.skippedLines).toHaveLength(2);
  });

  describe("front matter", () => {
    // The table of contents is on page 2 (index 1), after the cover.
    const frontRow = (title: string, startPage: number): TOCPageRow => ({
      title,
      start_page: startPage,
      checked: true,
      flags: [],
      lines: [],
      front_matter: true,
    });
    const withFront = (r: ParseTOCPagesResponse, tocPage = 1) => ({
      ...r,
      rows: [
        ...(tocPage > 0 ? [frontRow("Cover", 0)] : []),
        frontRow("Table of Contents", tocPage),
        ...r.rows,
      ],
    });
    const front = () => fromResponse(withFront(base));

    it("starts a Cover on the first page and a Table of Contents on its page", () => {
      const state = front();
      expect(state.rows.map((r) => r.title).slice(0, 2)).toEqual([
        "Cover",
        "Table of Contents",
      ]);
      expect(starts(state)).toEqual([0, 1, null, 3, 12, 22]);
      expect(state.rows.slice(0, 2).every((r) => r.checked)).toBe(true);
      // A table of contents on the first page has no cover before it.
      expect(fromResponse(withFront(base, 0)).rows.map((r) => r.title)[0]).toBe(
        "Table of Contents",
      );
    });

    it("stays put as the chapters move", () => {
      expect(starts(moveAll(front(), 2))).toEqual([0, 1, null, 5, 14, 24]);
      // Picking the first chapter's page still moves every chapter.
      expect(starts(pickStartPage(front(), 3, 5))).toEqual([
        0,
        1,
        null,
        5,
        14,
        24,
      ]);
      // Picking a front matter row's page moves only that row.
      expect(starts(pickStartPage(front(), 0, 2))).toEqual([
        2,
        1,
        null,
        3,
        12,
        22,
      ]);
    });

    it("stays at the top when the next page is added", () => {
      const merged = mergeResponse(front(), withFront(twoPages));
      expect(merged.rows.map((r) => r.title).slice(0, 3)).toEqual([
        "Cover",
        "Table of Contents",
        "Part One",
      ]);
      expect(starts(merged).slice(0, 2)).toEqual([0, 1]);
    });

    it("doesn't pass an edited front matter row's offset to new rows", () => {
      // No chapters on the first page; the user moves the offset to 5 and
      // types a Printed page into the Table of Contents row.
      let state = fromResponse(withFront(response([], 3), 2));
      state = moveAll(state, 2);
      state = editPrintedPage(state, 1, "0");
      const merged = mergeResponse(
        state,
        withFront(response([row("The Storm", 1, 4)], 4), 2),
      );
      // Printed page 1 plus the offset of 5 is the sixth page.
      expect(merged.rows[2]).toMatchObject({
        title: "The Storm",
        startPage: 5,
      });
    });

    it("applies with the chapters", () => {
      expect(
        toChapters(front(), false)
          .map((c) => c.title)
          .slice(0, 3),
      ).toEqual(["Cover", "Table of Contents", "The Storm"]);
    });
  });

  describe("moving a row", () => {
    it("puts a row added at the end where it goes, with the offset there", () => {
      // The user moved Ashes on two pages, so rows from there have an
      // offset of 5, and the row added at the end has the dialog's 3.
      let state = addRow(pickStartPage(fromResponse(base), 2, 14));
      state = editPrintedPage(state, 4, "15");
      expect(rowFlags(state.rows)[4]).toEqual(["goes_backward"]);

      state = moveRow(state, 4, 3);
      expect(state.rows.map((r) => r.title)).toEqual([
        "Part One",
        "The Storm",
        "Ashes",
        "",
        "Smoke",
      ]);
      expect(state.rows[3]).toMatchObject({ offset: 5, startPage: 19 });
      expect(rowFlags(state.rows)[3]).toEqual([]);
    });

    it("keeps a row the user placed on its page", () => {
      let state = pickStartPage(addRow(fromResponse(base)), 4, 30);
      state = moveRow(state, 4, 1);
      expect(state.rows[1]).toMatchObject({ title: "", startPage: 30 });
    });

    it("keeps moved rows where they were put when the next page is added", () => {
      let state = moveRow(fromResponse(base), 2, 1);
      state = moveRow(addRow(state), 4, 2);
      expect(state.rows.map((r) => r.title)).toEqual([
        "Part One",
        "Ashes",
        "",
        "The Storm",
        "Smoke",
      ]);
      const merged = mergeResponse(state, twoPages);
      expect(merged.rows.map((r) => r.title)).toEqual([
        "Part One",
        "Ashes",
        "",
        "The Storm",
        "Smoke and Fire",
        "Embers",
      ]);
    });
  });

  describe("the next page", () => {
    it("keeps edits to a title that wraps, and rows added after it", () => {
      let state = fromResponse(
        response([row("The Storm", 1, 3), row("Across the", null, null)]),
      );
      state = updateRow(state, 1, { title: "Across", checked: true });
      state = pickStartPage(state, 1, 20);
      state = addRow(state);

      const merged = mergeResponse(
        state,
        response([row("The Storm", 1, 4), row("Across the Sea", 18, 21)], 4),
      );
      expect(merged.rows.map((r) => r.title)).toEqual([
        "The Storm",
        "Across",
        "",
      ]);
      expect(merged.rows[1].startPage).toBe(20);
    });

    it("keeps a Printed page typed into a title that wraps", () => {
      let state = fromResponse(
        response([row("The Storm", 1, 3), row("Across the", null, null)]),
      );
      state = editPrintedPage(state, 1, "25");
      const merged = mergeResponse(
        state,
        response([row("The Storm", 1, 4), row("Across the Sea", 18, 21)], 4),
      );
      expect(merged.rows[1]).toMatchObject({
        title: "Across the Sea",
        printedPage: "25",
      });
    });

    it("keeps a removed title that wraps removed", () => {
      let state = fromResponse(
        response([row("The Storm", 1, 3), row("Across the", null, null)]),
      );
      state = removeRow(state, 1);
      const merged = mergeResponse(
        state,
        response([row("The Storm", 1, 4), row("Across the Sea", 18, 21)], 4),
      );
      expect(merged.rows.map((r) => r.title)).toEqual(["The Storm"]);
    });

    it("places rows with the spreads the server found this time", () => {
      // The first request couldn't read the page sizes; the second found a
      // spread at page 4, so Printed page 10 is a page earlier.
      const state = fromResponse(response([row("Ashes", 10, 12)], 3));
      const merged = mergeResponse(state, {
        ...response([row("Ashes", 10, 11), row("Smoke", 20, 21)], 3),
        spread_pages: [4],
      });
      expect(starts(merged)).toEqual([11, 21]);
    });

    it("keeps a start page the user picked when the spreads change", () => {
      const state = pickStartPage(
        fromResponse(response([row("The Storm", 1, 3), row("Ashes", 10, 12)])),
        1,
        20,
      );
      const merged = mergeResponse(state, {
        ...response([row("The Storm", 1, 3), row("Ashes", 10, 11)]),
        spread_pages: [4],
      });
      expect(starts(merged)).toEqual([3, 20]);
    });
  });
});
