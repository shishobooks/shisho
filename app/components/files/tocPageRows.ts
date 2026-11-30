import {
  TOCPageRowFlagGoesBackward,
  type ChapterInput,
  type ParseTOCPagesResponse,
  type TOCPageLineRef,
  type TOCPageRow,
  type TOCPageRowFlag,
} from "@/types";

/**
 * The rows of the Use table of contents page review grid, and the moves the
 * user makes on them. The server parses the rows and suggests where each
 * starts; every move after that happens here.
 *
 * A row with a Printed page starts on its Printed page plus its own Page
 * offset. That sum is a position in the File, counted from 1 as page
 * numbers are shown, with a spread (two printed pages stored as one) taking
 * two positions; start pages here count pages from 0. Every row's offset
 * starts as the dialog's, and picking a start page for a later row moves
 * that row's offset and the offsets after it, for an unnumbered insert
 * partway through the book.
 */

/** Converts between a File's 0-indexed pages and printed positions. */
export interface PageMap {
  /** The position of a page's first printed page. */
  position: (page: number) => number;
  /** The page that holds a position, negative before the first page. */
  page: (position: number) => number;
}

/**
 * The positions of a File's `pageCount` pages, each of `spreads` taking
 * two. Past either end every position is a page of its own. It matches the
 * server's tocpage.PageMap.
 */
export const pageMap = (pageCount: number, spreads: number[]): PageMap => {
  const wide = new Set(spreads);
  // starts[i] is page i's first position; starts[pageCount] is the one
  // after the last page.
  const starts = [1];
  for (let i = 0; i < pageCount; i++) {
    starts.push(starts[i] + (wide.has(i) ? 2 : 1));
  }
  return {
    position: (page) => {
      if (page < 0) return starts[0] + page;
      if (page > pageCount) return starts[pageCount] + page - pageCount;
      return starts[page];
    },
    page: (position) => {
      if (position < starts[0]) return position - starts[0];
      if (position >= starts[pageCount]) {
        return pageCount + position - starts[pageCount];
      }
      let low = 0;
      let high = pageCount - 1;
      // The last page whose first position is at or before position.
      while (low < high) {
        const middle = Math.ceil((low + high) / 2);
        if (starts[middle] <= position) low = middle;
        else high = middle - 1;
      }
      return low;
    },
  };
};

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
  /**
   * A front matter row, the Cover or the Table of Contents, which starts
   * on its own page and doesn't move with the chapters.
   */
  fixed?: boolean;
  /** Whether the user dragged the row, so it stays where they put it. */
  dragged?: boolean;
  /** The server row it came from, so Add next page keeps the user's edits. */
  source?: { index: number; title: string; printedPage?: string };
}

export interface ReviewState {
  rows: ReviewRow[];
  /** How many pages the File has. */
  pageCount: number;
  /** The File's pages, with the spreads the server last found. */
  pages: PageMap;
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
  /**
   * Lines the server left out of every row, as a chapter's label or
   * artwork read as text, which the page doesn't outline.
   */
  skippedLines: TOCPageLineRef[];
}

/** Why a checked row can't be applied, or null when it can. */
export type RowProblem = "past_end" | "before_start" | "no_start_page";

let keyCounter = 0;
const nextKey = () => `row-${++keyCounter}`;

const printedNumber = (printedPage: string): number | null =>
  /^\d+$/.test(printedPage.trim()) ? Number(printedPage.trim()) : null;

/**
 * A server row's own offset. A row a PDF's page labels placed can start off
 * the response's offset, as one past an unnumbered insert, so it keeps the
 * offset that lands it where it starts and moves from there.
 */
const serverRowOffset = (
  row: TOCPageRow,
  offset: number,
  pages: PageMap,
): number => {
  const number = row.printed_page_number ?? null;
  const start = row.start_page ?? null;
  return number !== null &&
    start !== null &&
    pages.page(number + offset) !== start
    ? pages.position(start) - number
    : offset;
};

const fromServerRow = (
  row: TOCPageRow,
  index: number,
  offset: number,
  pages: PageMap,
): ReviewRow => {
  const number = row.printed_page_number ?? null;
  return {
    key: nextKey(),
    checked: row.checked,
    title: row.title,
    titleCase: row.title_case ?? undefined,
    printedPage:
      number !== null ? String(number) : (row.printed_page ?? "").trim(),
    offset: serverRowOffset(row, offset, pages),
    startPage:
      row.start_page ?? (number !== null ? pages.page(number + offset) : null),
    flags: row.flags,
    lines: row.lines ?? [],
    fixed: row.front_matter || undefined,
    // The server sends null for a row with no Printed page.
    source: {
      index,
      title: row.title,
      printedPage: row.printed_page ?? undefined,
    },
  };
};

