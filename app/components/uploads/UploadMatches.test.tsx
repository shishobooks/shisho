import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { PluginSearchResult } from "@/hooks/queries/plugins";
import { QueryKey as UploadsQueryKey } from "@/hooks/queries/uploads";
import { API, ShishoAPIError } from "@/libraries/api";
import { ALL_PERMISSIONS, setAuth } from "@/testing/auth";
import type {
  Book,
  PluginSearchResponse,
  UploadMetadataResponse,
  UploadResponse,
} from "@/types";

import { resetUploadMatches } from "./matchStore";
import { UploadMatches } from "./UploadMatches";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));
// The review's pickers search the library's names.
vi.mock("@/hooks/queries/entity-search", () => ({
  usePeopleSearch: () => ({ data: [], isLoading: false }),
  useAuthorSearch: () => ({ data: [], isLoading: false }),
  useParentPublisherSearch: () => ({ data: [], isLoading: false }),
  useSeriesSearch: () => ({ data: [], isLoading: false }),
  usePublisherSearch: () => ({ data: [], isLoading: false }),
  useGenreSearch: () => ({ data: [], isLoading: false }),
  useTagSearch: () => ({ data: [], isLoading: false }),
  useGenreItemCounts: () => new Map(),
  useTagItemCounts: () => new Map(),
}));

const bookOf = (id: number, title: string, fileIds: number[]): Book =>
  ({
    id,
    library_id: 1,
    filepath: `/books/${title}`,
    title,
    title_source: "epub_metadata",
    sort_title: title,
    sort_title_source: "epub_metadata",
    author_source: "epub_metadata",
    authors: [{ role: "", person: { name: "Ann Author" } }],
    created_at: "",
    updated_at: "2024-01-01T00:00:00Z",
    files: fileIds.map((fid) => ({
      id: fid,
      book_id: id,
      library_id: 1,
      filepath: `/books/${title}/${fid}.epub`,
      file_type: "epub",
      file_role: "main",
      filesize_bytes: 1000,
      name: fid === fileIds[0] ? title : `${title} ${fid}`,
      display_name: fid === fileIds[0] ? title : `${title} ${fid}`,
      created_at: "",
      updated_at: "2024-01-01T00:00:00Z",
      narrators: [],
      identifiers: [],
    })),
  }) as unknown as Book;

const resultOf = (
  title: string,
  confidence: number,
  overrides: Partial<PluginSearchResult> = {},
): PluginSearchResult =>
  ({
    title,
    subtitle: "",
    authors: [],
    narrators: [],
    series: "",
    genres: [],
    tags: [],
    description: `About ${title}`,
    publisher: "Press",
    url: "",
    cover_mime_type: "",
    cover_url: "",
    duration: 0,
    bitrate_bps: 0,
    identifiers: [],
    chapters: [],
    confidence,
    plugin_scope: "local",
    plugin_id: "alpha",
    plugin_name: "Alpha",
    ...overrides,
  }) as PluginSearchResult;

const matchOf = (
  fileId: number,
  bookId: number,
  overrides: Partial<UploadMetadataResponse> = {},
): UploadMetadataResponse => ({
  id: fileId,
  upload_book_id: bookId,
  book_id: bookId,
  file_id: fileId,
  position: 0,
  mode: "identify",
  state: "identify",
  sets_book: true,
  plugin_scope: null,
  plugin_id: null,
  plugin_name: null,
  confidence: null,
  error: null,
  ...overrides,
});

const uploadWith = (matches: UploadMetadataResponse[]): UploadResponse =>
  ({
    id: 3,
    revision: 1,
    books: [],
    files: [],
    audiobooks: [],
    library_books: [],
    matches,
    metadata: "identify",
    questions_left: 0,
    pending: true,
    complete: false,
  }) as unknown as UploadResponse;

const flush = () =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(50);
  });

const searchOf = (results: PluginSearchResult[]): PluginSearchResponse => ({
  results,
  searched_plugins: [
    { plugin_scope: "local", plugin_id: "alpha", plugin_name: "Alpha" },
  ],
  total_plugins: 1,
});

/**
 * Renders the matches of upload, the server answering each Book and
 * search from books and searches (by the query searched for).
 */
