import type { DndContextProps } from "@dnd-kit/core";
import type { SortableContextProps } from "@dnd-kit/sortable";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { Toaster } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import FileChaptersSection from "@/components/files/FileChaptersSection";
import { API } from "@/libraries/api";
import type { RecognitionStatus } from "@/libraries/textRecognition";
import { ALL_PERMISSIONS, setAuth } from "@/testing/auth";
import { holdDialogExitAnimation } from "@/testing/dialogExitAnimation";
import type {
  ChapterInput,
  File,
  ParseTOCPagesPayload,
  ParseTOCPagesResponse,
  TOCPageLine,
  TOCPageRow,
} from "@/types";

import TOCPageDialog from "./TOCPageDialog";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));
setAuth({ permissions: ALL_PERMISSIONS });

// Recognition is mocked at its boundary: the tests hold each stage open to
// see what the dialog says, then hand back lines.
const recognition = vi.hoisted(() => ({ recognizePage: vi.fn() }));
vi.mock("@/libraries/textRecognition", async (importActual) => ({
  ...(await importActual<typeof import("@/libraries/textRecognition")>()),
  recognizePage: recognition.recognizePage,
}));

// Capture the drag handlers and the rows' ids so a test can finish a drag
// directly; jsdom has no layout for dnd-kit's sensors to work with.
let dnd: DndContextProps;
let sortableIds: SortableContextProps["items"] = [];
vi.mock("@dnd-kit/core", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@dnd-kit/core")>();
  return {
    ...actual,
    DndContext: (props: DndContextProps) => {
      dnd = props;
      return <>{props.children}</>;
    },
  };
});
vi.mock("@dnd-kit/sortable", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@dnd-kit/sortable")>();
  return {
    ...actual,
    SortableContext: (props: SortableContextProps) => {
      sortableIds = props.items;
      return <>{props.children}</>;
    },
  };
});

/** Drags row `from` onto row `to`, both counted from 1 as shown. */
const dragRow = (from: number, to: number) =>
  act(() =>
    dnd.onDragEnd?.({
      active: { id: sortableIds[from - 1] },
      over: { id: sortableIds[to - 1] },
    } as Parameters<NonNullable<DndContextProps["onDragEnd"]>>[0]),
  );

const deferred = () => {
  let resolve: () => void = () => {};
  const promise = new Promise<void>((r) => (resolve = r));
  return { promise, resolve };
};

const LINES: TOCPageLine[] = [
  {
    text: "THE STORM 1",
    box: { left: 0.1, top: 0.1, right: 0.9, bottom: 0.13 },
  },
];

/** Recognition that loads and reads at once. */
const recognizeAtOnce = () =>
  recognition.recognizePage.mockImplementation(
    async (_url: string, onStatus: (s: RecognitionStatus) => void) => {
      onStatus("reading");
      return LINES;
    },
  );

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

// The table of contents page is page 3 (index 2), so Printed page 1 starts on
// page 4.
const FIRST_PAGE_ROWS = [
  row("Part One", null, null, { flags: ["no_page"] }),
  row("THE STORM", 1, 3, {
    title_case: "The Storm",
    lines: [{ page: 2, index: 0 }],
  }),
  row("Ashes", 10, 12),
  row("Smoke", 20, 22),
];

/** A Cover or Table of Contents row, as the server sends it first. */
const front = (title: string, startPage: number): TOCPageRow => ({
  title,
  start_page: startPage,
  checked: true,
  flags: [],
  lines: [],
  front_matter: true,
});

const requests: ParseTOCPagesPayload[] = [];
// When set, the route calls a page read only once unclear.
let firstReadUnclear = false;
// The pages of a PDF the route reads from their text layer when sent
// without lines; any other page sent without lines needs recognition.
let textLayerPages = new Set<number>();

/** The lines the route reads from a text layer. */
const TEXT_LAYER_LINES: TOCPageLine[] = [
  {
    text: "THE STORM ........ 1",
    box: { left: 0.1, top: 0.1, right: 0.9, bottom: 0.12 },
  },
  {
    text: "Ashes ........ 10",
    box: { left: 0.1, top: 0.15, right: 0.9, bottom: 0.17 },
  },
];

