import {
  TOCPageRowFlagGoesBackward,
  type ChapterInput,
  type ParseTOCPagesResponse,
  type TOCPageLineRef,
  type TOCPageRow,
  type TOCPageRowFlag,
} from "@/types";

/**
 * The rows of the Use table of contents page review grid, and the moves
 * the user makes on them. The server parses the rows and suggests where each starts;
 * every move after that happens here.
 *
 * A row with a Printed page starts on its Printed page plus its own Page
 * offset, counted in the page numbers a user sees, which start at 1; start
 * pages here count from 0, so that's one less. Every row's offset starts as the dialog's, and picking a start
 * page for a later row moves that row's offset and the offsets after it,
 * for an unnumbered insert partway through the book.
 */

export interface ReviewRow {
  /** Stable React key, given when the row enters the grid. */
  key: string;
  checked: boolean;
  title: string;
  /** The title in title case when it was printed in capitals. */
  titleCase?: string;
  printedPage: string;
  offset: number;
  /** The 0-indexed start page in the File, or null when it has none. */
  startPage: number | null;
  flags: TOCPageRowFlag[];
  /** The lines on the page the row was read from. */
  lines: TOCPageLineRef[];
  /** Whether the user picked this row's start page. */
  placed?: boolean;
  /** The server row it came from, so Add next page keeps the user's edits. */
  source?: { index: number; title: string; printedPage?: string };
}

export interface ReviewState {
  rows: ReviewRow[];
  /** The Page offset the control shows. */
  offset: number;
  /** The offset the server last suggested. */
  serverOffset: number;
  /** Whether the user has moved rows, so their start pages are theirs. */
  moved: boolean;
  /** The server rows the user removed, so Add next page leaves them out. */
  removed: NonNullable<ReviewRow["source"]>[];
  /** The lines of removed rows, which the page no longer outlines. */
  removedLines: TOCPageLineRef[];
}

/** Why a checked row can't be applied, or null when it can. */
export type RowProblem = "past_end" | "before_start" | "no_start_page";

let keyCounter = 0;
const nextKey = () => `cp-${++keyCounter}`;

const printedNumber = (printedPage: string): number | null =>
  /^\d+$/.test(printedPage.trim()) ? Number(printedPage.trim()) : null;

const fromServerRow = (
  row: TOCPageRow,
  index: number,
  offset: number,
): ReviewRow => {
  const number = row.printed_page_number ?? null;
  return {
    key: nextKey(),
    checked: row.checked,
    title: row.title,
    titleCase: row.title_case ?? undefined,
    printedPage:
      number !== null ? String(number) : (row.printed_page ?? "").trim(),
    offset,
    startPage: row.start_page ?? (number !== null ? number + offset - 1 : null),
    flags: row.flags,
    lines: row.lines ?? [],
    source: { index, title: row.title, printedPage: row.printed_page },
  };
};

export const fromResponse = (response: ParseTOCPagesResponse): ReviewState => ({
  rows: response.rows.map((row, i) =>
    fromServerRow(row, i, response.page_offset),
  ),
  offset: response.page_offset,
  serverOffset: response.page_offset,
  moved: false,
  removed: [],
  removedLines: [],
});

const shift = (row: ReviewRow, by: number): ReviewRow => ({
  ...row,
  offset: row.offset + by,
  startPage: row.startPage === null ? null : row.startPage + by,
});

/** Moves every row by `by` pages, as the offset control does. */
export const moveAll = (state: ReviewState, by: number): ReviewState =>
  by === 0
    ? state
    : {
        ...state,
        moved: true,
        offset: state.offset + by,
        rows: state.rows.map((row) => shift(row, by)),
      };

/**
 * Starts row `index` on `page`. On the first checked row every row moves by
 * the same amount; on a later row that row and every row after it do. A row
 * with no start page yet gets one and nothing else moves.
 */
export const pickStartPage = (
  state: ReviewState,
  index: number,
  page: number,
): ReviewState => {
  const row = state.rows[index];
  if (row.startPage === null) {
    const number = printedNumber(row.printedPage);
    const rows = [...state.rows];
    rows[index] = {
      ...row,
      placed: true,
      startPage: page,
      offset: number === null ? row.offset : page - number + 1,
    };
    return { ...state, moved: true, rows };
  }
  const by = page - row.startPage;
  if (by === 0) return state;
  const placed = (rows: ReviewRow[]) =>
    rows.map((r, i) => (i === index ? { ...r, placed: true } : r));
  if (index === state.rows.findIndex((r) => r.checked)) {
    const moved = moveAll(state, by);
    return { ...moved, rows: placed(moved.rows) };
  }
  return {
    ...state,
    moved: true,
    rows: placed(state.rows.map((r, i) => (i >= index ? shift(r, by) : r))),
  };
};

/**
 * Sets row `index`'s Printed page and starts it on that page plus its
 * offset. The flags described the page as read, so they go.
 */
export const editPrintedPage = (
  state: ReviewState,
  index: number,
  printedPage: string,
): ReviewState => {
  const rows = [...state.rows];
  const row = rows[index];
  const number = printedNumber(printedPage);
  rows[index] = {
    ...row,
    printedPage,
    flags: [],
    startPage: number === null ? null : number + row.offset - 1,
  };
  return { ...state, rows };
};

