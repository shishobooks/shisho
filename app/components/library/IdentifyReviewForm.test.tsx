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
import {
  afterAll,
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";

import { Dialog } from "@/components/ui/dialog";
import type { PluginSearchResult } from "@/hooks/queries/plugins";
import { ALL_PERMISSIONS, setAuth } from "@/testing/auth";
import {
  DataSourceEPUBMetadata,
  DataSourceFilepath,
  DataSourceManual,
  FileRoleMain,
  FileTypeCBZ,
  FileTypeEPUB,
  FileTypeM4B,
  type Book,
  type File,
  type FileIdentifier,
} from "@/types";

import { reviewPayload, type IdentifyDraft } from "./identify-review";
import {
  identifierCollectionIntent,
  identifierEntryIntent,
} from "./identify-utils";
import { IdentifyReviewForm } from "./IdentifyReviewForm";

// The browser reports whether each entry, and the collection as a whole,
// equals the Plugin Proposal (ADR 0006). Comparison is a trimmed raw match.
describe("identifier source intents", () => {
  const proposal = [
    { type: "isbn_13", value: " 9780316769488 " },
    { type: "asin", value: "B01ABC1234" },
  ];

  it("marks an entry plugin only when its type and trimmed value match the proposal", () => {
    expect(
      identifierEntryIntent(
        { type: "isbn_13", value: "9780316769488" },
        proposal,
      ),
    ).toBe("plugin");
    expect(
      identifierEntryIntent({ type: "asin", value: "B02DEF5678" }, proposal),
    ).toBe("user");
    expect(
      identifierEntryIntent(
        { type: "goodreads", value: "9780316769488" },
        proposal,
      ),
    ).toBe("user");
  });

  it("marks the collection plugin only when it equals the proposal as a set", () => {
    expect(
      identifierCollectionIntent(
        [
          { type: "asin", value: "B01ABC1234" },
          { type: "isbn_13", value: "9780316769488" },
        ],
        proposal,
      ),
    ).toBe("plugin");
    expect(
      identifierCollectionIntent(
        [{ type: "isbn_13", value: "9780316769488" }],
        proposal,
      ),
    ).toBe("user");
    expect(identifierCollectionIntent([], proposal)).toBe("user");
    expect(identifierCollectionIntent([], [])).toBe("user");
  });

  it("compares against the proposal with duplicate types collapsed, last wins", () => {
    const duplicated = [
      { type: "asin", value: "B01FIRST00" },
      { type: "asin", value: "B01LAST000" },
    ];
    expect(
      identifierCollectionIntent(
        [{ type: "asin", value: "B01LAST000" }],
        duplicated,
      ),
    ).toBe("plugin");
    expect(
      identifierEntryIntent({ type: "asin", value: "B01FIRST00" }, duplicated),
    ).toBe("user");
  });
});

// ---------------------------------------------------------------------------
// Component-level tests
// ---------------------------------------------------------------------------

beforeAll(() => {
  // @ts-expect-error - global defined by Vite
  globalThis.__APP_VERSION__ = "test";
});

const applyMock = vi.fn();
const toastMock = vi.hoisted(() => ({
  success: vi.fn(),
  error: vi.fn(),
  warning: vi.fn(),
}));
vi.mock("sonner", () => ({ toast: toastMock }));
vi.mock("@/hooks/queries/plugins", async () => {
  const actual = await vi.importActual<
    typeof import("@/hooks/queries/plugins")
  >("@/hooks/queries/plugins");
  return {
    ...actual,
    usePluginApply: () => ({
      mutateAsync: applyMock,
      isPending: false,
    }),
    usePluginIdentifierTypes: () => ({ data: [] }),
  };
});

// LanguageCombobox reads the role's Libraries Read permission.
vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

setAuth({ permissions: ALL_PERMISSIONS });

const optionSearch = vi.hoisted(() => ({ searching: false }));
vi.mock("@/hooks/queries/entity-search", () => ({
  usePeopleSearch: () => ({ data: [], isLoading: false }),
  useSeriesSearch: () => ({ data: [], isLoading: false }),
  usePublisherSearch: () => ({ data: [], isLoading: false }),
  useGenreSearch: () => ({ data: [], isLoading: optionSearch.searching }),
  useTagSearch: () => ({ data: [], isLoading: optionSearch.searching }),
  useGenreItemCounts: () => new Map(),
  useTagItemCounts: () => new Map(),
}));

vi.mock("@/libraries/api", async () => {
  const actual =
    await vi.importActual<typeof import("@/libraries/api")>("@/libraries/api");
  return {
    ...actual,
    API: {
      request: vi.fn(async (_method: string, path: string) => {
        if (path === "/people") return { people: [], total: 0 };
        if (path === "/series") return { series: [], total: 0 };
        if (path === "/publishers") return { publishers: [], total: 0 };
        if (path === "/genres") return { genres: [], total: 0 };
        if (path === "/tags") return { tags: [], total: 0 };
        return null;
      }),
    },
  };
});

const originalConsoleError = console.error;
beforeAll(() => {
  console.error = (...args: unknown[]) => {
    if (
      typeof args[0] === "string" &&
      args[0].includes("was not wrapped in act")
    ) {
      return;
    }
    originalConsoleError(...args);
  };
});
afterAll(() => {
  console.error = originalConsoleError;
});
afterEach(() => {
  optionSearch.searching = false;
});

const createUser = () =>
  userEvent.setup({
    advanceTimers: vi.advanceTimersByTime,
    delay: null,
  });

function makeFile(overrides: Partial<File> = {}): File {
  return {
    id: 1,
    book_id: 1,
    library_id: 1,
    filepath: "/test/book.epub",
    file_type: FileTypeEPUB,
    file_role: FileRoleMain,
    filesize_bytes: 1000,
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
    narrators: [],
    identifiers: [],
    ...overrides,
  } as File;
}

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 1,
    library_id: 1,
    filepath: "/test/book.epub",
    title: "Some Title",
    title_source: DataSourceManual,
    sort_title: "",
    sort_title_source: DataSourceManual,
    author_source: DataSourceManual,
    files: [makeFile()],
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
    ...overrides,
  } as Book;
}

// PluginSearchResult extends the generated ParsedMetadata, whose non-pointer
// Go fields are always present on the wire; fill them with zero values here so
// tests only spell out what they assert on.
function makeResult(
  overrides: Partial<PluginSearchResult> = {},
): PluginSearchResult {
  return {
    title: "Some Title",
    subtitle: "",
    authors: [],
    narrators: [],
    series: "",
    genres: [],
    tags: [],
    description: "",
    publisher: "",
    url: "",
    cover_mime_type: "",
    cover_url: "",
    duration: 0,
    bitrate_bps: 0,
    identifiers: [],
    chapters: [],
    plugin_scope: "library",
    plugin_id: "test",
    plugin_name: "Test Plugin",
    ...overrides,
  };
}

function renderForm(
  opts: {
    book?: Book;
    result?: PluginSearchResult;
    fileId?: number;
    onHasChangesChange?: (hasChanges: boolean) => void;
    bookFieldsOff?: boolean;
    onDraftChange?: (draft: IdentifyDraft | undefined) => void;
    layout?: "dialog" | "page";
    draft?: IdentifyDraft;
    draftKept?: boolean;
  } = {},
) {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
  const onClose = vi.fn();
  const onBack = vi.fn();
  const view = render(
    <QueryClientProvider client={queryClient}>
      <Dialog open>
        <IdentifyReviewForm
          book={opts.book ?? makeBook()}
          bookFieldsOff={opts.bookFieldsOff}
          draft={opts.draft}
          draftKept={opts.draftKept}
          fileId={opts.fileId}
          layout={opts.layout}
          onBack={onBack}
          onClose={onClose}
          onDraftChange={opts.onDraftChange}
          onHasChangesChange={opts.onHasChangesChange}
          result={opts.result ?? makeResult()}
        />
      </Dialog>
    </QueryClientProvider>,
  );
  return { ...view, onClose, onBack };
}

/** Helper to find the apply button regardless of count text. */
function getApplyButton() {
  return screen.getByRole("button", { name: /^Apply (\d+ )?changes?$/i });
}