const mockRoute = () =>
  vi
    .spyOn(API, "request")
    .mockImplementation(
      async (method: string, path: string, body?: unknown) => {
        if (method === "POST" && path.endsWith("/from-toc-pages")) {
          const payload = body as ParseTOCPagesPayload;
          requests.push(payload);
          const response: ParseTOCPagesResponse = {
            pages: payload.pages.map((p) =>
              p.lines
                ? {
                    page: p.page,
                    source: "client",
                    unclear: firstReadUnclear && !p.alternate_lines,
                    alternate_used: !!p.alternate_lines,
                  }
                : textLayerPages.has(p.page)
                  ? {
                      page: p.page,
                      source: "text_layer",
                      unclear: false,
                      alternate_used: false,
                      lines: TEXT_LAYER_LINES,
                    }
                  : {
                      page: p.page,
                      source: "needs_recognition",
                      unclear: false,
                      alternate_used: false,
                    },
            ),
            // The table of contents page is page 3, after the cover. Each
            // table of contents page added moves the offset on by a page.
            rows: [
              front("Cover", 0),
              front("Table of Contents", payload.pages[0].page),
              ...(payload.pages.length > 1
                ? [
                    ...FIRST_PAGE_ROWS.map((r) => ({
                      ...r,
                      start_page:
                        r.start_page === undefined
                          ? undefined
                          : r.start_page + 1,
                    })),
                    row("Embers", 30, 33),
                  ]
                : payload.pages[0].lines?.length ||
                    (!payload.pages[0].lines &&
                      textLayerPages.has(payload.pages[0].page))
                  ? FIRST_PAGE_ROWS
                  : []),
            ],
            page_offset: 2 + payload.pages.length,
            page_offset_source: "after_toc_pages",
            spread_pages: [],
            skipped_lines: [],
          };
          return response;
        }
        if (method === "GET" && path.endsWith("/chapters")) {
          return [
            { id: 1, file_id: 42, title: "Old", start_page: 0, children: [] },
          ];
        }
        throw new Error(`unexpected ${method} ${path}`);
      },
    );

const cbz = (overrides: Partial<File> = {}) =>
  ({
    id: 42,
    book_id: 7,
    library_id: 1,
    file_type: "cbz",
    file_role: "main",
    page_count: 40,
    updated_at: "2026-01-01T00:00:00Z",
    ...overrides,
  }) as File;

const createUser = () =>
  userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

const renderWithClient = (ui: React.ReactElement) =>
  render(
    <QueryClientProvider
      client={
        new QueryClient({
          defaultOptions: {
            queries: { retry: false },
            mutations: { retry: false },
          },
        })
      }
    >
      {ui}
    </QueryClientProvider>,
  );

const renderDialog = (props: { file?: File } = {}) => {
  const onApply = vi.fn<(chapters: ChapterInput[]) => void>();
  const onOpenChange = vi.fn();
  renderWithClient(
    <TOCPageDialog
      file={props.file ?? cbz()}
      hasChanges={false}
      onApply={onApply}
      onOpenChange={onOpenChange}
      open
    />,
  );
  return { onApply, onOpenChange };
};

const readPageThree = async (user: ReturnType<typeof createUser>) => {
  await user.click(screen.getByRole("button", { name: "Page 3" }));
  await user.click(screen.getByRole("button", { name: "Read this page" }));
  await screen.findByRole("list", { name: "Chapter rows" });
};

const offset = () =>
  (screen.getByLabelText("Page offset in pages") as HTMLInputElement).value;

const startLabel = (n: number) =>
  screen
    .getByRole("button", { name: new RegExp(`^Row ${n} starts on page`) })
    .getAttribute("aria-label");

const titleOf = (n: number) =>
  (screen.getByLabelText(`Title of row ${n}`) as HTMLInputElement).value;

beforeEach(() => {
  vi.restoreAllMocks();
  recognition.recognizePage.mockReset();
  requests.length = 0;
  firstReadUnclear = false;
  textLayerPages = new Set();
  mockRoute();
});

