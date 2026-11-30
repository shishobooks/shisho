import { describe, expect, it } from "vitest";

import type { ParseTOCPagesResponse, TOCPageRow } from "@/types";

import {
  addRow,
  editPrintedPage,
  fromResponse,
  mergeResponse,
  moveAll,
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
  ...extra,
});

const response = (rows: TOCPageRow[], offset = 3): ParseTOCPagesResponse => ({
  pages: [{ page: 1, source: "client", unclear: false, alternate_used: false }],
  rows,
  page_offset: offset,
  page_offset_source: "after_toc_pages",
});

const starts = (state: ReturnType<typeof fromResponse>) =>
  state.rows.map((r) => r.startPage);

describe("tocPageRows", () => {
  const base = response([
    row("Part One", null, null, { flags: ["no_page"] }),
    row("The Storm", 1, 3),
    row("Ashes", 10, 12),
    row("Smoke", 20, 22),
  ]);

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
});