/** Updates row `index` with `changes`. */
export const updateRow = (
  state: ReviewState,
  index: number,
  changes: Partial<Pick<ReviewRow, "checked" | "title" | "titleCase">>,
): ReviewState => {
  const rows = [...state.rows];
  rows[index] = { ...rows[index], ...changes };
  return { ...state, rows };
};

/** Removes row `index`, such as a heading read as a chapter. */
export const removeRow = (state: ReviewState, index: number): ReviewState => {
  const { source } = state.rows[index];
  return {
    ...state,
    rows: state.rows.filter((_, i) => i !== index),
    removed: source ? [...state.removed, source] : state.removed,
    removedLines: [...state.removedLines, ...state.rows[index].lines],
  };
};

/** Adds an empty, checked row at the end, for one recognition missed. */
export const addRow = (state: ReviewState): ReviewState => ({
  ...state,
  rows: [
    ...state.rows,
    {
      key: nextKey(),
      checked: true,
      title: "",
      printedPage: "",
      offset: state.offset,
      startPage: null,
      flags: [],
      lines: [],
    },
  ],
});

/**
 * Takes the rows of a response that read one more table of contents page. Rows the
 * server returns unchanged keep what the user did to them, and rows added
 * by hand stay at the end. A title that wraps onto the new page comes back
 * longer, and keeps the title and start page the user gave it. The
 * server's offset grows with each page, and the rows follow it until the
 * user moves them; after that the start pages are the user's, and each new
 * row takes the offset of the row before it.
 */
export const mergeResponse = (
  state: ReviewState,
  response: ParseTOCPagesResponse,
): ReviewState => {
  const grown = state.moved ? 0 : response.page_offset - state.serverOffset;
  let offset = state.offset + grown;
  const sameSource =
    (row: TOCPageRow, i: number) => (source?: ReviewRow["source"]) =>
      source?.index === i &&
      source.title === row.title &&
      source.printedPage === row.printed_page;
  const rows = response.rows.flatMap((row, i) => {
    if (state.removed.some(sameSource(row, i))) return [];
    const kept = state.rows.find(
      (r) =>
        r.source?.index === i &&
        r.source.title === row.title &&
        r.source.printedPage === row.printed_page,
    );
    const wrapped = kept
      ? undefined
      : state.rows.find(
          (r) =>
            r.source?.index === i &&
            r.source.printedPage === undefined &&
            row.title.startsWith(r.source.title),
        );
    let next = kept
      ? { ...shift(kept, grown), lines: row.lines ?? [] }
      : shift(
          fromServerRow(row, i, response.page_offset),
          offset - response.page_offset,
        );
    if (wrapped) {
      const number = printedNumber(next.printedPage);
      next = {
        ...next,
        checked: wrapped.checked || next.checked,
        ...(wrapped.source && wrapped.title !== wrapped.source.title
          ? { title: wrapped.title, titleCase: undefined }
          : {}),
        ...(wrapped.placed && wrapped.startPage !== null
          ? {
              placed: true,
              startPage: wrapped.startPage,
              offset:
                number === null ? next.offset : wrapped.startPage - number,
            }
          : {}),
      };
    }
    offset = next.offset;
    return [next];
  });
  return {
    rows: [
      ...rows,
      ...state.rows.filter((r) => !r.source).map((r) => shift(r, grown)),
    ],
    offset: state.offset + grown,
    serverOffset: response.page_offset,
    moved: state.moved,
    removed: state.removed,
    removedLines: state.removedLines,
  };
};

/**
 * Each row's flags. Goes backward follows the printed pages as they are
 * now, edits included; the other flags describe the page as read.
 */
export const rowFlags = (rows: ReviewRow[]): TOCPageRowFlag[][] => {
  let previous: number | null = null;
  return rows.map((row) => {
    const flags = row.flags.filter((f) => f !== TOCPageRowFlagGoesBackward);
    const number = printedNumber(row.printedPage);
    if (number === null) return flags;
    const backward = previous !== null && number < previous;
    previous = number;
    return backward ? [...flags, TOCPageRowFlagGoesBackward] : flags;
  });
};

/** Whether a row's start page is a page of the File. */
export const startsInFile = (
  row: Pick<ReviewRow, "startPage">,
  pageCount: number,
): row is { startPage: number } =>
  row.startPage !== null && row.startPage >= 0 && row.startPage < pageCount;

export const rowProblem = (
  row: Pick<ReviewRow, "checked" | "startPage">,
  pageCount: number,
): RowProblem | null => {
  if (!row.checked) return null;
  if (row.startPage === null || !Number.isSafeInteger(row.startPage)) {
    return "no_start_page";
  }
  if (row.startPage < 0) return "before_start";
  if (row.startPage >= pageCount) return "past_end";
  return null;
};

export const displayTitle = (row: ReviewRow, keepCapitalization: boolean) =>
  keepCapitalization ? row.title : (row.titleCase ?? row.title);

/** The checked rows as the chapter editor's chapters. */
export const toChapters = (
  state: ReviewState,
  keepCapitalization: boolean,
): ChapterInput[] =>
  state.rows
    .filter(
      (row) =>
        row.checked &&
        row.startPage !== null &&
        Number.isSafeInteger(row.startPage),
    )
    .map((row) => ({
      title: displayTitle(row, keepCapitalization).trim(),
      start_page: row.startPage as number,
      children: [],
    }));