const renderMatches = ({
  upload,
  books,
  searches,
}: {
  upload: UploadResponse;
  books: Book[];
  searches: Record<string, PluginSearchResponse | Error>;
}) => {
  const request = vi
    .spyOn(API, "request")
    .mockImplementation(async (method, path, body) => {
      const bookMatch = /^\/books\/(\d+)$/.exec(path);
      if (bookMatch) {
        return books.find((b) => b.id === Number(bookMatch[1]));
      }
      if (path === "/plugins/search") {
        const found = searches[(body as { query: string }).query];
        if (found instanceof Error) throw found;
        return found ?? searchOf([]);
      }
      if (path === "/plugins/apply") return { warnings: [] };
      if (path === "/uploads/current") return upload;
      if (method === "GET") return [];
      return upload;
    });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  client.setQueryData([UploadsQueryKey.CurrentUpload], upload);
  const viewOf = (u: UploadResponse) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <UploadMatches upload={u} />
      </MemoryRouter>
    </QueryClientProvider>
  );
  const rendered = render(viewOf(upload));
  return {
    request,
    /** Renders again, with next as the Upload when it changed. */
    rerender: (next: UploadResponse = upload) =>
      rendered.rerender(viewOf(next)),
    unmount: rendered.unmount,
    remount: () => render(viewOf(upload)),
    user: userEvent.setup({ advanceTimers: vi.advanceTimersByTime }),
  };
};

type Write = [path: string, body: Record<string, unknown> | undefined];

const writes = (request: ReturnType<typeof vi.spyOn>): Write[] =>
  request.mock.calls
    .filter((call: unknown[]) => call[0] !== "GET")
    .filter((call: unknown[]) => call[1] !== "/plugins/search")
    .map((call: unknown[]) => [call[1], call[2]] as Write);

const rowTitles = (list: HTMLElement) =>
  within(list)
    .getAllByRole("heading", { level: 3 })
    .map((h) => h.textContent?.replace(/EPUB$/, "").trim());