/** The review of a File of `pageCount` pages, from the server's response. */
export const fromResponse = (
  response: ParseTOCPagesResponse,
  pageCount: number,
): ReviewState => {
  const pages = pageMap(pageCount, response.spread_pages ?? []);
  return {
    rows: response.rows.map((row, i) =>
      fromServerRow(row, i, response.page_offset, pages),
    ),
    pageCount,
    pages,
    offset: response.page_offset,
    serverOffset: response.page_offset,
    moved: false,
    removed: [],
    removedLines: [],
    skippedLines: response.skipped_lines ?? [],
  };
};

/**
 * The position a row starts at: its Printed page plus its offset, or for a
 * row with no Printed page, its start page's position.
 */
const rowPosition = (row: ReviewRow, pages: PageMap): number | null => {
  const number = printedNumber(row.printedPage);
  if (number !== null) return number + row.offset;
  return row.startPage === null ? null : pages.position(row.startPage);
};

/**
 * Moves a row by `by` positions. A front matter row stays put. A row with
 * no Printed page has only its start page, which moves `by` pages, so a
 * spread can't hold it in place.
 */
const shift = (row: ReviewRow, by: number, pages: PageMap): ReviewRow => {
  if (row.fixed) return row;
  const number = printedNumber(row.printedPage);
  return {
    ...row,
    offset: row.offset + by,
    startPage:
      row.startPage === null
        ? null
        : number === null
          ? row.startPage + by
          : pages.page(number + row.offset + by),
  };
};