describe("TOCPageDialog", () => {
  it("picks a page, confirms it larger, then says it's loading and reading", async () => {
    const user = createUser();
    const loaded = deferred();
    const read = deferred();
    recognition.recognizePage.mockImplementation(
      async (_url: string, onStatus: (s: RecognitionStatus) => void) => {
        onStatus("loading");
        await loaded.promise;
        onStatus("reading");
        await read.promise;
        return LINES;
      },
    );
    renderDialog();

    await user.click(screen.getByRole("button", { name: "Page 3" }));
    expect(screen.getByRole("img", { name: "Page 3" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Read this page" }));

    expect(
      await screen.findByText("Loading text recognition..."),
    ).toBeInTheDocument();
    loaded.resolve();
    expect(await screen.findByText("Reading page 3...")).toBeInTheDocument();
    read.resolve();

    await screen.findByRole("list", { name: "Chapter rows" });
    expect(recognition.recognizePage.mock.calls[0][0]).toContain(
      "/books/files/42/page/2",
    );
    expect(requests[0]).toEqual({ pages: [{ page: 2, lines: LINES }] });
    expect(startLabel(4)).toBe("Row 4 starts on page 4. Pick another");
    expect(screen.getByText("No page")).toBeInTheDocument();
    // Each row shows a thumbnail of the page it starts on.
    const thumbnail = screen
      .getByRole("button", { name: /^Row 5 starts on page 13/ })
      .querySelector("img");
    expect(thumbnail?.getAttribute("src")).toContain("/books/files/42/page/12");
  });

  it("reads a born-digital PDF's page from its text layer, with no recognition", async () => {
    const user = createUser();
    textLayerPages = new Set([2]);
    renderDialog({ file: cbz({ file_type: "pdf" }) });
    await readPageThree(user);

    expect(recognition.recognizePage).not.toHaveBeenCalled();
    expect(screen.queryByText("Loading text recognition...")).toBeNull();
    expect(requests).toEqual([{ pages: [{ page: 2 }] }]);
    expect(titleOf(4)).toBe("The Storm");
    // The lines the server read are outlined on the page.
    expect(
      screen
        .getAllByTestId("toc-line-outline")
        .map((o) => o.getAttribute("data-text")),
    ).toEqual(["THE STORM ........ 1", "Ashes ........ 10"]);

    // The next page is read from its text layer too, the first sent again
    // without lines for the server to read.
    textLayerPages = new Set([2, 3]);
    await user.click(screen.getByRole("button", { name: "Add next page" }));
    await waitFor(() => expect(requests).toHaveLength(2));
    expect(requests[1]).toEqual({ pages: [{ page: 2 }, { page: 3 }] });
    expect(recognition.recognizePage).not.toHaveBeenCalled();
  });

  it("reads a scanned PDF's page with recognition once the server says it needs it", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog({ file: cbz({ file_type: "pdf" }) });
    await readPageThree(user);

    expect(recognition.recognizePage).toHaveBeenCalledTimes(1);
    expect(requests).toEqual([
      { pages: [{ page: 2 }] },
      { pages: [{ page: 2, lines: LINES }] },
    ]);
    expect(titleOf(4)).toBe("The Storm");
  });

  it("reads a PDF's text layer in a language recognition doesn't read", async () => {
    const user = createUser();
    textLayerPages = new Set([2]);
    renderDialog({ file: cbz({ file_type: "pdf", language: "ja" }) });
    await user.click(screen.getByRole("button", { name: "Page 3" }));
    // Whether the page has text isn't known until it's read, so the larger
    // view doesn't warn about recognition.
    expect(screen.queryByText(/only reads English/)).toBeNull();
    await user.click(screen.getByRole("button", { name: "Read this page" }));
    await screen.findByRole("list", { name: "Chapter rows" });

    expect(recognition.recognizePage).not.toHaveBeenCalled();
    expect(titleOf(4)).toBe("The Storm");
    expect(
      screen.queryByText(/Text recognition only reads English/),
    ).toBeNull();
  });

  it("opens the empty grid for a scanned PDF in a language recognition doesn't read", async () => {
    const user = createUser();
    renderDialog({ file: cbz({ file_type: "pdf", language: "ja" }) });
    await user.click(screen.getByRole("button", { name: "Page 3" }));
    await user.click(screen.getByRole("button", { name: "Read this page" }));
    await screen.findByRole("list", { name: "Chapter rows" });

    expect(recognition.recognizePage).not.toHaveBeenCalled();
    expect(requests).toEqual([
      { pages: [{ page: 2 }] },
      { pages: [{ page: 2, lines: [] }] },
    ]);
    expect(
      screen.getByText(/Text recognition only reads English/),
    ).toBeInTheDocument();
  });

  it("sends the area dragged over a PDF's page for the server to read", async () => {
    const user = createUser();
    textLayerPages = new Set([2]);
    renderDialog({ file: cbz({ file_type: "pdf" }) });
    await user.click(screen.getByRole("button", { name: "Page 3" }));

    const frame = screen.getByTestId("toc-area-select");
    frame.getBoundingClientRect = () =>
      ({ left: 0, top: 0, width: 200, height: 400 }) as DOMRect;
    fireEvent.pointerDown(frame, { button: 0, clientX: 20, clientY: 40 });
    fireEvent.pointerMove(frame, { clientX: 180, clientY: 200 });
    fireEvent.pointerUp(frame);
    await user.click(screen.getByRole("button", { name: "Read this area" }));
    await screen.findByRole("list", { name: "Chapter rows" });

    expect(requests).toEqual([
      {
        pages: [
          { page: 2, area: { left: 0.1, top: 0.1, right: 0.9, bottom: 0.5 } },
        ],
      },
    ]);
  });

  it("moves every row with the offset control", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await readPageThree(user);

    expect(offset()).toBe("3");
    await user.click(
      screen.getByRole("button", { name: "Move every row forward a page" }),
    );

    expect(offset()).toBe("4");
    expect(startLabel(4)).toBe("Row 4 starts on page 5. Pick another");
    expect(startLabel(6)).toBe("Row 6 starts on page 24. Pick another");

    const input = screen.getByLabelText("Page offset in pages");
    await user.clear(input);
    await user.type(input, "7");
    expect(startLabel(4)).toBe("Row 4 starts on page 8. Pick another");
  });

  it("moves every row from the first checked row, and the rest from a later one", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await readPageThree(user);

    await user.click(screen.getByRole("button", { name: /^Row 4 starts on/ }));
    await user.click(screen.getByRole("button", { name: "Next page" }));
    await user.click(screen.getByRole("button", { name: "Select Page 5" }));

    expect(offset()).toBe("4");
    expect(startLabel(4)).toBe("Row 4 starts on page 5. Pick another");
    expect(startLabel(5)).toBe("Row 5 starts on page 14. Pick another");
    expect(startLabel(6)).toBe("Row 6 starts on page 24. Pick another");

    await user.click(screen.getByRole("button", { name: /^Row 5 starts on/ }));
    await user.click(screen.getByRole("button", { name: "Next page" }));
    await user.click(screen.getByRole("button", { name: "Select Page 15" }));

    expect(offset()).toBe("4");
    expect(startLabel(4)).toBe("Row 4 starts on page 5. Pick another");
    expect(startLabel(5)).toBe("Row 5 starts on page 15. Pick another");
    expect(startLabel(6)).toBe("Row 6 starts on page 25. Pick another");
  });

  it("recomputes the start page from an edited Printed page", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await readPageThree(user);

    const printed = screen.getByLabelText("Printed page of row 5");
    await user.clear(printed);
    await user.type(printed, "11");

    expect(startLabel(5)).toBe("Row 5 starts on page 14. Pick another");
  });

  it("unchecks rows, adds one, and applies the checked rows", async () => {
    const user = createUser();
    recognizeAtOnce();
    const { onApply, onOpenChange } = renderDialog();
    await readPageThree(user);

    await user.click(screen.getByRole("checkbox", { name: "Include row 6" }));
    await user.click(screen.getByRole("button", { name: "Add row" }));
    await user.type(screen.getByLabelText("Title of row 7"), "Embers");
    await user.type(screen.getByLabelText("Printed page of row 7"), "30");
    await user.click(screen.getByRole("button", { name: "Apply" }));

    expect(onApply).toHaveBeenCalledWith([
      { title: "Cover", start_page: 0, children: [] },
      { title: "Table of Contents", start_page: 2, children: [] },
      { title: "The Storm", start_page: 3, children: [] },
      { title: "Ashes", start_page: 12, children: [] },
      { title: "Embers", start_page: 32, children: [] },
    ]);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("keeps the original capitalization when asked", async () => {
    const user = createUser();
    recognizeAtOnce();
    const { onApply } = renderDialog();
    await readPageThree(user);

    expect(titleOf(4)).toBe("The Storm");
    await user.click(
      screen.getByRole("checkbox", { name: "Keep original capitalization" }),
    );
    expect(titleOf(4)).toBe("THE STORM");

    await user.click(screen.getByRole("button", { name: "Apply" }));
    expect(onApply.mock.calls[0][0][2].title).toBe("THE STORM");
  });

  it("reads the next page and adds its rows after the first page's", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await readPageThree(user);
    await user.clear(screen.getByLabelText("Title of row 5"));
    await user.type(screen.getByLabelText("Title of row 5"), "Ash");

    await user.click(screen.getByRole("button", { name: "Add next page" }));

    await waitFor(() =>
      expect(screen.getByLabelText("Title of row 7")).toBeInTheDocument(),
    );
    expect(recognition.recognizePage.mock.calls[1][0]).toContain(
      "/books/files/42/page/3",
    );
    expect(requests[1]).toEqual({
      pages: [
        { page: 2, lines: LINES },
        { page: 3, lines: LINES },
      ],
    });
    expect(titleOf(5)).toBe("Ash");
    expect(titleOf(7)).toBe("Embers");
    // The second table of contents page moves every row on a page, kept rows
    // too.
    expect(offset()).toBe("4");
    expect(startLabel(4)).toBe("Row 4 starts on page 5. Pick another");
    expect(startLabel(7)).toBe("Row 7 starts on page 34. Pick another");
    expect(
      screen.getByRole("img", { name: "Table of contents page 4" }),
    ).toBeInTheDocument();
  });

  it("opens the empty grid for a File in a language recognition doesn't read", async () => {
    const user = createUser();
    const { onApply } = renderDialog({ file: cbz({ language: "ja" }) });

    await user.click(screen.getByRole("button", { name: "Page 3" }));
    await user.click(screen.getByRole("button", { name: "Use this page" }));
    await screen.findByRole("list", { name: "Chapter rows" });

    expect(recognition.recognizePage).not.toHaveBeenCalled();
    expect(requests[0]).toEqual({ pages: [{ page: 2, lines: [] }] });
    expect(
      screen.getByText(/Text recognition only reads English/),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("img", { name: "Table of contents page 3" }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Add row" }));
    await user.type(screen.getByLabelText("Title of row 3"), "第一章");
    await user.type(screen.getByLabelText("Printed page of row 3"), "1");
    await user.click(screen.getByRole("button", { name: "Apply" }));
    expect(onApply).toHaveBeenCalledWith([
      { title: "Cover", start_page: 0, children: [] },
      { title: "Table of Contents", start_page: 2, children: [] },
      { title: "第一章", start_page: 3, children: [] },
    ]);
  });

  it("opens the empty grid when recognition finds nothing", async () => {
    const user = createUser();
    recognition.recognizePage.mockResolvedValue([]);
    renderDialog();
    await readPageThree(user);

    expect(
      screen.getByText(/No text was found on this page/),
    ).toBeInTheDocument();
    // Only the front matter rows are there.
    expect(
      screen
        .getAllByRole("textbox", { name: /^Title of row/ })
        .map((input) => (input as HTMLInputElement).value),
    ).toEqual(["Cover", "Table of Contents"]);
  });

  it("blocks Apply on a row past the File's last page until it's unchecked", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await readPageThree(user);

    const printed = screen.getByLabelText("Printed page of row 6");
    await user.clear(printed);
    await user.type(printed, "40");

    expect(screen.getByText("Past the last page")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Apply" })).toBeDisabled();

    await user.click(screen.getByRole("checkbox", { name: "Include row 6" }));
    expect(screen.getByRole("button", { name: "Apply" })).toBeEnabled();
  });

  it("warns before applying flagged rows", async () => {
    const user = createUser();
    recognizeAtOnce();
    const { onApply } = renderDialog();
    await readPageThree(user);
    await user.click(screen.getByRole("checkbox", { name: "Include row 3" }));
    await user.click(
      screen.getByRole("button", { name: /^Pick the start page of row 3/ }),
    );
    await user.click(screen.getByRole("button", { name: "Select Page 1" }));

    await user.click(screen.getByRole("button", { name: "Apply" }));
    expect(onApply).not.toHaveBeenCalled();
    expect(
      screen.getByText(/Some checked rows are flagged/),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Apply anyway" }));
    expect(onApply.mock.calls[0][0][2]).toEqual({
      title: "Part One",
      start_page: 0,
      children: [],
    });
  });

  it("applies into the chapter editor as an unsaved change", async () => {
    const user = createUser();
    recognizeAtOnce();
    const request = vi.mocked(API.request);
    renderWithClient(
      <MemoryRouter>
        <FileChaptersSection
          canEdit
          file={cbz()}
          onActionStateChange={vi.fn()}
        />
      </MemoryRouter>,
    );

    await user.click(
      await screen.findByRole("button", { name: "Use table of contents page" }),
    );
    await readPageThree(user);
    await user.click(screen.getByRole("button", { name: "Apply" }));

    expect(
      await screen.findByRole("heading", { name: "Editing chapters" }),
    ).toBeInTheDocument();
    expect(screen.getByDisplayValue("The Storm")).toBeInTheDocument();
    expect(screen.getByDisplayValue("Smoke")).toBeInTheDocument();
    expect(screen.queryByDisplayValue("Old")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
    expect(request.mock.calls.some(([method]) => method === "PUT")).toBe(false);

    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(await screen.findByText("Old")).toBeInTheDocument();
  });

  it("doesn't warn about the chapters it applies while it closes", async () => {
    const user = createUser();
    recognizeAtOnce();
    holdDialogExitAnimation();
    renderWithClient(
      <MemoryRouter>
        <FileChaptersSection
          canEdit
          file={cbz()}
          onActionStateChange={vi.fn()}
        />
      </MemoryRouter>,
    );

    await user.click(
      await screen.findByRole("button", {
        name: "Use table of contents page",
      }),
    );
    await readPageThree(user);
    await user.click(screen.getByRole("button", { name: "Apply" }));

    // The page behind stays hidden from roles until the dialog unmounts.
    expect(await screen.findByText("Editing chapters")).toBeInTheDocument();
    expect(
      screen.getByText("Chapters from a table of contents page"),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("Unsaved changes will be overwritten"),
    ).not.toBeInTheDocument();
  });

  it("warns about the unsaved chapters from an earlier Apply when reopened", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderWithClient(
      <MemoryRouter>
        <FileChaptersSection
          canEdit
          file={cbz()}
          onActionStateChange={vi.fn()}
        />
      </MemoryRouter>,
    );
    const openDialog = async () => {
      await user.click(
        await screen.findByRole("button", {
          name: "Use table of contents page",
        }),
      );
      await readPageThree(user);
    };

    await openDialog();
    expect(
      screen.queryByText("Unsaved changes will be overwritten"),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Apply" }));
    await screen.findByRole("heading", { name: "Editing chapters" });

    await openDialog();
    expect(
      screen.getByText("Unsaved changes will be overwritten"),
    ).toBeInTheDocument();
  });

  it("shows Demo Mode's refusal once, as the toast", async () => {
    const user = createUser();
    recognizeAtOnce();
    vi.mocked(API.request).mockRestore();
    vi.stubGlobal("__APP_VERSION__", "test");
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      Response.json(
        {
          error: {
            code: "demo_mode",
            message: "This action is unavailable in the demo.",
          },
        },
        { status: 403 },
      ),
    );
    renderWithClient(
      <>
        <TOCPageDialog
          file={cbz()}
          hasChanges={false}
          onApply={vi.fn()}
          onOpenChange={vi.fn()}
          open
        />
        <Toaster />
      </>,
    );

    await user.click(screen.getByRole("button", { name: "Page 3" }));
    await user.click(screen.getByRole("button", { name: "Read this page" }));

    expect(
      await screen.findByText("This action is unavailable in the demo."),
    ).toBeInTheDocument();
    expect(
      screen.getAllByText("This action is unavailable in the demo."),
    ).toHaveLength(1);
    expect(
      screen.queryByText("Couldn't read the page"),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Read this page" }),
    ).toBeInTheDocument();
    vi.unstubAllGlobals();
  });

  it("reads an unclear page a second way and sends both readings", async () => {
    const user = createUser();
    const SPARSE: TOCPageLine[] = [
      {
        text: "Ashes 10",
        box: { left: 0.1, top: 0.2, right: 0.9, bottom: 0.23 },
      },
    ];
    recognition.recognizePage.mockImplementation(
      async (
        _url: string,
        onStatus: (s: RecognitionStatus) => void,
        layout?: string,
      ) => {
        onStatus("reading");
        return layout === "sparse" ? SPARSE : LINES;
      },
    );
    firstReadUnclear = true;
    renderDialog();
    await readPageThree(user);

    expect(recognition.recognizePage.mock.calls.map((c) => c[2])).toEqual([
      "column",
      "sparse",
    ]);
    expect(requests).toEqual([
      { pages: [{ page: 2, lines: LINES }] },
      { pages: [{ page: 2, lines: LINES, alternate_lines: SPARSE }] },
    ]);

    // Add next page keeps sending both readings of the first page.
    await user.click(screen.getByRole("button", { name: "Add next page" }));
    await waitFor(() => expect(requests).toHaveLength(4));
    expect(requests[3].pages[0]).toEqual({
      page: 2,
      lines: LINES,
      alternate_lines: SPARSE,
    });
  });

  it("outlines the lines recognition read on the page", async () => {
    const user = createUser();
    const SPARSE: TOCPageLine[] = [
      {
        text: "Ashes 10",
        box: { left: 0.1, top: 0.2, right: 0.6, bottom: 0.25 },
      },
      {
        text: "Smoke 20",
        box: { left: 0.1, top: 0.3, right: 0.5, bottom: 0.35 },
      },
    ];
    recognition.recognizePage.mockImplementation(
      async (
        _url: string,
        onStatus: (s: RecognitionStatus) => void,
        layout?: string,
      ) => {
        onStatus("reading");
        return layout === "sparse" ? SPARSE : LINES;
      },
    );
    firstReadUnclear = true;
    renderDialog();
    await readPageThree(user);

    // The server kept the second reading, so its lines are outlined.
    const outlines = screen.getAllByTestId("toc-line-outline");
    expect(outlines).toHaveLength(2);
    expect(outlines[0]).toHaveAttribute("data-text", "Ashes 10");
    // Two pixels past the line on every side.
    expect(outlines[0].style.left).toBe("calc(10% - 2px)");
    expect(outlines[0].style.width).toBe("calc(50% + 4px)");
  });

  it("removes a row", async () => {
    const user = createUser();
    recognizeAtOnce();
    const { onApply } = renderDialog();
    await readPageThree(user);

    await user.click(screen.getByRole("button", { name: "Remove row 3" }));
    expect(titleOf(3)).toBe("The Storm");
    expect(screen.queryByLabelText("Title of row 6")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Apply" }));
    // The Cover, the Table of Contents, and the three chapters left.
    expect(onApply.mock.calls[0][0]).toHaveLength(5);
  });

  it("drags a row added at the end to where it goes", async () => {
    const user = createUser();
    recognizeAtOnce();
    const { onApply } = renderDialog();
    await readPageThree(user);

    await user.click(screen.getByRole("button", { name: "Add row" }));
    expect(screen.getByLabelText("Title of row 7")).toHaveFocus();
    await user.keyboard("Cinders");
    await user.type(screen.getByLabelText("Printed page of row 7"), "15");
    expect(screen.getByText("Goes backward")).toBeInTheDocument();

    dragRow(7, 6);
    expect(titleOf(6)).toBe("Cinders");
    expect(screen.queryByText("Goes backward")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Apply" }));
    expect(onApply.mock.calls[0][0].map((chapter) => chapter.title)).toEqual([
      "Cover",
      "Table of Contents",
      "The Storm",
      "Ashes",
      "Cinders",
      "Smoke",
    ]);
  });

  it("shows no Printed page for the Cover and the Table of Contents", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await readPageThree(user);

    expect(screen.getByLabelText("Printed page of row 1")).toHaveValue("");
    expect(screen.getByLabelText("Printed page of row 1")).toHaveAttribute(
      "placeholder",
      "None",
    );
    expect(startLabel(1)).toBe("Row 1 starts on page 1. Pick another");
  });

  it("reads only the area dragged over, and keeps it to read again", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await user.click(screen.getByRole("button", { name: "Page 3" }));

    const frame = screen.getByTestId("toc-area-select");
    frame.getBoundingClientRect = () =>
      ({ left: 0, top: 0, width: 200, height: 400 }) as DOMRect;
    fireEvent.pointerDown(frame, { button: 0, clientX: 20, clientY: 40 });
    fireEvent.pointerMove(frame, { clientX: 180, clientY: 200 });
    fireEvent.pointerUp(frame);
    await user.click(screen.getByRole("button", { name: "Read this area" }));
    await screen.findByRole("list", { name: "Chapter rows" });

    const area = { left: 0.1, top: 0.1, right: 0.9, bottom: 0.5 };
    expect(recognition.recognizePage.mock.calls[0][3]).toEqual(area);

    // Read again goes back to the page with the area still drawn.
    await user.click(screen.getByRole("button", { name: "Read again" }));
    expect(screen.getByTestId("toc-area")).toBeInTheDocument();
    await user.click(
      screen.getByRole("button", { name: "Read the whole page" }),
    );
    await user.click(screen.getByRole("button", { name: "Read this page" }));
    await screen.findByRole("list", { name: "Chapter rows" });
    expect(
      recognition.recognizePage.mock.calls[
        recognition.recognizePage.mock.calls.length - 1
      ][3],
    ).toBeNull();
  });

  it("zooms in on a table of contents page", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await readPageThree(user);

    await user.click(screen.getByRole("button", { name: "Zoom in on page 3" }));
    const zoom = await screen.findByRole("dialog", {
      name: "Table of contents page 3",
    });
    const image = within(zoom).getByRole("img", {
      name: "Table of contents page 3",
    });
    // The whole page, not a thumbnail.
    expect(image.getAttribute("src")).not.toContain("size=");
  });

  it("explains a flag in its tooltip", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await readPageThree(user);

    await user.hover(screen.getByText("No page"));
    expect(
      await screen.findByRole("tooltip", { name: /No page number was read/ }),
    ).toBeInTheDocument();
  });

  it("takes a removed row's outline off the page", async () => {
    const user = createUser();
    recognizeAtOnce();
    renderDialog();
    await readPageThree(user);

    const outline = () => screen.queryAllByTestId("toc-line-outline");
    expect(outline()).toHaveLength(1);
    expect(outline()[0]).toHaveAttribute("data-row", "checked");

    await user.click(screen.getByRole("checkbox", { name: "Include row 4" }));
    expect(outline()[0]).toHaveAttribute("data-row", "unchecked");

    await user.click(screen.getByRole("button", { name: "Remove row 4" }));
    expect(outline()).toHaveLength(0);
  });
});