describe("IdentifyReviewForm component", () => {
  beforeEach(() => {
    applyMock.mockReset();
    applyMock.mockResolvedValue({ warnings: [] });
    toastMock.success.mockReset();
    toastMock.error.mockReset();
    toastMock.warning.mockReset();
  });

  it("surfaces apply warnings so a skipped cover is not reported as success", async () => {
    const user = createUser();
    applyMock.mockResolvedValue({
      warnings: [
        "Cover was not applied: the downloaded file is not a decodable image (image/svg+xml).",
      ],
    });
    renderForm({ result: makeResult({ title: "A Different Title" }) });

    await user.click(getApplyButton());

    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
    await waitFor(() =>
      expect(toastMock.warning).toHaveBeenCalledWith(
        "Cover was not applied: the downloaded file is not a decodable image (image/svg+xml).",
      ),
    );
    expect(toastMock.error).not.toHaveBeenCalled();
  });

  it("shows only the success toast when the apply returns no warnings", async () => {
    const user = createUser();
    renderForm({ result: makeResult({ title: "A Different Title" }) });

    await user.click(getApplyButton());

    await waitFor(() => expect(toastMock.success).toHaveBeenCalledTimes(1));
    expect(toastMock.warning).not.toHaveBeenCalled();
  });

  it("names the source plugin from the search result without listing installed plugins", async () => {
    const { API } = await import("@/libraries/api");
    const request = vi.mocked(API.request);
    request.mockClear();

    renderForm({ result: makeResult({ plugin_name: "Open Library" }) });

    expect(
      screen.getByText(/Review and apply metadata from Open Library/),
    ).toBeInTheDocument();
    await Promise.resolve();
    expect(
      request.mock.calls.filter((call) => call[1] === "/plugins/installed"),
    ).toHaveLength(0);
  });

  it("credits a current author once with every role they hold", async () => {
    const user = createUser();
    const fujita = {
      id: 1,
      library_id: 1,
      name: "Fujita",
      sort_name: "Fujita",
      sort_name_source: DataSourceManual,
      created_at: "2024-01-01T00:00:00Z",
      updated_at: "2024-01-01T00:00:00Z",
    } as const;
    renderForm({
      book: makeBook({
        files: [makeFile({ file_type: FileTypeCBZ })],
        authors: [
          {
            id: 1,
            book_id: 1,
            person_id: 1,
            sort_order: 0,
            role: "writer",
            person: fujita,
          },
          {
            id: 2,
            book_id: 1,
            person_id: 1,
            sort_order: 1,
            role: "penciller",
            person: fujita,
          },
        ],
      }),
      fileId: 1,
      result: makeResult({
        authors: [{ name: "New Author", role: "writer" }],
      }),
    });
    // Manual authors keep the change unselected, which collapses the section.
    await user.click(
      screen.getByRole("button", { name: /toggle book section/i }),
    );

    expect(screen.getByText("Fujita (Writer, Penciller)")).toBeInTheDocument();
  });

  it("names each field's control by its row label, and per-entry selects by their entry", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({ files: [makeFile({ file_type: FileTypeCBZ })] }),
      fileId: 1,
      result: makeResult({
        authors: [{ name: "New Author", role: "writer" }],
        series: "Dune",
        genres: ["Fantasy"],
        publisher: "Ace",
      }),
    });
    await user.click(screen.getByRole("button", { name: /^all$/i }));

    for (const name of [
      "Title",
      "Subtitle",
      "Description",
      "Name",
      "Release Date",
      "URL",
    ]) {
      expect(screen.getByRole("textbox", { name })).toBeInTheDocument();
    }
    expect(
      screen.getByRole("combobox", { name: "Role for New Author" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "Series unit" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Genres" })).toHaveTextContent(
      "Add genres...",
    );
    expect(
      screen.getByRole("combobox", { name: "Authors" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "Publisher" }),
    ).toHaveTextContent("Ace");
    expect(screen.getByRole("combobox", { name: "Language" })).toBeVisible();
  });

  it("focuses a row's control from its label without checking the row", async () => {
    const user = createUser();
    // A low-priority title source turns the incoming title on by default.
    renderForm({
      book: makeBook({ title_source: DataSourceFilepath }),
      result: makeResult({ title: "New Title" }),
    });
    await user.click(screen.getByRole("button", { name: /^all$/i }));

    // Subtitle is unchanged, so its row starts unchecked.
    const subtitleCheckbox = screen.getByRole("checkbox", {
      name: /apply subtitle/i,
    });
    expect(subtitleCheckbox).toHaveAttribute("data-state", "unchecked");
    await user.click(screen.getByText("Subtitle", { selector: "label" }));
    expect(screen.getByRole("textbox", { name: "Subtitle" })).toHaveFocus();
    expect(subtitleCheckbox).toHaveAttribute("data-state", "unchecked");

    await user.click(screen.getByText("Title", { selector: "label" }));
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveFocus();
  });

  it("hides the Narrators field for non-M4B files", () => {
    renderForm({
      book: makeBook({ files: [makeFile({ file_type: FileTypeEPUB })] }),
      result: makeResult({ narrators: ["Some Narrator"] }),
    });

    expect(screen.queryByText("Narrators")).toBeNull();
  });

  it("shows the Narrators field for M4B files", () => {
    renderForm({
      book: makeBook({
        files: [
          makeFile({ file_type: FileTypeM4B, filepath: "/test/book.m4b" }),
        ],
      }),
      result: makeResult({ narrators: ["Some Narrator"] }),
    });

    expect(screen.getByText("Narrators")).toBeInTheDocument();
  });

  it("surfaces an incoming omnibus series range", () => {
    renderForm({
      result: makeResult({
        series: "Some Series",
        series_number: 1,
        series_number_end: 3,
      }),
    });

    expect(
      screen.getByRole("spinbutton", { name: "Series start" }),
    ).toHaveValue(1);
    expect(screen.getByRole("spinbutton", { name: "Series end" })).toHaveValue(
      3,
    );
  });

  it("submits an incoming omnibus range as one series number group", async () => {
    const user = createUser();
    renderForm({
      result: makeResult({
        series: "Some Series",
        series_number: 1,
        series_number_end: 3,
        series_number_unit: "volume",
      }),
    });

    await user.click(getApplyButton());

    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
    expect(applyMock.mock.calls[0][0].fields.series).toEqual([
      {
        name: "Some Series",
        number: 1,
        series_number_end: 3,
        series_number_unit: "volume",
      },
    ]);
  });

  it("rejects incomplete and reversed series ranges", async () => {
    const user = createUser();
    renderForm({
      result: makeResult({
        series: "Some Series",
        series_number: 1,
        series_number_end: 3,
      }),
    });

    const start = screen.getByRole("spinbutton", { name: "Series start" });
    const apply = getApplyButton();

    await user.clear(start);
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Series range end requires a start",
    );
    expect(apply).toBeDisabled();
    // The message is tied to the input it is about.
    const end = screen.getByRole("spinbutton", { name: "Series end" });
    expect(start).toHaveAttribute("aria-invalid", "true");
    expect(start).toHaveAccessibleDescription(
      "Series range end requires a start.",
    );
    expect(end).not.toHaveAttribute("aria-invalid");

    await user.type(start, "3");
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Series range end must be greater than its start",
    );
    expect(apply).toBeDisabled();
    expect(end).toHaveAttribute("aria-invalid", "true");
    expect(end).toHaveAccessibleDescription(
      "Series range end must be greater than its start.",
    );
    expect(start).not.toHaveAttribute("aria-invalid");

    expect(applyMock).not.toHaveBeenCalled();
  });

  it("treats the seriesNumber disabled-field alias as the complete series group", () => {
    renderForm({
      result: makeResult({
        disabled_fields: ["seriesNumber"],
        series: "Some Series",
        series_number: 1,
        series_number_end: 3,
      }),
    });

    expect(
      screen.queryByRole("checkbox", { name: "Apply Series" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("spinbutton", { name: "Series start" }),
    ).not.toBeInTheDocument();
  });

  it("counts only changes to a kept draft as unsaved", async () => {
    const user = createUser();
    let draft: IdentifyDraft | undefined;
    const first = renderForm({ onDraftChange: (d) => (draft = d) });
    const name = screen.getByRole("textbox", { name: "Name" });
    await user.clear(name);
    await user.type(name, "Mine");
    await waitFor(() => expect(draft?.name).toBe("Mine"));
    first.unmount();

    // As an Upload's accepted choice, reopened: nothing to lose yet.
    const onHasChangesChange = vi.fn();
    renderForm({
      draft: JSON.parse(JSON.stringify(draft)) as IdentifyDraft,
      draftKept: true,
      onHasChangesChange,
    });
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Mine");
    expect(onHasChangesChange).toHaveBeenLastCalledWith(false);

    // Going back to the suggestions is a change to what was kept.
    await user.click(
      screen.getByRole("button", { name: "Restore suggestions" }),
    );
    await waitFor(() =>
      expect(onHasChangesChange).toHaveBeenLastCalledWith(true),
    );
  });

  it("tracks series end edits and restores the suggested range", async () => {
    const user = createUser();
    const onHasChangesChange = vi.fn();
    renderForm({
      onHasChangesChange,
      result: makeResult({
        series: "Some Series",
        series_number: 1,
        series_number_end: 3,
      }),
    });

    const end = screen.getByRole("spinbutton", { name: "Series end" });
    await user.clear(end);
    await user.type(end, "4");
    await waitFor(() =>
      expect(onHasChangesChange).toHaveBeenLastCalledWith(true),
    );

    await user.click(
      screen.getByRole("button", { name: "Restore suggestions" }),
    );
    expect(screen.getByRole("spinbutton", { name: "Series end" })).toHaveValue(
      3,
    );
  });

  it("accepting a single series number replaces an existing range group", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        book_series: [
          {
            book_id: 1,
            series_id: 10,
            series_number: 1,
            series_number_end: 3,
            series_number_unit: "volume",
            series: { id: 10, library_id: 1, name: "Some Series" },
          } as never,
        ],
      }),
      result: makeResult({
        series: "Some Series",
        series_number: 1,
        series_number_unit: "volume",
      }),
    });

    await user.click(getApplyButton());

    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
    expect(applyMock.mock.calls[0][0].fields.series).toEqual([
      {
        name: "Some Series",
        number: 1,
        series_number_end: undefined,
        series_number_unit: "volume",
      },
    ]);
  });

  it("clears series when the Remove button is pressed on the series row", async () => {
    const user = createUser();
    renderForm({
      result: makeResult({ series: "Some Series", series_number: 1 }),
    });

    const removeButton = await screen.findByRole("button", {
      name: /remove some series/i,
    });
    await user.click(removeButton);

    await user.click(getApplyButton());

    await waitFor(() => {
      expect(applyMock).toHaveBeenCalledTimes(1);
    });

    const payload = applyMock.mock.calls[0][0];
    expect(payload.fields.series).toEqual([]);
  });

  it("does not auto-select a broken plugin cover_url as the default cover", async () => {
    const OriginalImage = globalThis.Image;
    class FailingImage {
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      naturalWidth = 0;
      naturalHeight = 0;
      _src = "";
      get src() {
        return this._src;
      }
      set src(v: string) {
        this._src = v;
        Promise.resolve().then(() => this.onerror?.());
      }
    }
    // @ts-expect-error - jsdom Image stub
    globalThis.Image = FailingImage;

    try {
      const user = createUser();
      renderForm({
        book: makeBook({
          files: [
            makeFile({
              file_type: FileTypeEPUB,
              cover_image_filename: "book.cover.jpg",
            }),
          ],
        }),
        result: makeResult({
          cover_url: "https://example.com/broken-cover.jpg",
        }),
      });

      await waitFor(() => {
        expect(screen.queryByAltText("New cover")).toBeNull();
      });

      await user.click(getApplyButton());

      await waitFor(() => {
        expect(applyMock).toHaveBeenCalledTimes(1);
      });

      const payload = applyMock.mock.calls[0][0];
      expect(payload.fields.cover_url).toBeUndefined();
      expect(payload.fields.cover_page).toBeUndefined();
    } finally {
      globalThis.Image = OriginalImage;
    }
  });

  // -------------------------------------------------------------------------
  // New per-field decisions tests
  // -------------------------------------------------------------------------

  it("omits unchecked fields from the apply payload", async () => {
    const user = createUser();
    renderForm({
      // Low-priority sources → book-changed defaults ON.
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath,
        author_source: DataSourceFilepath,
      }),
      result: makeResult({
        title: "New Title",
        authors: [{ name: "New Author", role: "" }],
      }),
    });

    // Title checkbox should be checked by default (low-priority source).
    const titleCheckbox = screen.getByRole("checkbox", {
      name: /apply title/i,
    });
    expect(titleCheckbox).toHaveAttribute("data-state", "checked");

    // Uncheck title.
    await user.click(titleCheckbox);
    expect(titleCheckbox).toHaveAttribute("data-state", "unchecked");

    // Apply.
    await user.click(getApplyButton());

    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
    const payload = applyMock.mock.calls[0][0];
    expect(payload.fields.title).toBeUndefined();
    // Authors stays checked → still in the payload.
    expect(payload.fields.authors).toEqual([{ name: "New Author", role: "" }]);
  });

  it("defaults book-changed fields OFF when source is high-priority", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceManual, // high-priority → default OFF
      }),
      result: makeResult({ title: "New Title" }),
    });

    // Book section is collapsed by default when nothing is selected; expand
    // it so the title checkbox becomes visible.
    await user.click(
      screen.getByRole("button", { name: /toggle book section/i }),
    );

    const titleCheckbox = screen.getByRole("checkbox", {
      name: /apply title/i,
    });
    expect(titleCheckbox).toHaveAttribute("data-state", "unchecked");
  });

  it("defaults book-changed fields ON when source is low-priority", () => {
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath, // low-priority → default ON
      }),
      result: makeResult({ title: "New Title" }),
    });

    const titleCheckbox = screen.getByRole("checkbox", {
      name: /apply title/i,
    });
    expect(titleCheckbox).toHaveAttribute("data-state", "checked");
  });

  it("defaults file-level fields ON regardless of source", () => {
    renderForm({
      book: makeBook({
        files: [
          makeFile({
            release_date: "2020-01-01T00:00:00Z",
          }),
        ],
      }),
      result: makeResult({ release_date: "2024-06-15" }),
    });

    const releaseDateCheckbox = screen.getByRole("checkbox", {
      name: /apply release date/i,
    });
    expect(releaseDateCheckbox).toHaveAttribute("data-state", "checked");
  });

  it("section-level checkbox toggles all child rows", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath,
        author_source: DataSourceFilepath,
        genre_source: DataSourceFilepath,
      }),
      result: makeResult({
        title: "New Title",
        authors: [{ name: "New Author", role: "" }],
        genres: ["Fantasy"],
      }),
    });

    // The default "Changed" filter hides unchanged rows, so flip to "All"
    // first to make every book-section checkbox visible.
    await user.click(screen.getByRole("button", { name: /^all$/i }));

    const sectionCheckbox = screen.getByRole("checkbox", {
      name: /apply all book fields/i,
    });
    // Title/authors/genres default ON (low-priority source), but other book
    // fields (subtitle, series, tags, description) are unchanged → off.
    // Aggregate is indeterminate. Clicking indeterminate sets all to true.
    expect(sectionCheckbox).toHaveAttribute("data-state", "indeterminate");
    await user.click(sectionCheckbox);
    expect(sectionCheckbox).toHaveAttribute("data-state", "checked");
    expect(
      screen.getByRole("checkbox", { name: /apply subtitle/i }),
    ).toHaveAttribute("data-state", "checked");

    // Clicking again sets all to false.
    await user.click(sectionCheckbox);
    expect(
      screen.getByRole("checkbox", { name: /apply title/i }),
    ).toHaveAttribute("data-state", "unchecked");
    expect(
      screen.getByRole("checkbox", { name: /apply authors/i }),
    ).toHaveAttribute("data-state", "unchecked");
    expect(
      screen.getByRole("checkbox", { name: /apply genres/i }),
    ).toHaveAttribute("data-state", "unchecked");
  });

  it("emits file_name with a plugin intent when Name is checked", async () => {
    const user = createUser();
    renderForm({
      result: makeResult({ title: "Plugin Title" }),
    });

    // Name field defaults ON (file-level) and value defaults to plugin's title.
    await user.click(getApplyButton());

    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
    const payload = applyMock.mock.calls[0][0];
    expect(payload.file_name).toBe("Plugin Title");
    expect(payload.sources.file_name).toBe("plugin");
  });

  // A Scan keeps the File's Name when the winning result has no title, so
  // Identify on that result shows no Name change and never proposes a blank.
  it("keeps the File's Name when the result has no title", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({ files: [makeFile({ name: "Saved Edition" })] }),
      fileId: 1,
      result: makeResult({ title: "" }),
    });

    expect(screen.queryByText("Name")).toBeNull();

    await user.click(screen.getByRole("button", { name: /^all$/i }));
    await user.click(
      screen.getByRole("button", { name: /toggle file section/i }),
    );
    const nameRow = screen.getByText("Name").closest("div.grid");
    expect(nameRow).not.toBeNull();
    expect(
      within(nameRow as HTMLElement).getByDisplayValue("Saved Edition"),
    ).toBeInTheDocument();
  });

  it("marks the Name intent as user when the Name field is edited", async () => {
    const user = createUser();
    renderForm({
      result: makeResult({ title: "Plugin Title" }),
    });

    // Switch to "All" filter so the row stays visible when temporarily empty.
    await user.click(screen.getByText("All"));

    const nameLabel = screen.getByText("Name");
    const nameRow = nameLabel.closest("div.grid");
    expect(nameRow).not.toBeNull();
    const nameInput = within(nameRow as HTMLElement).getByDisplayValue(
      "Plugin Title",
    );
    await user.clear(nameInput);
    await user.type(nameInput, "Edition Suffix");

    await user.click(getApplyButton());

    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
    const payload = applyMock.mock.calls[0][0];
    expect(payload.file_name).toBe("Edition Suffix");
    expect(payload.sources.file_name).toBe("user");
  });

  it.each(["Genres", "Tags"])(
    "holds Apply until an entry in %s lands",
    async (field) => {
      optionSearch.searching = true;
      const user = createUser();
      const onHasChangesChange = vi.fn();
      renderForm({
        onHasChangesChange,
        result: makeResult({ genres: ["Proposed"], tags: ["Proposed"] }),
      });
      // Held from here: the open popover hides the form from role queries.
      const apply = getApplyButton();
      expect(apply).toBeEnabled();

      await user.click(
        screen.getByRole("combobox", { name: new RegExp(`^${field}$`, "i") }),
      );
      await user.keyboard("cozy{Enter}");
      expect(apply).toBeDisabled();
      expect(onHasChangesChange).toHaveBeenLastCalledWith(true);

      // The search answers; the next keystroke re-renders the waiting search.
      optionSearch.searching = false;
      await user.keyboard("x");
      expect(apply).toBeEnabled();
      expect(screen.getByText(/cozy/)).toBeInTheDocument();
    },
  );

  it("disables Apply with nothing selected and enables it again for one selection", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath,
      }),
      result: makeResult({ title: "New Title" }),
    });

    expect(getApplyButton()).toBeEnabled();

    const applyAll = screen.getByRole("checkbox", { name: "Apply all" });
    expect(applyAll).toHaveAttribute("data-state", "checked");
    await user.click(applyAll);

    expect(applyAll).toHaveAttribute("data-state", "unchecked");
    expect(getApplyButton()).toHaveTextContent(/^Apply changes$/);
    expect(getApplyButton()).toBeDisabled();

    await user.click(screen.getByRole("checkbox", { name: "Apply Title" }));

    expect(getApplyButton()).toHaveTextContent(/^Apply 1 change$/);
    expect(getApplyButton()).toBeEnabled();
  });

  it("toggles every field from the Apply all text, not only its checkbox", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath,
      }),
      result: makeResult({ title: "New Title" }),
    });

    const applyAll = screen.getByRole("checkbox", { name: "Apply all" });
    expect(applyAll).toHaveAttribute("data-state", "checked");

    await user.click(screen.getByText("Apply all"));

    expect(applyAll).toHaveAttribute("data-state", "unchecked");
    expect(getApplyButton()).toBeDisabled();
  });

  it("blocks a selected blank Title with a visible validation error", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Saved Title",
        title_source: DataSourceFilepath,
      }),
      result: makeResult({ title: "Suggested Title" }),
    });

    const titleRow = screen
      .getByText("Title", { selector: "label" })
      .closest("div.grid");
    expect(titleRow).not.toBeNull();
    await user.clear(
      within(titleRow as HTMLElement).getByDisplayValue("Suggested Title"),
    );

    expect(screen.getByRole("alert")).toHaveTextContent(
      "Title cannot be blank",
    );
    expect(getApplyButton()).toBeDisabled();
    expect(applyMock).not.toHaveBeenCalled();
  });

  it("submits selected clears for strings, collections, abridged, and Name", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        subtitle: "Saved Subtitle",
        files: [
          makeFile({
            name: "Saved Edition",
            abridged: true,
            identifiers: [
              {
                id: 1,
                file_id: 1,
                type: "isbn_13",
                value: "9780316769488",
                source: DataSourceManual,
                created_at: "2024-01-01T00:00:00Z",
                updated_at: "2024-01-01T00:00:00Z",
              },
            ],
          }),
        ],
      }),
      result: makeResult({ abridged: true }),
    });

    await user.click(screen.getByRole("button", { name: /^all$/i }));
    await user.click(
      screen.getByRole("button", { name: /toggle book section/i }),
    );

    await user.click(screen.getByRole("checkbox", { name: /apply subtitle/i }));
    await user.clear(screen.getByDisplayValue("Saved Subtitle"));

    const nameRow = screen.getByText("Name").closest("div.grid");
    expect(nameRow).not.toBeNull();
    await user.clear(
      within(nameRow as HTMLElement).getByDisplayValue("Some Title"),
    );

    await user.click(
      screen.getByRole("checkbox", { name: /apply identifiers/i }),
    );
    await user.click(screen.getByRole("button", { name: /remove isbn-13/i }));

    await user.click(screen.getByRole("checkbox", { name: /apply abridged/i }));
    await user.click(screen.getByRole("combobox", { name: /abridged value/i }));
    await user.click(screen.getByRole("option", { name: "Not set" }));

    await user.click(getApplyButton());

    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
    const payload = applyMock.mock.calls[0][0];
    expect(payload.fields.subtitle).toBe("");
    expect(payload.fields.identifiers).toEqual([]);
    expect(payload.sources.identifiers).toBe("user");
    expect(payload.fields.abridged).toBeNull();
    expect(payload.file_name).toBe("");
    expect(payload.sources.file_name).toBe("user");
  });

  // The browser only reports whether the final value equals the Plugin
  // Proposal. Whether the value is a no-op against stored metadata is the
  // server's call (ADR 0006), so an unchanged value still carries an intent.
  describe("source intents for scalars", () => {
    const scalarBook = () =>
      makeBook({
        title: "Saved Title",
        title_source: DataSourceFilepath,
        subtitle: "Saved Subtitle",
        subtitle_source: DataSourceFilepath,
        description: "Saved description",
        description_source: DataSourceFilepath,
        files: [
          makeFile({
            url: "https://example.com/saved",
            language: "en",
            release_date: "2020-01-02T00:00:00Z",
            abridged: false,
          }),
        ],
      });

    // Name also defaults to the proposed title, so scope to the Title row.
    const getTitleInput = () => {
      const row = screen
        .getByText("Title", { selector: "label" })
        .closest("div.grid");
      expect(row).not.toBeNull();
      return within(row as HTMLElement).getByDisplayValue("Proposed Title");
    };

    const submit = async (user: ReturnType<typeof createUser>) => {
      await user.click(getApplyButton());
      await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
      return applyMock.mock.calls[0][0];
    };

    it("sends plugin for accepted proposals", async () => {
      const user = createUser();
      renderForm({
        book: scalarBook(),
        result: makeResult({
          title: "Proposed Title",
          subtitle: "Proposed Subtitle",
          description: "Proposed description",
          publisher: "Proposed Publisher",
          url: "https://example.com/proposed",
          language: "fr",
          release_date: "2021-03-04T00:00:00Z",
          abridged: true,
        }),
      });

      const payload = await submit(user);
      expect(payload.fields).toMatchObject({
        title: "Proposed Title",
        release_date: "2021-03-04",
        abridged: true,
      });
      expect(payload.sources).toMatchObject({
        title: "plugin",
        subtitle: "plugin",
        description: "plugin",
        publisher: "plugin",
        url: "plugin",
        language: "plugin",
        release_date: "plugin",
        abridged: "plugin",
      });
    });

    it("sends user when the final value has no matching proposal", async () => {
      const user = createUser();
      renderForm({
        book: scalarBook(),
        // The plugin proposes nothing for URL, so the file-level row submits
        // the saved value unchanged. The server resolves that as a no-op.
        result: makeResult({ title: "Saved Title" }),
      });

      // Unchanged rows are hidden and default OFF, so opt in explicitly.
      await user.click(screen.getByRole("button", { name: /^all$/i }));
      await user.click(screen.getByRole("checkbox", { name: /apply url/i }));
      const payload = await submit(user);
      expect(payload.fields.url).toBe("https://example.com/saved");
      expect(payload.sources.url).toBe("user");
    });

    it("sends user for an edited value", async () => {
      const user = createUser();
      renderForm({
        book: scalarBook(),
        result: makeResult({ title: "Proposed Title" }),
      });

      const titleInput = getTitleInput();
      await user.clear(titleInput);
      await user.type(titleInput, "My Title");
      await user.click(getApplyButton());
      await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
      expect(applyMock.mock.calls[0][0].fields.title).toBe("My Title");
      expect(applyMock.mock.calls[0][0].sources.title).toBe("user");
    });

    it("sends plugin when an edit is restored to the proposal", async () => {
      const user = createUser();
      renderForm({
        book: scalarBook(),
        result: makeResult({ title: "Proposed Title" }),
      });

      const titleInput = getTitleInput();
      await user.clear(titleInput);
      await user.type(titleInput, "My Title");
      await user.clear(titleInput);
      // Surrounding whitespace is not an edit: equality is trimmed.
      await user.type(titleInput, "Proposed Title ");

      const payload = await submit(user);
      expect(payload.sources.title).toBe("plugin");
    });

    it("omits both the value and the intent for unchecked fields", async () => {
      const user = createUser();
      renderForm({
        book: scalarBook(),
        result: makeResult({
          title: "Proposed Title",
          subtitle: "Proposed Subtitle",
        }),
      });

      await user.click(
        screen.getByRole("checkbox", { name: /apply subtitle/i }),
      );
      const payload = await submit(user);
      expect(payload.fields).not.toHaveProperty("subtitle");
      expect(payload.sources).not.toHaveProperty("subtitle");
      expect(payload.sources.title).toBe("plugin");
    });

    it("sends user for an Explicit Clear", async () => {
      const user = createUser();
      renderForm({
        book: scalarBook(),
        result: makeResult({
          title: "Saved Title",
          subtitle: "Proposed Subtitle",
        }),
      });

      await user.clear(screen.getByDisplayValue("Proposed Subtitle"));
      const payload = await submit(user);
      expect(payload.fields.subtitle).toBe("");
      expect(payload.sources.subtitle).toBe("user");
    });
  });

  describe("source intents for relationships", () => {
    const proposal = () =>
      makeResult({
        authors: [
          { name: "Proposed Author", role: "" },
          { name: "Second Author", role: "writer" },
        ],
        narrators: ["Proposed Narrator", "Second Narrator"],
        genres: ["Fantasy", "Adventure"],
        tags: ["Favorite", "Unread"],
      });

    const relationshipBook = () =>
      makeBook({
        author_source: DataSourceFilepath,
        genre_source: DataSourceFilepath,
        tag_source: DataSourceFilepath,
        files: [makeFile({ file_type: FileTypeM4B })],
      });

    const submit = async (user: ReturnType<typeof createUser>) => {
      await user.click(getApplyButton());
      await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
      return applyMock.mock.calls[0][0];
    };

    const savedRelationshipBook = () => {
      const resource = (name: string, id: number) =>
        ({
          id,
          name,
          library_id: 1,
          created_at: "2024-01-01T00:00:00Z",
          updated_at: "2024-01-01T00:00:00Z",
          sort_name: name,
          sort_name_source: DataSourceManual,
          book_count: 1,
        }) as const;
      return makeBook({
        ...relationshipBook(),
        authors: [
          {
            id: 1,
            book_id: 1,
            person_id: 1,
            sort_order: 0,
            person: resource("Proposed Author", 1),
          },
          {
            id: 2,
            book_id: 1,
            person_id: 2,
            sort_order: 1,
            role: "writer",
            person: resource("Second Author", 2),
          },
        ],
        book_genres: [
          { id: 1, book_id: 1, genre_id: 1, genre: resource("Fantasy", 1) },
          { id: 2, book_id: 1, genre_id: 2, genre: resource("Adventure", 2) },
        ],
        book_tags: [
          { id: 1, book_id: 1, tag_id: 1, tag: resource("Favorite", 1) },
          { id: 2, book_id: 1, tag_id: 2, tag: resource("Unread", 2) },
        ],
        files: [
          makeFile({
            file_type: FileTypeM4B,
            narrators: [
              {
                id: 1,
                file_id: 1,
                person_id: 3,
                sort_order: 0,
                person: resource("Proposed Narrator", 3),
              },
              {
                id: 2,
                file_id: 1,
                person_id: 4,
                sort_order: 1,
                person: resource("Second Narrator", 4),
              },
            ],
          }),
        ],
      });
    };

    it("shows and selects reordered author and narrator proposals as changes", async () => {
      const user = createUser();
      renderForm({
        book: savedRelationshipBook(),
        result: makeResult({
          ...proposal(),
          authors: [
            { name: "Second Author", role: "writer" },
            { name: "Proposed Author", role: "" },
          ],
          narrators: ["Second Narrator", "Proposed Narrator"],
        }),
      });
      expect(
        screen.getByRole("checkbox", { name: "Apply Authors" }),
      ).toBeChecked();
      expect(
        screen.getByRole("checkbox", { name: "Apply Narrators" }),
      ).toBeChecked();
      const payload = await submit(user);
      expect(payload.fields.authors).toEqual([
        { name: "Second Author", role: "writer" },
        { name: "Proposed Author", role: "" },
      ]);
      expect(payload.fields.narrators).toEqual([
        "Second Narrator",
        "Proposed Narrator",
      ]);
      expect(payload.sources).toMatchObject({
        authors: "plugin",
        narrators: "plugin",
      });
    });

    const labels = ["Authors", "Narrators", "Genres", "Tags"];

    const addEntry = async (
      user: ReturnType<typeof createUser>,
      label: string,
      name: string,
    ) => {
      await user.click(screen.getByText(new RegExp(`^Add ${label}`, "i")));
      await user.type(screen.getByPlaceholderText(`Search ${label}...`), name);
      await user.click(
        screen.getByRole("option", {
          name: `Create new ${label} "${name.trim()}"`,
        }),
      );
      if (label === "genre" || label === "tag") await user.keyboard("{Escape}");
    };

    it.each([
      { matchingProposal: true, intent: "plugin" },
      { matchingProposal: false, intent: "user" },
    ])(
      "sends $intent for selected unchanged relationships with matchingProposal=$matchingProposal",
      async ({ matchingProposal, intent }) => {
        const user = createUser();
        renderForm({
          book: savedRelationshipBook(),
          result: matchingProposal ? proposal() : makeResult(),
        });
        for (const label of labels) {
          expect(
            screen.queryByRole("checkbox", { name: `Apply ${label}` }),
          ).not.toBeInTheDocument();
        }
        await user.click(screen.getByRole("button", { name: "All" }));
        await user.click(
          screen.getByRole("button", { name: "Toggle BOOK section" }),
        );
        for (const label of labels) {
          const checkbox = screen.getByRole("checkbox", {
            name: `Apply ${label}`,
          });
          expect(checkbox).not.toBeChecked();
          await user.click(checkbox);
        }
        const payload = await submit(user);
        expect(payload.fields).toMatchObject({
          authors: [
            { name: "Proposed Author", role: undefined },
            { name: "Second Author", role: "writer" },
          ],
          narrators: ["Proposed Narrator", "Second Narrator"],
          genres: ["Fantasy", "Adventure"],
          tags: ["Favorite", "Unread"],
        });
        expect(payload.sources).toMatchObject({
          authors: intent,
          narrators: intent,
          genres: intent,
          tags: intent,
        });
      },
    );

    it("sends user for partial removals from each relationship", async () => {
      const user = createUser();
      renderForm({ book: relationshipBook(), result: proposal() });
      for (const name of [
        "Second Author",
        "Second Narrator",
        "Adventure",
        "Unread",
      ]) {
        await user.click(
          screen.getByRole("button", { name: `Remove ${name}` }),
        );
      }
      const payload = await submit(user);
      expect(payload.fields).toMatchObject({
        authors: [{ name: "Proposed Author", role: "" }],
        narrators: ["Proposed Narrator"],
        genres: ["Fantasy"],
        tags: ["Favorite"],
      });
      expect(payload.sources).toMatchObject({
        authors: "user",
        narrators: "user",
        genres: "user",
        tags: "user",
      });
    });

    it("sends user for Explicit Clears of each relationship", async () => {
      const user = createUser();
      renderForm({ book: relationshipBook(), result: proposal() });
      await user.click(screen.getByRole("button", { name: "All" }));
      for (const name of [
        "Proposed Author",
        "Second Author",
        "Proposed Narrator",
        "Second Narrator",
        "Fantasy",
        "Adventure",
        "Favorite",
        "Unread",
      ]) {
        await user.click(
          screen.getByRole("button", { name: `Remove ${name}` }),
        );
      }
      const payload = await submit(user);
      expect(payload.fields).toMatchObject({
        authors: [],
        narrators: [],
        genres: [],
        tags: [],
      });
      expect(payload.sources).toMatchObject({
        authors: "user",
        narrators: "user",
        genres: "user",
        tags: "user",
      });
    });

    it("omits unchecked relationship values and intents", async () => {
      const user = createUser();
      renderForm({ book: relationshipBook(), result: proposal() });
      for (const label of labels)
        await user.click(
          screen.getByRole("checkbox", { name: `Apply ${label}` }),
        );
      const payload = await submit(user);
      for (const field of ["authors", "narrators", "genres", "tags"]) {
        expect(payload.fields).not.toHaveProperty(field);
        expect(payload.sources).not.toHaveProperty(field);
      }
    });

    it("sends plugin after restoring relationship suggestions", async () => {
      const user = createUser();
      renderForm({ book: relationshipBook(), result: proposal() });
      for (const name of [
        "Second Author",
        "Second Narrator",
        "Adventure",
        "Unread",
      ]) {
        await user.click(
          screen.getByRole("button", { name: `Remove ${name}` }),
        );
      }
      await user.click(
        screen.getByRole("button", { name: "Restore suggestions" }),
      );
      const payload = await submit(user);
      expect(payload.sources).toMatchObject({
        authors: "plugin",
        narrators: "plugin",
        genres: "plugin",
        tags: "plugin",
      });
    });

    it("sends user for author and narrator order edits and keeps their changed status visible", async () => {
      const user = createUser();
      renderForm({ book: savedRelationshipBook(), result: proposal() });
      await user.click(screen.getByRole("button", { name: "All" }));
      await user.click(
        screen.getByRole("button", { name: "Toggle BOOK section" }),
      );
      for (const label of ["Authors", "Narrators"])
        await user.click(
          screen.getByRole("checkbox", { name: `Apply ${label}` }),
        );
      await user.click(
        screen.getByRole("button", { name: "Remove Proposed Author" }),
      );
      await addEntry(user, "author", "Proposed Author");
      await user.click(
        screen.getByRole("button", { name: "Remove Proposed Narrator" }),
      );
      await addEntry(user, "narrator", "Proposed Narrator");
      await user.click(screen.getByRole("button", { name: "Changed" }));
      expect(
        screen.getByRole("checkbox", { name: "Apply Authors" }),
      ).toBeChecked();
      expect(
        screen.getByRole("checkbox", { name: "Apply Narrators" }),
      ).toBeChecked();
      const payload = await submit(user);
      expect(payload.fields.authors).toEqual([
        { name: "Second Author", role: "writer" },
        { name: "Proposed Author", role: undefined },
      ]);
      expect(payload.fields.narrators).toEqual([
        "Second Narrator",
        "Proposed Narrator",
      ]);
      expect(payload.sources).toMatchObject({
        authors: "user",
        narrators: "user",
      });
    });

    it("ignores genre and tag proposal order for defaults and intent", async () => {
      const user = createUser();
      renderForm({
        book: savedRelationshipBook(),
        result: makeResult({
          ...proposal(),
          genres: ["Adventure", "Fantasy"],
          tags: ["Unread", "Favorite"],
        }),
      });
      expect(
        screen.queryByRole("checkbox", { name: "Apply Genres" }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByRole("checkbox", { name: "Apply Tags" }),
      ).not.toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "All" }));
      await user.click(
        screen.getByRole("button", { name: "Toggle BOOK section" }),
      );
      for (const label of ["Genres", "Tags"])
        await user.click(
          screen.getByRole("checkbox", { name: `Apply ${label}` }),
        );
      const payload = await submit(user);
      expect(payload.fields.genres).toEqual(["Fantasy", "Adventure"]);
      expect(payload.fields.tags).toEqual(["Favorite", "Unread"]);
      expect(payload.sources).toMatchObject({
        genres: "plugin",
        tags: "plugin",
      });
    });

    it.each([
      { restore: false, intent: "user", status: "Changed", role: "writer" },
      { restore: true, intent: "plugin", status: "Unchanged", role: undefined },
    ])(
      "sends $intent for an author role edit with restore=$restore",
      async ({ restore, intent, status, role }) => {
        const user = createUser();
        const book = savedRelationshipBook();
        renderForm({
          book: makeBook({
            ...book,
            authors: book.authors?.slice(0, 1),
            files: [makeFile({ file_type: FileTypeCBZ })],
          }),
          result: makeResult({
            authors: [{ name: "Proposed Author", role: "" }],
          }),
        });
        await user.click(screen.getByRole("button", { name: "All" }));
        await user.click(
          screen.getByRole("button", { name: "Toggle BOOK section" }),
        );
        await user.click(
          screen.getByRole("checkbox", { name: "Apply Authors" }),
        );
        await user.click(screen.getByText("No role").closest("button")!);
        await user.click(screen.getByRole("option", { name: "Writer" }));
        if (restore) {
          await user.click(screen.getByText("Writer").closest("button")!);
          await user.click(screen.getByRole("option", { name: "No role" }));
        }
        const row = screen
          .getByText("Authors", { selector: "label" })
          .closest("div.grid");
        expect(
          within(row as HTMLElement).getByText(status),
        ).toBeInTheDocument();
        const payload = await submit(user);
        expect(payload.fields.authors).toEqual([
          { name: "Proposed Author", role },
        ]);
        expect(payload.sources.authors).toBe(intent);
      },
    );

    it("sends plugin when removed entries are re-added with trimmed proposal names", async () => {
      const user = createUser();
      renderForm({
        book: relationshipBook(),
        result: makeResult({
          authors: [{ name: " Proposed Author ", role: "" }],
          narrators: [" Proposed Narrator "],
          genres: [" Fantasy ", "Adventure"],
          tags: [" Favorite ", "Unread"],
        }),
      });
      await user.click(screen.getByRole("button", { name: "All" }));
      for (const [label, name] of [
        ["author", "Proposed Author"],
        ["narrator", "Proposed Narrator"],
        ["genre", "Fantasy"],
        ["tag", "Favorite"],
      ]) {
        await user.click(
          screen.getByRole("button", { name: `Remove ${name}` }),
        );
        await addEntry(user, label, name);
      }
      const payload = await submit(user);
      expect(payload.fields).toMatchObject({
        authors: [{ name: "Proposed Author", role: undefined }],
        narrators: ["Proposed Narrator"],
        genres: ["Adventure", "Fantasy"],
        tags: ["Unread", "Favorite"],
      });
      expect(payload.sources).toMatchObject({
        authors: "plugin",
        narrators: "plugin",
        genres: "plugin",
        tags: "plugin",
      });
    });

    it("compares genre and tag entries as trimmed raw sets", async () => {
      const user = createUser();
      renderForm({
        book: relationshipBook(),
        result: makeResult({
          ...proposal(),
          genres: [" Fantasy ", "Adventure", "Fantasy"],
          tags: [" Favorite ", "Unread", "Favorite"],
        }),
      });
      // Removing duplicate trimmed names leaves the same set, not an edit.
      await user.click(
        screen.getAllByRole("button", {
          name: "Remove Fantasy",
        })[1],
      );
      await user.click(
        screen.getAllByRole("button", {
          name: "Remove Favorite",
        })[1],
      );
      const payload = await submit(user);
      expect(payload.fields.genres).toEqual([" Fantasy ", "Adventure"]);
      expect(payload.fields.tags).toEqual([" Favorite ", "Unread"]);
      expect(payload.sources).toMatchObject({
        genres: "plugin",
        tags: "plugin",
      });
    });

    it("sends plugin for accepted relationship proposals", async () => {
      const user = createUser();
      renderForm({ book: relationshipBook(), result: proposal() });

      const payload = await submit(user);
      expect(payload.fields).toMatchObject({
        authors: [
          { name: "Proposed Author", role: "" },
          { name: "Second Author", role: "writer" },
        ],
        narrators: ["Proposed Narrator", "Second Narrator"],
        genres: ["Fantasy", "Adventure"],
        tags: ["Favorite", "Unread"],
      });
      expect(payload.sources).toMatchObject({
        authors: "plugin",
        narrators: "plugin",
        genres: "plugin",
        tags: "plugin",
      });
    });
  });

  describe("source intents for identifiers", () => {
    const savedIdentifier = (
      type: FileIdentifier["type"],
      value: string,
    ): FileIdentifier => ({
      id: 1,
      file_id: 1,
      type,
      value,
      source: DataSourceManual,
      created_at: "2024-01-01T00:00:00Z",
      updated_at: "2024-01-01T00:00:00Z",
    });

    const submit = async (user: ReturnType<typeof createUser>) => {
      await user.click(getApplyButton());
      await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
      return applyMock.mock.calls[0][0];
    };

    const addIdentifier = async (
      user: ReturnType<typeof createUser>,
      typeLabel: RegExp,
      value: string,
    ) => {
      await user.click(
        screen.getByRole("combobox", { name: /Identifier type/i }),
      );
      await user.click(screen.getByRole("option", { name: typeLabel }));
      await user.type(screen.getByPlaceholderText(/value/i), value);
      await user.click(screen.getByRole("button", { name: /^Add$/i }));
    };

    it("sends plugin per entry and for the field when the proposal is accepted", async () => {
      const user = createUser();
      renderForm({
        result: makeResult({
          identifiers: [
            { type: "isbn_13", value: "9780316769488" },
            { type: "asin", value: "B01ABC1234" },
          ],
        }),
      });

      const payload = await submit(user);
      expect(payload.fields.identifiers).toEqual([
        { type: "isbn_13", value: "9780316769488", source: "plugin" },
        { type: "asin", value: "B01ABC1234", source: "plugin" },
      ]);
      expect(payload.sources.identifiers).toBe("plugin");
    });

    it("keeps the File's identifiers of other types and sends the set as the plugin's", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({
          files: [
            makeFile({
              identifiers: [
                savedIdentifier("goodreads", "12345"),
                savedIdentifier("asin", "B01OLD0000"),
              ],
            }),
          ],
        }),
        result: makeResult({
          identifiers: [{ type: "asin", value: "B01ABC1234" }],
        }),
      });

      const payload = await submit(user);
      expect(payload.fields.identifiers).toEqual([
        { type: "asin", value: "B01ABC1234", source: "plugin" },
        { type: "goodreads", value: "12345", source: "user" },
      ]);
      expect(payload.sources.identifiers).toBe("plugin");
    });

    it("lets a kept identifier be removed before accepting", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({
          files: [
            makeFile({ identifiers: [savedIdentifier("goodreads", "12345")] }),
          ],
        }),
        result: makeResult({
          identifiers: [{ type: "asin", value: "B01ABC1234" }],
        }),
      });
      await user.click(
        screen.getByRole("button", { name: /remove goodreads/i }),
      );

      const payload = await submit(user);
      expect(payload.fields.identifiers).toEqual([
        { type: "asin", value: "B01ABC1234", source: "plugin" },
      ]);
      expect(payload.sources.identifiers).toBe("user");
    });

    it("checks an unchecked Identifiers row when a kept identifier is removed", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({
          files: [
            makeFile({ identifiers: [savedIdentifier("goodreads", "12345")] }),
          ],
        }),
        result: makeResult({
          identifiers: [{ type: "asin", value: "B01ABC1234" }],
          title: "New Title",
        }),
      });
      const checkbox = screen.getByRole("checkbox", {
        name: /apply identifiers/i,
      });
      await user.click(checkbox);
      expect(checkbox).toHaveAttribute("data-state", "unchecked");

      await user.click(
        screen.getByRole("button", { name: /remove goodreads/i }),
      );
      expect(checkbox).toHaveAttribute("data-state", "checked");

      const payload = await submit(user);
      expect(payload.fields.identifiers).toEqual([
        { type: "asin", value: "B01ABC1234", source: "plugin" },
      ]);
    });

    it("shows no change when the File holds what a Scan stored from the result", () => {
      renderForm({
        book: makeBook({
          files: [
            makeFile({
              identifiers: [
                savedIdentifier("asin", "B01ABC1234"),
                savedIdentifier("isbn_13", "9780316769488"),
              ],
            }),
          ],
        }),
        result: makeResult({
          identifiers: [{ type: "asin", value: "B01ABC1234" }],
        }),
      });

      expect(
        screen.queryByRole("checkbox", { name: /apply identifiers/i }),
      ).toBeNull();
    });

    it("sends user for a retained entry and an added entry", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({
          files: [
            makeFile({ identifiers: [savedIdentifier("asin", "B01ABC1234")] }),
          ],
        }),
        result: makeResult(),
      });
      await user.click(screen.getByRole("button", { name: /^all$/i }));
      await user.click(
        screen.getByRole("checkbox", { name: /apply identifiers/i }),
      );
      await addIdentifier(user, /Goodreads/i, "12345");

      const payload = await submit(user);
      expect(payload.fields.identifiers).toEqual([
        { type: "asin", value: "B01ABC1234", source: "user" },
        { type: "goodreads", value: "12345", source: "user" },
      ]);
      expect(payload.sources.identifiers).toBe("user");
    });

    it("keeps plugin on accepted entries inside a mixed collection", async () => {
      const user = createUser();
      renderForm({
        result: makeResult({
          identifiers: [{ type: "isbn_13", value: "9780316769488" }],
        }),
      });
      await addIdentifier(user, /Goodreads/i, "12345");

      const payload = await submit(user);
      expect(payload.fields.identifiers).toEqual([
        { type: "isbn_13", value: "9780316769488", source: "plugin" },
        { type: "goodreads", value: "12345", source: "user" },
      ]);
      expect(payload.sources.identifiers).toBe("user");
    });

    it("sends user for an edited entry and plugin once it is restored", async () => {
      const user = createUser();
      renderForm({
        result: makeResult({
          identifiers: [{ type: "asin", value: "B01ABC1234" }],
        }),
      });
      // Removing the only entry makes the row unchanged, which the default
      // Changed filter would hide.
      await user.click(screen.getByRole("button", { name: /^all$/i }));
      await user.click(screen.getByRole("button", { name: /remove asin/i }));
      await addIdentifier(user, /ASIN/i, "B09EDITED0");

      let payload = await submit(user);
      expect(payload.fields.identifiers).toEqual([
        { type: "asin", value: "B09EDITED0", source: "user" },
      ]);
      expect(payload.sources.identifiers).toBe("user");

      applyMock.mockClear();
      await user.click(screen.getByRole("button", { name: /remove asin/i }));
      await addIdentifier(user, /ASIN/i, "B01ABC1234");

      payload = await submit(user);
      expect(payload.fields.identifiers).toEqual([
        { type: "asin", value: "B01ABC1234", source: "plugin" },
      ]);
      expect(payload.sources.identifiers).toBe("plugin");
    });

    it("omits both the entries and the intent when Identifiers is unchecked", async () => {
      const user = createUser();
      renderForm({
        result: makeResult({
          identifiers: [{ type: "asin", value: "B01ABC1234" }],
          title: "New Title",
        }),
      });
      await user.click(
        screen.getByRole("checkbox", { name: /apply identifiers/i }),
      );

      const payload = await submit(user);
      expect(payload.fields.identifiers).toBeUndefined();
      expect(payload.sources.identifiers).toBeUndefined();
    });
  });

  it("hides unchanged rows in the default Changed filter, shows them in All", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath, // low-priority → defaults ON
        subtitle: "",
      }),
      result: makeResult({ title: "New Title" }),
    });

    // Subtitle is unchanged (book has none, result has none) — should be
    // hidden under the default "Changed" filter.
    expect(
      screen.queryByRole("checkbox", { name: /apply subtitle/i }),
    ).toBeNull();

    // Title is changed — visible.
    expect(
      screen.getByRole("checkbox", { name: /apply title/i }),
    ).toBeInTheDocument();

    // Switch to "All" — subtitle row becomes visible.
    await user.click(screen.getByRole("button", { name: /^all$/i }));
    expect(
      screen.getByRole("checkbox", { name: /apply subtitle/i }),
    ).toBeInTheDocument();
  });

  it("checks an unchecked row once its value is edited, and not before", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath, // low-priority → defaults ON
      }),
      result: makeResult({ title: "New Title" }),
    });

    const checkbox = screen.getByRole("checkbox", { name: /apply title/i });
    await user.click(checkbox);
    expect(checkbox).toHaveAttribute("data-state", "unchecked");

    // Clicking in, moving the caret, and selecting or copying the text
    // change nothing, so the row stays unchecked.
    const input = screen.getByRole("textbox", { name: "Title" });
    await user.click(input);
    await user.dblClick(input);
    await user.copy();
    await user.keyboard("{End}{ArrowLeft}");
    expect(checkbox).toHaveAttribute("data-state", "unchecked");

    await user.keyboard("!");
    expect(checkbox).toHaveAttribute("data-state", "checked");

    await user.click(getApplyButton());
    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
    expect(applyMock.mock.calls[0][0].fields.title).toBe("New Titl!e");
  });

  it("checks an unchecked Cover row when the new cover is picked", async () => {
    const user = createUser();
    renderForm({
      // A page-based choice needs no image to load before it is offered.
      book: makeBook({
        files: [
          makeFile({
            file_type: FileTypeCBZ,
            cover_image_filename: "book.cover.jpg",
            cover_page: 0,
            page_count: 10,
          }),
        ],
      }),
      result: makeResult({ cover_page: 2 }),
    });

    const checkbox = screen.getByRole("checkbox", { name: /apply cover/i });
    await user.click(checkbox);
    expect(checkbox).toHaveAttribute("data-state", "unchecked");
    // Keeping the current cover is not applying one, and the row stays in
    // the Changed view so the new cover can still be picked.
    await user.click(screen.getByRole("button", { name: /keep current/i }));
    expect(checkbox).toHaveAttribute("data-state", "unchecked");

    await user.click(screen.getByRole("button", { name: /use new/i }));
    expect(checkbox).toHaveAttribute("data-state", "checked");

    await user.click(getApplyButton());
    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
    expect(applyMock.mock.calls[0][0].fields.cover_page).toBe(2);
  });

  it("compares the current cover and the new one large", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        files: [
          makeFile({
            file_type: FileTypeCBZ,
            cover_image_filename: "book.cover.jpg",
            // A page the user picked, drawn as a page too.
            cover_source: "manual",
            cover_page: 0,
            page_count: 10,
          }),
        ],
      }),
      result: makeResult({ cover_page: 2 }),
    });

    const compare = screen.getByRole("button", { name: "Compare covers" });
    // A click that leaves the button unfocused, as Safari's does.
    fireEvent.click(compare);
    const viewer = screen.getByRole("dialog", { name: "Some Title" });
    // Both pages as the reader renders them, not the cover made on import
    // beside a page.
    expect(within(viewer).getByAltText("Current cover")).toHaveAttribute(
      "src",
      expect.stringMatching(/\/page\/0\?/),
    );
    expect(within(viewer).getByAltText("New cover")).toHaveAttribute(
      "src",
      expect.stringMatching(/\/page\/2\?/),
    );

    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog", { name: "Some Title" })).toBeNull();
    expect(compare).toHaveFocus();
  });

  it("compares a comic's cover found beside it as the image it is", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        files: [
          makeFile({
            file_type: FileTypeCBZ,
            cover_image_filename: "book.cover.jpg",
            cover_source: "existing_cover",
            cover_page: 0,
            page_count: 10,
          }),
        ],
      }),
      result: makeResult({ cover_page: 2 }),
    });

    await user.click(screen.getByRole("button", { name: "Compare covers" }));
    const viewer = screen.getByRole("dialog", { name: "Some Title" });
    expect(
      within(viewer).getByAltText("Current cover").getAttribute("src"),
    ).not.toMatch(/\/page\//);
  });

  it("says there is nothing to change when the result matches the book", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Same Title",
        files: [makeFile({ name: "Same Title" })],
      }),
      result: makeResult({ title: "Same Title" }),
    });

    expect(screen.getByText(/^Nothing to change/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /show all fields/i }));
    expect(screen.queryByText(/^Nothing to change/)).toBeNull();
    expect(
      screen.getByRole("checkbox", { name: /apply title/i }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("checkbox", { name: /apply name/i }),
    ).toBeInTheDocument();
  });

  it("waits for a URL cover to load before saying there is nothing to change", async () => {
    const OriginalImage = globalThis.Image;
    const pending: (() => void)[] = [];
    class PendingImage {
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      naturalWidth = 0;
      naturalHeight = 0;
      set src(_v: string) {
        pending.push(() => this.onerror?.());
      }
    }
    // @ts-expect-error - jsdom Image stub
    globalThis.Image = PendingImage;
    try {
      renderForm({
        book: makeBook({
          title: "Same Title",
          files: [
            makeFile({
              name: "Same Title",
              cover_image_filename: "book.cover.jpg",
            }),
          ],
        }),
        result: makeResult({
          title: "Same Title",
          cover_url: "https://example.com/cover.jpg",
        }),
      });
      // The new cover may still turn out bigger, a proposed change.
      expect(screen.queryByText(/^Nothing to change/)).toBeNull();

      act(() => pending.forEach((settle) => settle()));
      expect(await screen.findByText(/^Nothing to change/)).toBeInTheDocument();
    } finally {
      globalThis.Image = OriginalImage;
    }
  });

  it("opens the File section when a cover that loads late is proposed", async () => {
    const OriginalImage = globalThis.Image;
    const pending: (() => void)[] = [];
    class LoadingImage {
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      naturalWidth = 600;
      naturalHeight = 900;
      set src(_v: string) {
        pending.push(() => this.onload?.());
      }
    }
    // @ts-expect-error - jsdom Image stub
    globalThis.Image = LoadingImage;
    try {
      renderForm({
        book: makeBook({
          title: "Old Title",
          title_source: DataSourceFilepath,
          files: [makeFile({ name: "New Title" })],
        }),
        result: makeResult({
          title: "New Title",
          cover_url: "https://example.com/cover.jpg",
        }),
      });
      // Nothing in the File section is proposed until the cover loads.
      expect(
        screen.queryByRole("button", { name: /toggle file section/i }),
      ).toBeNull();

      act(() => pending.forEach((load) => load()));

      expect(
        await screen.findByRole("checkbox", { name: /apply cover/i }),
      ).toHaveAttribute("data-state", "checked");
      expect(
        screen.getByRole("button", { name: /toggle file section/i }),
      ).toHaveAttribute("aria-expanded", "true");
    } finally {
      globalThis.Image = OriginalImage;
    }
  });

  it("doesn't re-check a cover the user unchecked when the book refreshes", async () => {
    const OriginalImage = globalThis.Image;
    const pending: (() => void)[] = [];
    class LoadingImage {
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      naturalWidth = 0;
      naturalHeight = 0;
      set src(v: string) {
        // The plugin's cover is the bigger one, so it is proposed.
        const size = v.startsWith("https://example.com") ? 2 : 1;
        pending.push(() => {
          this.naturalWidth = 600 * size;
          this.naturalHeight = 900 * size;
          this.onload?.();
        });
      }
    }
    // @ts-expect-error - jsdom Image stub
    globalThis.Image = LoadingImage;
    const loadAll = () => act(() => pending.splice(0).forEach((l) => l()));
    try {
      const user = createUser();
      const queryClient = new QueryClient();
      const result = makeResult({
        title: "New Title",
        cover_url: "https://example.com/cover.jpg",
      });
      const tree = (updatedAt: string) => (
        <QueryClientProvider client={queryClient}>
          <Dialog open>
            <IdentifyReviewForm
              book={makeBook({
                title: "Old Title",
                title_source: DataSourceFilepath,
                files: [
                  makeFile({
                    name: "New Title",
                    cover_image_filename: "book.cover.jpg",
                    updated_at: updatedAt,
                  }),
                ],
              })}
              onBack={vi.fn()}
              onClose={vi.fn()}
              result={result}
            />
          </Dialog>
        </QueryClientProvider>
      );
      const view = render(tree("2024-01-01T00:00:00Z"));
      loadAll();
      const checkbox = await screen.findByRole("checkbox", {
        name: /apply cover/i,
      });
      await user.click(checkbox);
      expect(checkbox).toHaveAttribute("data-state", "unchecked");

      // A refresh changes the file's cover URL, so its dimensions load again.
      view.rerender(tree("2024-02-01T00:00:00Z"));
      loadAll();

      expect(
        await screen.findByRole("checkbox", { name: /apply cover/i }),
      ).toHaveAttribute("data-state", "unchecked");
    } finally {
      globalThis.Image = OriginalImage;
    }
  });

  it("doesn't count picking the page that is already the cover as a change", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath,
        files: [
          makeFile({
            file_type: FileTypeCBZ,
            name: "New Title",
            cover_image_filename: "book.cover.jpg",
            cover_page: 2,
            page_count: 10,
          }),
        ],
      }),
      result: makeResult({ title: "New Title", cover_page: 2 }),
    });
    expect(getApplyButton()).toHaveTextContent(/^Apply 1 change$/);
    await user.click(screen.getByRole("button", { name: /^all$/i }));
    const toggle = screen.getByRole("button", { name: /toggle file section/i });
    if (toggle.getAttribute("aria-expanded") === "false") {
      await user.click(toggle);
    }

    await user.click(screen.getByRole("button", { name: /use new/i }));

    expect(getApplyButton()).toHaveTextContent(/^Apply 1 change$/);
  });

  it("doesn't wait on a cover the plugin may not set", () => {
    const OriginalImage = globalThis.Image;
    class PendingImage {
      onload: (() => void) | null = null;
      onerror: (() => void) | null = null;
      set src(_v: string) {}
    }
    // @ts-expect-error - jsdom Image stub
    globalThis.Image = PendingImage;
    try {
      renderForm({
        book: makeBook({
          title: "Same Title",
          files: [
            makeFile({
              name: "Same Title",
              cover_image_filename: "book.cover.jpg",
            }),
          ],
        }),
        result: makeResult({
          title: "Same Title",
          cover_url: "https://example.com/cover.jpg",
          disabled_fields: ["cover"],
        }),
      });

      expect(screen.getByText(/^Nothing to change/)).toBeInTheDocument();
    } finally {
      globalThis.Image = OriginalImage;
    }
  });

  it("keeps the sections open when Restore suggestions puts the values back", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Same Title",
        files: [makeFile({ name: "Same Title" })],
      }),
      result: makeResult({ title: "Same Title" }),
    });
    await user.click(screen.getByRole("button", { name: /show all fields/i }));
    await user.type(screen.getByRole("textbox", { name: "Subtitle" }), "x");

    await user.click(
      screen.getByRole("button", { name: /restore suggestions/i }),
    );

    expect(screen.getByRole("textbox", { name: "Subtitle" })).toHaveValue("");
    expect(
      screen.getByRole("checkbox", { name: /apply name/i }),
    ).toBeInTheDocument();
  });

  it("checks an unchecked Abridged row when a value is picked", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({ files: [makeFile({ abridged: true })] }),
      result: makeResult({ abridged: true, title: "New Title" }),
    });
    await user.click(screen.getByRole("button", { name: /^all$/i }));
    const toggle = screen.getByRole("button", { name: /toggle file section/i });
    if (toggle.getAttribute("aria-expanded") === "false") {
      await user.click(toggle);
    }
    const checkbox = screen.getByRole("checkbox", { name: /apply abridged/i });
    expect(checkbox).toHaveAttribute("data-state", "unchecked");

    await user.click(screen.getByRole("combobox", { name: /abridged value/i }));
    await user.click(screen.getByRole("option", { name: "Unabridged" }));

    expect(checkbox).toHaveAttribute("data-state", "checked");
  });

  it("can't apply when every checked row is back to its saved value", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath,
        files: [makeFile({ name: "New Title" })],
      }),
      result: makeResult({ title: "New Title" }),
    });
    expect(getApplyButton()).toHaveTextContent(/^Apply 1 change$/);

    const input = screen.getByRole("textbox", { name: "Title" });
    await user.clear(input);
    await user.type(input, "Old Title");

    expect(getApplyButton()).toHaveTextContent(/^Apply changes$/);
    expect(getApplyButton()).toBeDisabled();
  });

  it("offers nothing that does nothing when the result matches the book", () => {
    renderForm({
      book: makeBook({
        title: "Same Title",
        files: [makeFile({ name: "Same Title" })],
      }),
      result: makeResult({ title: "Same Title" }),
    });

    expect(screen.getByRole("checkbox", { name: "Apply all" })).toBeDisabled();
    expect(
      screen.getByRole("button", { name: /restore suggestions/i }),
    ).toBeDisabled();
  });

  it("leaves an unchecked row unchecked when its picker opens and closes without a choice", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({ title_source: DataSourceFilepath }),
      result: makeResult({ title: "New Title" }),
    });
    await user.click(screen.getByRole("button", { name: /^all$/i }));
    const checkbox = screen.getByRole("checkbox", { name: /apply tags/i });
    expect(checkbox).toHaveAttribute("data-state", "unchecked");

    await user.click(screen.getByRole("combobox", { name: "Tags" }));
    await user.keyboard("{Escape}");
    expect(checkbox).toHaveAttribute("data-state", "unchecked");
  });

  it("counts a checked row edited back to its saved value as no change", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({ title: "Old Title", title_source: DataSourceFilepath }),
      result: makeResult({ title: "New Title" }),
    });
    expect(getApplyButton()).toHaveTextContent(/^Apply 2 changes$/);

    const input = screen.getByRole("textbox", { name: "Title" });
    await user.clear(input);
    await user.type(input, "Old Title");

    expect(
      screen.getByRole("checkbox", { name: /apply title/i }),
    ).toHaveAttribute("data-state", "checked");
    expect(getApplyButton()).toHaveTextContent(/^Apply 1 change$/);
    expect(screen.getByText(/1 change proposed/)).toBeInTheDocument();
  });

  it("Restore suggestions resets the form", async () => {
    const user = createUser();
    renderForm({
      book: makeBook({
        title: "Old Title",
        title_source: DataSourceFilepath, // low-priority → defaults ON
      }),
      result: makeResult({ title: "New Title" }),
    });

    // Uncheck title
    const titleCheckbox = screen.getByRole("checkbox", {
      name: /apply title/i,
    });
    await user.click(titleCheckbox);
    expect(titleCheckbox).toHaveAttribute("data-state", "unchecked");

    // Click Restore
    await user.click(
      screen.getByRole("button", { name: /restore suggestions/i }),
    );

    expect(titleCheckbox).toHaveAttribute("data-state", "checked");
  });

  // Series memberships carry their own aggregate source (books.series_source),
  // distinct from a Series resource's name source. It drives the default
  // checkbox like every other book-level field, and the submitted intent
  // reports whether the final memberships equal the proposal.
  describe("series provenance", () => {
    const savedSeriesBook = (seriesSource: Book["series_source"]) =>
      makeBook({
        series_source: seriesSource,
        book_series: [
          {
            book_id: 1,
            series_id: 10,
            series_number: 1,
            sort_order: 1,
            series: { id: 10, library_id: 1, name: "Some Series" },
          } as never,
        ],
      });

    const submit = async (user: ReturnType<typeof createUser>) => {
      await user.click(getApplyButton());
      await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
      return applyMock.mock.calls[0][0];
    };

    it("defaults Series OFF when the membership source is manual", async () => {
      const user = createUser();
      renderForm({
        book: savedSeriesBook(DataSourceManual),
        result: makeResult({ series: "Other Series", series_number: 2 }),
      });
      await user.click(
        screen.getByRole("button", { name: /toggle book section/i }),
      );
      expect(
        screen.getByRole("checkbox", { name: "Apply Series" }),
      ).toHaveAttribute("data-state", "unchecked");
    });

    it("defaults Series ON when the membership source is low-priority", () => {
      renderForm({
        book: savedSeriesBook(DataSourceEPUBMetadata),
        result: makeResult({ series: "Other Series", series_number: 2 }),
      });
      expect(
        screen.getByRole("checkbox", { name: "Apply Series" }),
      ).toHaveAttribute("data-state", "checked");
    });

    it("sends plugin when the proposed memberships are accepted", async () => {
      const user = createUser();
      renderForm({
        book: savedSeriesBook(DataSourceEPUBMetadata),
        result: makeResult({
          series: "Other Series",
          series_number: 1,
          series_number_end: 3,
          series_number_unit: "volume",
        }),
      });
      const payload = await submit(user);
      expect(payload.fields.series).toEqual([
        {
          name: "Other Series",
          number: 1,
          series_number_end: 3,
          series_number_unit: "volume",
        },
      ]);
      expect(payload.sources.series).toBe("plugin");
    });

    it("sends user when a series number is edited, and plugin once restored", async () => {
      const user = createUser();
      renderForm({
        book: savedSeriesBook(DataSourceEPUBMetadata),
        result: makeResult({ series: "Other Series", series_number: 2 }),
      });
      const start = screen.getByRole("spinbutton", { name: "Series start" });
      await user.clear(start);
      await user.type(start, "5");
      await user.click(getApplyButton());
      await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
      expect(applyMock.mock.calls[0][0].sources.series).toBe("user");

      applyMock.mockClear();
      await user.clear(start);
      await user.type(start, "2");
      await user.click(getApplyButton());
      await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
      expect(applyMock.mock.calls[0][0].sources.series).toBe("plugin");
    });

    it("sends user for an Explicit Clear", async () => {
      const user = createUser();
      renderForm({
        book: savedSeriesBook(DataSourceEPUBMetadata),
        result: makeResult({ series: "Other Series", series_number: 2 }),
      });
      await user.click(
        await screen.findByRole("button", { name: /remove other series/i }),
      );
      const payload = await submit(user);
      expect(payload.fields.series).toEqual([]);
      expect(payload.sources.series).toBe("user");
    });

    it("shows reordered memberships as changed and sends user", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({
          series_source: DataSourceEPUBMetadata,
          book_series: [
            {
              book_id: 1,
              series_id: 10,
              series_number: 1,
              sort_order: 1,
              series: { id: 10, library_id: 1, name: "Alpha Ser" },
            } as never,
            {
              book_id: 1,
              series_id: 11,
              series_number: 2,
              sort_order: 2,
              series: { id: 11, library_id: 1, name: "Beta Ser" },
            } as never,
          ],
        }),
      });
      await user.click(screen.getByRole("button", { name: "All" }));
      await user.click(
        screen.getByRole("button", { name: "Toggle BOOK section" }),
      );
      await user.click(screen.getByRole("checkbox", { name: "Apply Series" }));
      // Rebuild the same two memberships in the opposite order.
      await user.click(
        screen.getByRole("button", { name: "Remove Alpha Ser" }),
      );
      await user.click(screen.getByText(/^Add Series/i));
      await user.type(
        screen.getByPlaceholderText("Search series..."),
        "Alpha Ser",
      );
      await user.click(
        screen.getByRole("option", { name: 'Create new series "Alpha Ser"' }),
      );
      const starts = screen.getAllByRole("spinbutton", {
        name: "Series start",
      });
      expect(starts).toHaveLength(2);
      await user.type(starts[1], "1");

      await user.click(screen.getByRole("button", { name: "Changed" }));
      expect(
        screen.getByRole("checkbox", { name: "Apply Series" }),
      ).toBeChecked();
      const payload = await submit(user);
      expect(payload.fields.series).toEqual([
        {
          name: "Beta Ser",
          number: 2,
          series_number_end: undefined,
          series_number_unit: undefined,
        },
        {
          name: "Alpha Ser",
          number: 1,
          series_number_end: undefined,
          series_number_unit: undefined,
        },
      ]);
      expect(payload.sources.series).toBe("user");
    });

    it("omits both the memberships and the intent when Series is unchecked", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({
          title: "Old Title",
          title_source: DataSourceFilepath,
        }),
        result: makeResult({
          title: "New Title",
          series: "Other Series",
          series_number: 2,
        }),
      });
      await user.click(screen.getByRole("checkbox", { name: "Apply Series" }));
      const payload = await submit(user);
      expect(payload.fields).not.toHaveProperty("series");
      expect(payload.sources).not.toHaveProperty("series");
      expect(payload.sources.title).toBe("plugin");
    });
  });
  // Abridged is a nullable boolean, so the form needs three distinct final
  // values: true, false, and cleared. A plugin can propose `false`, and
  // restoring that proposal must send `false` with plugin intent, not a clear.
  describe("abridged control", () => {
    const getAbridgedSelect = () =>
      screen.getByRole("combobox", { name: /abridged value/i });

    const choose = async (
      user: ReturnType<typeof createUser>,
      option: string,
    ) => {
      await user.click(getAbridgedSelect());
      await user.click(screen.getByRole("option", { name: option }));
    };

    const submit = async (user: ReturnType<typeof createUser>) => {
      await user.click(getApplyButton());
      await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));
      return applyMock.mock.calls[0][0];
    };

    it("restores a false proposal as a Proposal Acceptance", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({ files: [makeFile({ abridged: true })] }),
        result: makeResult({ abridged: false }),
      });

      // The proposal is applied by default. Show all rows first: choosing
      // the saved value makes the row unchanged, which the Changed filter
      // would hide before the value is restored.
      await user.click(screen.getByRole("button", { name: /^all$/i }));
      await choose(user, "Abridged");
      await choose(user, "Unabridged");

      const payload = await submit(user);
      expect(payload.fields.abridged).toBe(false);
      expect(payload.sources.abridged).toBe("plugin");
    });

    it("sends a manually chosen false with user intent", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({ files: [makeFile({ abridged: true })] }),
        result: makeResult({ abridged: true }),
      });

      await user.click(screen.getByRole("button", { name: /^all$/i }));
      await user.click(
        screen.getByRole("checkbox", { name: /apply abridged/i }),
      );
      await choose(user, "Unabridged");

      const payload = await submit(user);
      expect(payload.fields.abridged).toBe(false);
      expect(payload.sources.abridged).toBe("user");
    });

    it("sends an Explicit Clear as null with user intent", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({ files: [makeFile({ abridged: true })] }),
        result: makeResult({ abridged: true }),
      });

      await user.click(screen.getByRole("button", { name: /^all$/i }));
      await user.click(
        screen.getByRole("checkbox", { name: /apply abridged/i }),
      );
      await choose(user, "Not set");

      const payload = await submit(user);
      expect(payload.fields.abridged).toBeNull();
      expect(payload.sources.abridged).toBe("user");
    });

    it("omits the field entirely when Abridged is unchecked", async () => {
      const user = createUser();
      renderForm({
        book: makeBook({ files: [makeFile({ abridged: true })] }),
        result: makeResult({ abridged: false }),
      });

      await user.click(
        screen.getByRole("checkbox", { name: /apply abridged/i }),
      );

      const payload = await submit(user);
      expect(payload.fields).not.toHaveProperty("abridged");
      expect(payload.sources).not.toHaveProperty("abridged");
    });
  });
});