/** Moves every row by `by` positions, as the offset control does. */
export const moveAll = (state: ReviewState, by: number): ReviewState =>
  by === 0
    ? state
    : {
        ...state,
        moved: true,
        offset: state.offset + by,
        rows: state.rows.map((row) => shift(row, by, state.pages)),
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
  if (row.fixed) {
    const rows = [...state.rows];
    rows[index] = { ...row, placed: true, startPage: page };
    return { ...state, rows };
  }
  if (row.startPage === null) {
    const number = printedNumber(row.printedPage);
    const rows = [...state.rows];
    rows[index] = {
      ...row,
      placed: true,
      startPage: page,
      offset:
        number === null ? row.offset : state.pages.position(page) - number,
    };
    return { ...state, moved: true, rows };
  }
  // A row on the second printed page of a spread is already on the page.
  if (page === row.startPage) return state;
  const by = state.pages.position(page) - (rowPosition(row, state.pages) ?? 0);
  const placed = (rows: ReviewRow[]) =>
    rows.map((r, i) =>
      i === index ? { ...r, placed: true, startPage: page } : r,
    );
  if (index === state.rows.findIndex((r) => r.checked && !r.fixed)) {
    const moved = moveAll(state, by);
    return { ...moved, rows: placed(moved.rows) };
  }
  return {
    ...state,
    moved: true,
    rows: placed(
      state.rows.map((r, i) => (i >= index ? shift(r, by, state.pages) : r)),
    ),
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
    // A front matter row given a Printed page is placed by it from now on.
    ...(row.fixed && number === null
      ? {}
      : {
          fixed: false,
          startPage:
            number === null ? null : state.pages.page(number + row.offset),
        }),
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

const emptyRow = (offset: number): ReviewRow => ({
  key: nextKey(),
  checked: true,
  title: "",
  printedPage: "",
  offset,
  startPage: null,
  flags: [],
  lines: [],
});

/** Adds an empty, checked row at the end, for one recognition missed. */
export const addRow = (state: ReviewState): ReviewState => ({
  ...state,
  rows: [...state.rows, emptyRow(state.offset)],
});

/**
 * Moves row `from` to `to`, for a row out of order, such as one added at
 * the end for a chapter recognition missed partway through. A row placed by
 * its Printed page takes the offset of the row now above it, so it lands as
 * the rows around it do; a row the user picked a start page for keeps it.
 */
export const moveRow = (
  state: ReviewState,
  from: number,
  to: number,
): ReviewState => {
  if (from === to) return state;
  const rows = [...state.rows];
  const [row] = rows.splice(from, 1);
  const above = rows
    .slice(0, to)
    .reverse()
    .find((r) => !r.fixed);
  let moved: ReviewRow = { ...row, dragged: true };
  if (!row.fixed && !row.placed) {
    const offset = above?.offset ?? state.offset;
    const number = printedNumber(row.printedPage);
    moved = {
      ...moved,
      offset,
      startPage:
        number === null ? row.startPage : state.pages.page(number + offset),
    };
  }
  rows.splice(to, 0, moved);
  return { ...state, rows };
};

/**
 * Takes the rows of a response that read one more table of contents page.
 * Rows the server returns unchanged keep what the user did to them, and
 * rows added by hand or dragged stay after the row they followed, or at the
 * end when it's gone. A title that wraps onto the new page comes back
 * longer, and keeps the title and start page the user gave it. The
 * server's offset grows with each page, and the rows follow it until the
 * user moves them; after that the start pages are the user's, and each new
 * row moves as far from where the server put it as the row before it did.
 * The rows are placed with the spreads the server found this time, which
 * can differ when it couldn't read the File's page sizes before.
 */
export const mergeResponse = (
  state: ReviewState,
  response: ParseTOCPagesResponse,
): ReviewState => {
  const grown = state.moved ? 0 : response.page_offset - state.serverOffset;
  // How far the user moved the row before from where the server put it,
  // which a new row after it takes too.
  let shifted = state.offset + grown - response.page_offset;
  const pages = pageMap(state.pageCount, response.spread_pages ?? []);
  const sameSource =
    (row: TOCPageRow, i: number) => (source?: ReviewRow["source"]) =>
      source?.index === i &&
      source.title === row.title &&
      source.printedPage === (row.printed_page ?? undefined);
  // A row with no page whose title the new page finished.
  const wrapsInto =
    (row: TOCPageRow, i: number) => (source?: ReviewRow["source"]) =>
      source?.index === i &&
      source.printedPage === undefined &&
      row.title.startsWith(source.title);
  // A row the user placed, or every row once they've moved them, keeps its
  // start page, even when the spreads changed; the rest follow the server.
  // A row with no page number that the server placed, as a Roman numeral
  // its PDF's page label names, stays on the server's page until the user
  // moves it or edits its Printed page, since the offset doesn't place it.
  const carry = (r: ReviewRow, server?: TOCPageRow): ReviewRow => {
    const number = printedNumber(r.printedPage);
    if (
      !state.moved &&
      !r.placed &&
      number === null &&
      server?.start_page !== undefined &&
      r.printedPage === (server.printed_page ?? "").trim()
    ) {
      return { ...r, offset: r.offset + grown, startPage: server.start_page };
    }
    if (!(state.moved || r.placed) || r.startPage === null) {
      return shift(r, grown, pages);
    }
    return number === null
      ? r
      : { ...r, offset: pages.position(r.startPage) - number };
  };
  // A dragged row's new version, placed after the row it followed.
  const draggedRows = new Map<string, ReviewRow>();
  // The lines of rows the user removed that came back finished.
  const removedLines: TOCPageLineRef[] = [];
  const rows = response.rows.flatMap((row, i) => {
    if (state.removed.some(sameSource(row, i))) return [];
    if (state.removed.some(wrapsInto(row, i))) {
      removedLines.push(...(row.lines ?? []));
      return [];
    }
    const kept = state.rows.find((r) => sameSource(row, i)(r.source));
    const wrapped = kept
      ? undefined
      : state.rows.find((r) => wrapsInto(row, i)(r.source));
    let next = kept
      ? { ...carry(kept, row), lines: row.lines ?? [] }
      : shift(
          fromServerRow(row, i, response.page_offset, pages),
          shifted,
          pages,
        );
    if (wrapped) {
      const number = printedNumber(next.printedPage);
      // A Printed page the user typed into the unfinished row stays.
      const typed =
        wrapped.printedPage.trim() !== "" ? carry(wrapped) : undefined;
      next = {
        ...next,
        // The same row, so rows anchored after it stay there.
        key: wrapped.key,
        dragged: wrapped.dragged,
        checked: wrapped.checked || next.checked,
        ...(wrapped.source && wrapped.title !== wrapped.source.title
          ? { title: wrapped.title, titleCase: undefined }
          : {}),
        ...(wrapped.placed && wrapped.startPage !== null
          ? {
              placed: true,
              startPage: wrapped.startPage,
              offset:
                number === null
                  ? next.offset
                  : pages.position(wrapped.startPage) - number,
            }
          : {}),
        ...(typed
          ? {
              printedPage: typed.printedPage,
              offset: typed.offset,
              startPage: typed.startPage,
              flags: typed.flags,
            }
          : {}),
      };
    }
    if (next.dragged) {
      draggedRows.set(next.key, next);
      return [];
    }
    // The Cover and the Table of Contents never give their offset to the
    // rows after them, even once the user gave one a Printed page.
    if (!row.front_matter) {
      shifted = next.offset - serverRowOffset(row, response.page_offset, pages);
    }
    return [next];
  });
  // Each row added by hand or dragged follows the nearest row above it that
  // wasn't. A dragged row the new response no longer has is gone.
  const placedByUser = (r: ReviewRow) => r.dragged || (!r.source && !r.fixed);
  const added = new Map<string | null, ReviewRow[]>();
  let anchor: string | null = null;
  for (const r of state.rows) {
    if (!placedByUser(r)) {
      anchor = r.key;
      continue;
    }
    const next = r.source ? draggedRows.get(r.key) : carry(r);
    if (next) added.set(anchor, [...(added.get(anchor) ?? []), next]);
  }
  const merged: ReviewRow[] = [...(added.get(null) ?? [])];
  added.delete(null);
  for (const r of rows) {
    merged.push(r, ...(added.get(r.key) ?? []));
    added.delete(r.key);
  }
  return {
    rows: [...merged, ...[...added.values()].flat()],
    pageCount: state.pageCount,
    pages,
    offset: state.offset + grown,
    serverOffset: response.page_offset,
    moved: state.moved,
    removed: state.removed,
    removedLines: [...state.removedLines, ...removedLines],
    skippedLines: response.skipped_lines ?? [],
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