describe("UploadMatches", () => {
  beforeEach(() => {
    vi.stubGlobal("__APP_VERSION__", "test");
    setAuth({ permissions: ALL_PERMISSIONS });
    resetUploadMatches();
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  const twoBooks = () => ({
    upload: uploadWith([matchOf(11, 1), matchOf(21, 2), matchOf(31, 3)]),
    books: [
      bookOf(1, "Dune", [11]),
      bookOf(2, "Neuromancer", [21]),
      bookOf(3, "Mystery", [31]),
    ],
    searches: {
      Dune: searchOf([resultOf("Dune", 0.95), resultOf("Dune Messiah", 0.3)]),
      Neuromancer: searchOf([resultOf("Neuromancer", 0.4)]),
      Mystery: searchOf([]),
    },
  });

  it("lists each File's best match, the least certain first, and files with no match apart", async () => {
    renderMatches(twoBooks());
    await flush();
    await flush();

    const list = screen.getByRole("list", { name: "Matches" });
    expect(rowTitles(list)).toEqual(["Neuromancer", "Dune"]);
    expect(within(list).getByText("40%")).toBeInTheDocument();
    expect(within(list).getByText("95%")).toBeInTheDocument();
    expect(
      within(list).getAllByText(/Searched for “Dune” by Ann Author/),
    ).toHaveLength(1);
    const unmatched = screen.getByRole("list", { name: "Unmatched files" });
    expect(rowTitles(unmatched)).toEqual(["Mystery"]);
    expect(within(unmatched).getByText("No match found")).toBeInTheDocument();
  });

  it("accepts every match, weak ones too, and leaves files with no match", async () => {
    const { request, user } = renderMatches(twoBooks());
    await flush();
    await flush();

    await user.click(screen.getByRole("button", { name: "Accept 2 matches" }));
    await flush();

    const sent = writes(request);
    const applied = sent.filter(([path]) => path === "/plugins/apply");
    expect(
      applied.map(([, body]) => (body as { file_id: number }).file_id),
    ).toEqual(expect.arrayContaining([11, 21]));
    expect(applied).toHaveLength(2);
    expect(
      applied.find(([, b]) => (b as { file_id: number }).file_id === 21)?.[1],
    ).toMatchObject({
      fields: { description: "About Neuromancer", publisher: "Press" },
    });
    expect(sent).toEqual(
      expect.arrayContaining([
        ["/uploads/current/matches/11", { upload_id: 3, outcome: "accepted" }],
        ["/uploads/current/matches/21", { upload_id: 3, outcome: "accepted" }],
      ]),
    );
    expect(sent.some(([path]) => path === "/uploads/current/matches/31")).toBe(
      false,
    );
  });

  it("says a match that failed to apply failed, and keeps its File listed", async () => {
    const setup = twoBooks();
    const { request, user } = renderMatches(setup);
    await flush();
    await flush();
    const original = request.getMockImplementation()!;
    request.mockImplementation(async (method, path, body) => {
      if (
        path === "/plugins/apply" &&
        (body as { file_id: number }).file_id === 21
      ) {
        throw new ShishoAPIError(
          "The plugin's cover couldn't be saved.",
          "invalid_state",
          422,
        );
      }
      return original(method, path, body);
    });

    await user.click(screen.getByRole("button", { name: "Accept 2 matches" }));
    await flush();

    expect(
      screen.getByText("The plugin's cover couldn't be saved."),
    ).toBeInTheDocument();
    expect(
      writes(request).some(([path]) => path === "/uploads/current/matches/21"),
    ).toBe(false);
  });

  it("only records a match applied before its settle failed, rather than applying it twice", async () => {
    const { request, user } = renderMatches({
      upload: uploadWith([matchOf(11, 1)]),
      books: [bookOf(1, "Dune", [11])],
      searches: { Dune: searchOf([resultOf("Dune", 0.9)]) },
    });
    await flush();
    await flush();
    const original = request.getMockImplementation()!;
    let failSettle = true;
    request.mockImplementation(async (method, path, body) => {
      if (path === "/uploads/current/matches/11" && failSettle) {
        throw new ShishoAPIError("Shisho is busy.", "conflict", 409);
      }
      return original(method, path, body);
    });

    await user.click(screen.getByRole("button", { name: "Accept" }));
    await flush();
    expect(screen.getByText("Shisho is busy.")).toBeInTheDocument();

    failSettle = false;
    await user.click(screen.getByRole("button", { name: "Accept" }));
    await flush();
    const sent = writes(request);
    expect(sent.filter(([path]) => path === "/plugins/apply")).toHaveLength(1);
    expect(
      sent.filter(([path]) => path === "/uploads/current/matches/11"),
    ).toHaveLength(2);
  });

  it("changes only a later File's own fields by default", async () => {
    const { request, user } = renderMatches({
      upload: uploadWith([matchOf(12, 1, { sets_book: false })]),
      books: [bookOf(1, "Dune", [11, 12])],
      searches: { "Dune 12": searchOf([resultOf("Dune Deluxe", 0.9)]) },
    });
    await flush();
    await flush();

    await user.click(screen.getByRole("button", { name: "Accept" }));
    await flush();

    const [[, body]] = writes(request).filter(
      ([path]) => path === "/plugins/apply",
    );
    expect(body).toMatchObject({ file_id: 12, fields: { publisher: "Press" } });
    expect((body as { fields: object }).fields).not.toHaveProperty("title");
    expect((body as { fields: object }).fields).not.toHaveProperty(
      "description",
    );
  });

  it("skips every File still listed once the user confirms", async () => {
    const { request, user } = renderMatches(twoBooks());
    await flush();

    await user.click(screen.getByRole("button", { name: "Skip all" }));
    await flush();
    expect(writes(request)).toEqual([]);
    const dialog = screen.getByRole("dialog", { name: "Skip every match?" });
    await user.click(within(dialog).getByRole("button", { name: "Skip all" }));
    await flush();

    expect(writes(request)).toEqual([
      [
        "/uploads/current/matches/skip",
        { upload_id: 3, file_ids: [11, 21, 31] },
      ],
    ]);
  });

  it("skips only the Files listed when Skip all was chosen", async () => {
    const fixture = twoBooks();
    const { request, rerender, user } = renderMatches({
      ...fixture,
      books: [...fixture.books, bookOf(4, "Arrakis", [41])],
    });
    await flush();

    await user.click(screen.getByRole("button", { name: "Skip all" }));
    // Another Book is added while the user reads the dialog.
    rerender(
      uploadWith([
        matchOf(11, 1),
        matchOf(21, 2),
        matchOf(31, 3),
        matchOf(41, 4),
      ]),
    );
    await flush();
    const dialog = screen.getByRole("dialog", { name: "Skip every match?" });
    expect(dialog).toHaveTextContent("3 files in all");
    await user.click(within(dialog).getByRole("button", { name: "Skip all" }));
    await flush();

    expect(writes(request)).toEqual([
      [
        "/uploads/current/matches/skip",
        { upload_id: 3, file_ids: [11, 21, 31] },
      ],
    ]);
  });

  it("shows a plugin that failed as failed", async () => {
    renderMatches({
      upload: uploadWith([matchOf(11, 1)]),
      books: [bookOf(1, "Dune", [11])],
      searches: {
        Dune: {
          results: [],
          errors: [
            {
              plugin_scope: "local",
              plugin_id: "beta",
              plugin_name: "Beta",
              message: "Beta is down.",
            },
          ],
          total_plugins: 1,
        },
      },
    });
    await flush();
    await flush();

    expect(screen.getByText("Beta failed: Beta is down.")).toBeInTheDocument();
    expect(screen.queryByText("No match found")).toBeNull();
  });

  it("says where Files named alike are, as an audiobook split in two", async () => {
    const split = bookOf(1, "Two Rivers", [11, 12]);
    split.files = split.files!.map((f, i) => ({
      ...f,
      file_type: "mp3",
      name: "Two Rivers",
      display_name: "Two Rivers",
      filepath: `/books/Two Rivers/Disc ${i + 1}/Track 01.mp3`,
    }));
    renderMatches({
      upload: uploadWith([
        matchOf(11, 1),
        matchOf(12, 1, { sets_book: false }),
      ]),
      books: [split],
      searches: {},
    });
    await flush();
    await flush();

    expect(
      screen.getByText("Two Rivers · …/Disc 1/Track 01.mp3"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Two Rivers · …/Disc 2/Track 01.mp3"),
    ).toBeInTheDocument();
  });

  it("leaves the path off Files named alike in different formats", async () => {
    const both = bookOf(1, "Glass Harbor", [11, 12]);
    both.files = both.files!.map((f, i) => ({
      ...f,
      file_type: i === 0 ? "epub" : "mp3",
      name: "Glass Harbor",
      display_name: "Glass Harbor",
      filepath: `/books/Glass Harbor/Glass Harbor.${i === 0 ? "epub" : "mp3"}`,
    }));
    renderMatches({
      upload: uploadWith([
        matchOf(11, 1),
        matchOf(12, 1, { sets_book: false }),
      ]),
      books: [both],
      searches: {},
    });
    await flush();
    await flush();

    expect(screen.queryByText(/…\//)).toBeNull();
  });

  it("names the plugin alone for a match with no title of its own", async () => {
    renderMatches({
      upload: uploadWith([matchOf(11, 1)]),
      books: [bookOf(1, "Dune", [11])],
      searches: { Dune: searchOf([resultOf("", 0.9)]) },
    });
    await flush();
    await flush();

    const row = screen.getByRole("list", { name: "Matches" });
    expect(within(row).getByText("Alpha")).toBeInTheDocument();
    expect(within(row).queryByText(/·/)).toBeNull();
    expect(
      screen.getByRole("button", { name: "Accept 1 match" }),
    ).toBeInTheDocument();
  });

  it("says why a plugin failed without its stack", async () => {
    renderMatches({
      upload: uploadWith([matchOf(11, 1)]),
      books: [bookOf(1, "Dune", [11])],
      searches: {
        Dune: {
          results: [],
          errors: [
            {
              plugin_scope: "local",
              plugin_id: "beta",
              plugin_name: "Beta",
              message:
                "metadataEnricher.search failed: Error: Beta is down at search (<eval>:250:15(3))",
            },
          ],
          total_plugins: 1,
        },
      },
    });
    await flush();
    await flush();

    expect(screen.getByText("Beta failed: Beta is down")).toBeInTheDocument();
  });

  it("keeps an unmatched row where it is while the user searches again", async () => {
    const setup = twoBooks();
    const { user } = renderMatches({
      ...setup,
      searches: {
        ...setup.searches,
        "Mystery Found": searchOf([resultOf("Mystery Found", 0.8)]),
      },
    });
    await flush();
    await flush();
    const unmatched = () =>
      screen.getByRole("list", { name: "Unmatched files" });

    await user.click(
      within(unmatched()).getByRole("button", { name: /Change search/ }),
    );
    const query = within(unmatched()).getByRole("textbox", {
      name: "Search by title, author, or ISBN",
    });
    await user.clear(query);
    await user.type(query, "Mystery Found");
    await user.click(
      within(unmatched()).getByRole("button", { name: "Search" }),
    );
    await flush();
    await flush();
    expect(rowTitles(unmatched())).toEqual(["Mystery"]);
    expect(
      within(unmatched()).getByRole("group", { name: "Search results" }),
    ).toBeInTheDocument();

    await user.click(
      within(unmatched()).getByRole("button", { name: "Close" }),
    );
    await flush();
    expect(rowTitles(screen.getByRole("list", { name: "Matches" }))).toEqual([
      "Neuromancer",
      "Mystery",
      "Dune",
    ]);
    expect(screen.queryByRole("list", { name: "Unmatched files" })).toBeNull();
  });

  it("settles a File edited by hand once the edit is saved, not when it's cancelled", async () => {
    const { request, user } = renderMatches({
      upload: uploadWith([matchOf(11, 1)]),
      books: [bookOf(1, "Dune", [11])],
      searches: { Dune: searchOf([resultOf("Dune", 0.9)]) },
    });
    await flush();
    await flush();
    const editBook = async () => {
      await user.click(screen.getByRole("button", { name: /Edit by hand/ }));
      await user.click(screen.getByRole("menuitem", { name: "Edit the book" }));
      await flush();
    };
    const settles = () =>
      writes(request).filter(([path]) =>
        path.startsWith("/uploads/current/matches/"),
      );

    await editBook();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    await flush();
    expect(settles()).toEqual([]);

    // Saved with nothing changed.
    await user.click(screen.getByRole("button", { name: /Edit by hand/ }));
    await user.click(screen.getByRole("menuitem", { name: "Edit the file" }));
    await flush();
    await user.click(screen.getByRole("button", { name: "Save Changes" }));
    await flush();
    expect(settles()).toEqual([]);
    if (screen.queryByRole("button", { name: "Cancel" })) {
      await user.click(screen.getByRole("button", { name: "Cancel" }));
      await flush();
    }

    await editBook();
    const title = screen.getByLabelText("Title");
    await user.clear(title);
    await user.type(title, "Dune (Mine)");
    await user.click(screen.getByRole("button", { name: "Save Changes" }));
    await flush();
    expect(settles()).toEqual([
      ["/uploads/current/matches/11", { upload_id: 3, outcome: "edited" }],
    ]);
  });

  it("waits for its File before searching a Book cached without it", async () => {
    const { request } = renderMatches({
      upload: uploadWith([matchOf(11, 1, { sets_book: false })]),
      books: [bookOf(1, "Dune", [10])],
      searches: {},
    });
    await flush();
    await flush();
    const searched = () =>
      request.mock.calls.filter((c: unknown[]) => c[1] === "/plugins/search");
    expect(searched()).toHaveLength(0);
    expect(screen.getByText("Searching…")).toBeInTheDocument();
  });

  it("keeps the rows in place while a match is open and after", async () => {
    const setup = twoBooks();
    const { user } = renderMatches(setup);
    await flush();
    await flush();
    const list = () => screen.getByRole("list", { name: "Matches" });

    // Opening Dune, then picking its weaker match, which would put it
    // first.
    await user.click(
      within(list()).getAllByRole("button", { name: /^Review/ })[1],
    );
    await flush();
    await user.click(screen.getByRole("button", { name: "Other matches" }));
    await flush();
    await user.click(
      within(screen.getByRole("group", { name: "Search results" })).getByRole(
        "button",
        { name: /Dune Messiah/ },
      ),
    );
    await flush();
    expect(rowTitles(list())).toEqual(["Neuromancer", "Dune"]);

    // Ordered by the match first found, so the row doesn't jump.
    await user.click(within(list()).getByRole("button", { name: "Close" }));
    await flush();
    expect(rowTitles(list())).toEqual(["Neuromancer", "Dune"]);
    expect(within(list()).getByText("Your pick")).toBeInTheDocument();
  });

  it("keeps the user's changes to a match while they move around Shisho", async () => {
    const { request, user, unmount, remount } = renderMatches({
      upload: uploadWith([matchOf(11, 1)]),
      books: [bookOf(1, "Dune", [11])],
      searches: { Dune: searchOf([resultOf("Dune (Deluxe)", 0.9)]) },
    });
    await flush();
    await flush();

    await user.click(screen.getByRole("button", { name: /^Review/ }));
    await flush();
    const title = screen.getByLabelText(/^Title$/);
    await user.clear(title);
    await user.type(title, "Dune: Mine");
    await flush();

    unmount();
    remount();
    await flush();
    const searches = request.mock.calls.filter(
      (c: unknown[]) => c[1] === "/plugins/search",
    );
    expect(searches).toHaveLength(1);
    expect(screen.getByLabelText(/^Title$/)).toHaveValue("Dune: Mine");

    await user.click(screen.getByRole("button", { name: "Close" }));
    await user.click(screen.getByRole("button", { name: "Accept" }));
    await flush();
    const [[, body]] = writes(request).filter(
      ([path]) => path === "/plugins/apply",
    );
    expect(body).toMatchObject({ fields: { title: "Dune: Mine" } });
  });
});