// An Upload's Accept all applies what the review would without opening it,
// so the two must send the same.
describe("the review's payload without the form", () => {
  beforeEach(() => {
    applyMock.mockReset();
    applyMock.mockResolvedValue({ warnings: [] });
  });

  const pageUrl = (_file: File, page: number) => `/page/${page}`;
  const book = () =>
    makeBook({
      title: "Dune",
      title_source: DataSourceFilepath,
      description: "",
      files: [
        makeFile({
          name: "Dune",
          identifiers: [{ type: "asin", value: "B000" } as FileIdentifier],
        }),
      ],
    });
  const result = () =>
    makeResult({
      title: "Dune (Deluxe)",
      description: "A desert planet.",
      publisher: "Ace",
      genres: ["Science Fiction"],
      identifiers: [{ type: "isbn_13", value: "9780441013593" }],
    });

  it("is what Apply sends from a review left as it opened", async () => {
    const user = createUser();
    renderForm({ book: book(), result: result(), layout: "page" });
    await user.click(getApplyButton());
    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));

    const computed = await reviewPayload({
      book: book(),
      result: result(),
      pageUrl,
    });
    expect(computed).toEqual({ payload: applyMock.mock.calls[0][0] });
    expect(applyMock.mock.calls[0][0].fields.title).toBe("Dune (Deluxe)");
  });

  it("leaves the Book's fields alone for a File that changes only its own", async () => {
    const user = createUser();
    renderForm({ book: book(), result: result(), bookFieldsOff: true });
    await user.click(getApplyButton());
    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));

    const sent = applyMock.mock.calls[0][0];
    expect(sent.fields).not.toHaveProperty("title");
    expect(sent.fields).not.toHaveProperty("description");
    expect(sent.fields.publisher).toBe("Ace");
    expect(
      await reviewPayload({
        book: book(),
        result: result(),
        bookFieldsOff: true,
        pageUrl,
      }),
    ).toEqual({ payload: sent });
  });

  it("applies the user's changes from the draft they left", async () => {
    const user = createUser();
    let draft: IdentifyDraft | undefined;
    renderForm({
      book: book(),
      result: result(),
      onDraftChange: (d) => {
        draft = d;
      },
    });
    const title = screen.getByLabelText(/^Title$/);
    await user.clear(title);
    await user.type(title, "Dune: Mine");
    await user.click(getApplyButton());
    await waitFor(() => expect(applyMock).toHaveBeenCalledTimes(1));

    expect(draft?.title).toBe("Dune: Mine");
    expect(
      await reviewPayload({ book: book(), result: result(), draft, pageUrl }),
    ).toEqual({ payload: applyMock.mock.calls[0][0] });
  });

  it("forgets the draft once the user undoes their change", async () => {
    const user = createUser();
    const drafts: Array<IdentifyDraft | undefined> = [];
    renderForm({
      book: book(),
      result: result(),
      onDraftChange: (d) => drafts.push(d),
    });
    const titleCheckbox = screen.getByRole("checkbox", {
      name: /apply title/i,
    });
    await user.click(titleCheckbox);
    await waitFor(() =>
      expect(drafts[drafts.length - 1]?.decisions.title).toBe(false),
    );
    await user.click(titleCheckbox);
    await waitFor(() => expect(drafts[drafts.length - 1]).toBeUndefined());
  });

  it("refuses a draft whose title is blank", async () => {
    const first = await reviewPayload({
      book: book(),
      result: result(),
      pageUrl,
    });
    expect("payload" in first).toBe(true);
    const user = createUser();
    let draft: IdentifyDraft | undefined;
    renderForm({
      book: book(),
      result: result(),
      onDraftChange: (d) => {
        draft = d;
      },
    });
    await user.clear(screen.getByLabelText(/^Title$/));
    await waitFor(() => expect(draft?.title).toBe(""));
    expect(
      await reviewPayload({ book: book(), result: result(), draft, pageUrl }),
    ).toEqual({ error: "Title cannot be blank" });
  });
});
