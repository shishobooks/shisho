import {
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  afterAll,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";

import type { PluginSearchResponse } from "@/hooks/queries/plugins";
import {
  invalidatePluginSearch,
  PluginSearchQueryKey,
} from "@/hooks/queries/pluginSearch";
import { ShishoAPIError } from "@/libraries/api";
import { ALL_PERMISSIONS, setAuth } from "@/testing/auth";
import {
  AuthorRoleInker,
  AuthorRolePenciller,
  AuthorRoleWriter,
  DataSourceManual,
  FileRoleMain,
  FileTypeEPUB,
  FileTypeM4B,
  type Book,
  type File,
} from "@/types";

import { IdentifyBookDialog } from "./IdentifyBookDialog";

// Query hooks check the role's permissions; this test grants them all.
vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

setAuth({ permissions: ALL_PERMISSIONS });

beforeAll(() => {
  // @ts-expect-error - global defined by Vite
  globalThis.__APP_VERSION__ = "test";
});

// Silence the act() warnings that async query resolution triggers in jsdom.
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

// Mock the ancillary plugin hooks so they don't hit the network, but leave
// usePluginSearch (the hook under test) using its real implementation against
// the mocked API.request below.
vi.mock("@/hooks/queries/plugins", async () => {
  const actual = await vi.importActual<
    typeof import("@/hooks/queries/plugins")
  >("@/hooks/queries/plugins");
  return {
    ...actual,
    usePluginIdentifierTypes: () => ({ data: [] }),
    usePluginOrder: () => ({ data: [{ scope: "shisho", id: "test" }] }),
  };
});

// Deferred-promise harness keyed by the query string in the search payload.
// Lets a test resolve searches out of submission order.
type Deferred = {
  resolve: (value: PluginSearchResponse) => void;
  promise: Promise<PluginSearchResponse>;
};
const deferredsByQuery = new Map<string, Deferred>();
function deferredFor(query: string): Deferred {
  let d = deferredsByQuery.get(query);
  if (!d) {
    let resolve!: (value: PluginSearchResponse) => void;
    const promise = new Promise<PluginSearchResponse>((res) => {
      resolve = res;
    });
    d = { resolve, promise };
    deferredsByQuery.set(query, d);
  }
  return d;
}

const requestMock = vi.fn();
vi.mock("@/libraries/api", async () => {
  const actual =
    await vi.importActual<typeof import("@/libraries/api")>("@/libraries/api");
  return {
    ...actual,
    API: {
      request: (...args: unknown[]) => requestMock(...args),
    },
  };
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
    title: "Query A",
    title_source: DataSourceManual,
    sort_title: "",
    sort_title_source: DataSourceManual,
    author_source: DataSourceManual,
    authors: [],
    files: [makeFile()],
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
    ...overrides,
  } as Book;
}

// PluginSearchResult extends the generated ParsedMetadata, whose non-pointer
// Go fields are always present on the wire; fill them with zero values here.
function response(
  title: string,
  overrides: Partial<PluginSearchResponse["results"][number]> = {},
): PluginSearchResponse {
  return {
    results: [
      {
        title,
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
        plugin_scope: "shisho",
        plugin_id: "test",
        plugin_name: "Test Plugin",
        ...overrides,
      },
    ],
    total_plugins: 1,
  };
}

function renderDialog(book: Book) {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: Infinity },
      mutations: { retry: false },
    },
  });
  const onOpenChange = vi.fn();
  const dialogTree = (current: Book) => (
    <QueryClientProvider client={queryClient}>
      <IdentifyBookDialog book={current} onOpenChange={onOpenChange} open />
    </QueryClientProvider>
  );
  const view = render(dialogTree(book));
  return { ...view, onOpenChange, dialogTree, queryClient };
}

describe("IdentifyBookDialog search sequencing", () => {
  beforeEach(() => {
    deferredsByQuery.clear();
    requestMock.mockReset();
    // Each /plugins/search call returns the deferred keyed by its query, so
    // the test controls resolution order. The query's AbortSignal is the last
    // arg; record it so we can assert supersession cancels the older request.
    requestMock.mockImplementation(
      (
        _method: string,
        path: string,
        payload: { query: string } | null,
        _query: unknown,
        signal?: AbortSignal,
      ) => {
        if (path === "/plugins/search" && payload) {
          const d = deferredFor(payload.query);
          // Reject (abort) when the query's signal fires so a superseded
          // request settles as cancelled instead of resolving stale data.
          return new Promise<PluginSearchResponse>((resolve, reject) => {
            d.promise.then(resolve);
            signal?.addEventListener("abort", () =>
              reject(new DOMException("aborted", "AbortError")),
            );
          });
        }
        return Promise.resolve(null);
      },
    );
  });

  it("lists only providers that searched and keeps the tip tied to the submitted filters", async () => {
    const user = createUser();
    renderDialog(makeBook({ title: "Query A" }));
    deferredFor("Query A").resolve({
      results: [],
      total_plugins: 3,
      searched_plugins: [
        {
          plugin_scope: "test",
          plugin_id: "google",
          plugin_name: "Google Books",
        },
        {
          plugin_scope: "test",
          plugin_id: "open",
          plugin_name: "Open Library",
        },
      ],
      skipped_plugins: [
        { plugin_scope: "test", plugin_id: "audible", plugin_name: "Audible" },
      ],
    });

    expect(
      await screen.findByText("Searched Google Books and Open Library."),
    ).toBeInTheDocument();
    expect(screen.queryByText(/Audible/)).toBeNull();
    await user.type(screen.getByLabelText("Author"), "Herbert");
    expect(
      screen.getByText("Check the spelling or try a different search term."),
    ).toBeInTheDocument();
    const input = screen.getByPlaceholderText(/Search by title/i);
    await user.clear(input);
    await user.type(input, "Query B{Enter}");
    expect(screen.queryByText("No results found.")).toBeNull();
    expect(screen.queryByText("Try searching without the author.")).toBeNull();
    deferredFor("Query B").resolve({
      results: [],
      total_plugins: 1,
      searched_plugins: [
        {
          plugin_scope: "test",
          plugin_id: "google",
          plugin_name: "Google Books",
        },
      ],
    });
    expect(
      await screen.findByText("Try searching without the author."),
    ).toBeInTheDocument();
  });

  it("distinguishes successful providers alongside a failed search", async () => {
    renderDialog(makeBook({ title: "Query A" }));
    deferredFor("Query A").resolve({
      results: [],
      total_plugins: 3,
      searched_plugins: ["first", "second"].map((plugin_scope) => ({
        plugin_scope,
        plugin_id: "books",
        plugin_name: "Books",
      })),
      errors: [
        {
          plugin_scope: "test",
          plugin_id: "books",
          plugin_name: "Books",
          message:
            "metadataEnricher.search failed: Error: Timeout at search (<eval>:2:9(3))",
        },
      ],
    });
    expect(
      await screen.findByText("Books (test/books) failed"),
    ).toBeInTheDocument();
    // Without the hook it was in or the plugin's stack.
    expect(screen.getByText("Timeout")).toBeInTheDocument();
    expect(
      screen.getByText(
        "Searched Books (first/books) and Books (second/books).",
      ),
    ).toBeInTheDocument();
  });

  it("renders the most-recently-submitted query's results even when an earlier search resolves last", async () => {
    const user = createUser();
    // Opening the dialog auto-searches "Query A".
    renderDialog(makeBook({ title: "Query A" }));

    // Wait for the auto-search request to fire.
    await waitFor(() =>
      expect(requestMock).toHaveBeenCalledWith(
        "POST",
        "/plugins/search",
        expect.objectContaining({ query: "Query A" }),
        null,
        expect.anything(),
      ),
    );

    // Submit a new query "Query B" while "Query A" is still in flight.
    const input = screen.getByPlaceholderText(/Search by title/i);
    await user.clear(input);
    await user.type(input, "Query B");
    await user.keyboard("{Enter}");

    await waitFor(() =>
      expect(requestMock).toHaveBeenCalledWith(
        "POST",
        "/plugins/search",
        expect.objectContaining({ query: "Query B" }),
        null,
        expect.anything(),
      ),
    );

    // Resolve B first, then resolve the superseded A LAST.
    deferredFor("Query B").resolve(response("Result B"));
    await waitFor(() =>
      expect(screen.getByText("Result B")).toBeInTheDocument(),
    );

    deferredFor("Query A").resolve(response("Result A"));

    // The stale A result must never replace B's results.
    await waitFor(() => {
      expect(screen.getByText("Result B")).toBeInTheDocument();
    });
    expect(screen.queryByText("Result A")).not.toBeInTheDocument();
  });

  it("hides the previous file's empty state when keeping a custom query", async () => {
    const user = createUser();
    renderDialog(
      makeBook({
        files: [
          makeFile({ id: 1, reviewed: true }),
          makeFile({
            id: 2,
            file_type: FileTypeM4B,
            filepath: "/test/book.m4b",
          }),
        ],
      }),
    );
    const input = screen.getByPlaceholderText(/Search by title/i);
    await user.clear(input);
    await user.type(input, "Custom title{Enter}");
    deferredFor("Custom title").resolve({
      results: [],
      total_plugins: 1,
      searched_plugins: [
        { plugin_scope: "test", plugin_id: "audible", plugin_name: "Audible" },
      ],
    });
    expect(await screen.findByText("Searched Audible.")).toBeInTheDocument();

    const picker = screen.getByRole("group", { name: "Apply to file" });
    await user.click(within(picker).getByRole("button", { name: /EPUB/ }));
    expect(input).toHaveValue("Custom title");
    expect(
      screen.getByText("Search again to find matches for this file."),
    ).toBeInTheDocument();
    expect(screen.queryByText("Searched Audible.")).toBeNull();
    expect(screen.queryByText("No results found.")).toBeNull();
  });

  it("searches a picked file's filename when its name is only whitespace", async () => {
    const user = createUser();
    renderDialog(
      makeBook({
        title: "Query A",
        files: [
          makeFile({ id: 1, name: "Query A" }),
          makeFile({
            id: 2,
            name: "  ",
            filepath: "/test/Second Edition.epub",
            display_name: "Second Edition.epub",
          }),
        ],
      }),
    );

    const picker = screen.getByRole("group", { name: "Apply to file" });
    await user.click(within(picker).getAllByRole("button")[1]);

    await waitFor(() =>
      expect(requestMock).toHaveBeenCalledWith(
        "POST",
        "/plugins/search",
        expect.objectContaining({ query: "Second Edition.epub" }),
        null,
        expect.anything(),
      ),
    );
  });

  it("enables the search button only while the query has text", async () => {
    const user = createUser();
    renderDialog(makeBook({ title: "Query A" }));

    const input = screen.getByPlaceholderText(/Search by title/i);
    // The search button is icon-only, so find it next to the input.
    const search = within(input.parentElement!).getByRole("button");
    expect(search).toBeEnabled();

    await user.clear(input);
    expect(search).toBeDisabled();

    await user.type(input, "   ");
    expect(search).toBeDisabled();

    await user.type(input, "Query B");
    expect(search).toBeEnabled();
  });

  it("keeps the review open and its edits when the book refreshes behind it", async () => {
    const user = createUser();
    const book = makeBook({ title: "Query A" });
    const { rerender, dialogTree } = renderDialog(book);

    await waitFor(() => expect(requestMock).toHaveBeenCalled());
    deferredFor("Query A").resolve(response("Picked result"));
    await user.click(
      await screen.findByRole("button", { name: /Picked result/ }),
    );
    const title = await screen.findByDisplayValue("Picked result");
    await user.type(title, " edited");

    // A refetch delivers equal data in new objects.
    rerender(dialogTree(structuredClone(book)));

    expect(
      await screen.findByDisplayValue("Picked result edited"),
    ).toBeInTheDocument();
    expect(screen.queryByPlaceholderText(/Search by title/i)).toBeNull();
  });

  it("renders an omnibus range in a plugin search result", async () => {
    renderDialog(makeBook({ title: "Query A" }));

    await waitFor(() => expect(requestMock).toHaveBeenCalled());
    deferredFor("Query A").resolve(
      response("Ranged result", {
        series: "Epic Series",
        series_number: 1,
        series_number_end: 3,
      }),
    );

    expect(await screen.findByText("Epic Series 1-3")).toBeInTheDocument();
  });

  it("says when scans skip a result below its plugin's confidence threshold", async () => {
    renderDialog(makeBook({ title: "Query A" }));

    await waitFor(() => expect(requestMock).toHaveBeenCalled());
    deferredFor("Query A").resolve({
      results: [
        ...response("Low result", {
          confidence: 0.6,
          confidence_threshold: 0.85,
        }).results,
        ...response("High result", {
          confidence: 0.9,
          confidence_threshold: 0.85,
        }).results,
      ],
      total_plugins: 1,
    });

    expect(
      await screen.findByText(
        /Scans skip this result: it's below Test Plugin's 85% confidence threshold/,
      ),
    ).toBeInTheDocument();
    expect(screen.getAllByText(/Scans skip this result/)).toHaveLength(1);
  });

  it("says nothing about a threshold for a plugin scans don't run", async () => {
    renderDialog(makeBook({ title: "Query A" }));

    await waitFor(() => expect(requestMock).toHaveBeenCalled());
    deferredFor("Query A").resolve(
      response("Manual-only result", { confidence: 0.3 }),
    );

    expect(await screen.findByText("30%")).toBeInTheDocument();
    expect(screen.queryByText(/Scans skip this result/)).toBeNull();
  });

  it("keeps a score just under the threshold from reading as equal to it", async () => {
    renderDialog(makeBook({ title: "Query A" }));

    await waitFor(() => expect(requestMock).toHaveBeenCalled());
    deferredFor("Query A").resolve(
      response("Close result", {
        confidence: 0.849,
        confidence_threshold: 0.85,
      }),
    );

    expect(await screen.findByText("84.9%")).toBeInTheDocument();
    expect(
      screen.getByText(/below Test Plugin's 85.0% confidence threshold/),
    ).toBeInTheDocument();
  });

  it("credits an author once with every role they hold in a plugin search result", async () => {
    renderDialog(makeBook({ title: "Query A" }));

    await waitFor(() => expect(requestMock).toHaveBeenCalled());
    deferredFor("Query A").resolve(
      response("Comic result", {
        authors: [
          { name: "Fujita", role: AuthorRoleWriter },
          { name: "Fujita", role: AuthorRolePenciller },
          { name: "Someone", role: AuthorRoleInker },
          { name: "Fujita", role: AuthorRoleWriter },
        ],
      }),
    );

    expect(
      await screen.findByText("Fujita (Writer, Penciller), Someone (Inker)"),
    ).toBeInTheDocument();
  });

  it("aborts the superseded request when a newer search is submitted", async () => {
    const user = createUser();
    renderDialog(makeBook({ title: "Query A" }));

    let abortedA = false;
    await waitFor(() => expect(requestMock).toHaveBeenCalled());
    // Find the AbortSignal handed to the first (auto-search) request and watch
    // it for abort.
    const firstCall = requestMock.mock.calls.find(
      (c) => (c[2] as { query?: string })?.query === "Query A",
    );
    const signalA = firstCall?.[4] as AbortSignal | undefined;
    expect(signalA).toBeInstanceOf(AbortSignal);
    signalA?.addEventListener("abort", () => {
      abortedA = true;
    });

    const input = screen.getByPlaceholderText(/Search by title/i);
    await user.clear(input);
    await user.type(input, "Query B");
    await user.keyboard("{Enter}");

    await waitFor(() => expect(abortedA).toBe(true));
  });

  it("shows the error and a Retry when searching again with the same parameters fails", async () => {
    const user = createUser();
    renderDialog(makeBook({ title: "Query A" }));

    await waitFor(() => expect(requestMock).toHaveBeenCalledTimes(1));
    deferredFor("Query A").resolve(response("Result A"));
    expect(await screen.findByText("Result A")).toBeInTheDocument();

    // Search again without changing anything, and have that request fail.
    requestMock.mockImplementationOnce(() =>
      Promise.reject(
        new ShishoAPIError(
          "The plugins are unavailable.",
          "upstream_error",
          502,
        ),
      ),
    );
    const input = screen.getByPlaceholderText(/Search by title/i);
    await user.click(within(input.parentElement!).getByRole("button"));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("The plugins are unavailable.");
    // The results on screen would otherwise read as this search's outcome.
    expect(screen.queryByText("Result A")).not.toBeInTheDocument();

    // Retry runs the search again; the harness answers it with Result A.
    await user.click(within(alert).getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Result A")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("takes earlier results out of reach while a search runs", async () => {
    const user = createUser();
    renderDialog(makeBook({ title: "Query A" }));

    await waitFor(() => expect(requestMock).toHaveBeenCalledTimes(1));
    deferredFor("Query A").resolve(response("Result A"));
    const result = await screen.findByRole("button", { name: /Result A/ });
    expect(result.closest("[inert]")).toBeNull();

    // Search again, and leave that request unanswered.
    requestMock.mockImplementationOnce(() => new Promise(() => {}));
    const input = screen.getByPlaceholderText(/Search by title/i);
    await user.click(within(input.parentElement!).getByRole("button"));

    // Dimming alone leaves the keyboard able to open a result.
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /Result A/ }).closest("[inert]"),
      ).not.toBeNull(),
    );
  });

  it("takes earlier results out of reach while a search waits for a connection", async () => {
    const user = createUser();
    renderDialog(makeBook({ title: "Query A" }));

    await waitFor(() => expect(requestMock).toHaveBeenCalledTimes(1));
    deferredFor("Query A").resolve(response("Result A"));
    await screen.findByRole("button", { name: /Result A/ });

    // Offline, the search pauses instead of fetching.
    onlineManager.setOnline(false);
    try {
      const input = screen.getByPlaceholderText(/Search by title/i);
      await user.click(within(input.parentElement!).getByRole("button"));

      await waitFor(() =>
        expect(
          screen.getByRole("button", { name: /Result A/ }).closest("[inert]"),
        ).not.toBeNull(),
      );
    } finally {
      onlineManager.setOnline(true);
    }
  });

  it("keeps the results when a background refresh of them fails", async () => {
    const { queryClient } = renderDialog(makeBook({ title: "Query A" }));

    await waitFor(() => expect(requestMock).toHaveBeenCalledTimes(1));
    deferredFor("Query A").resolve(response("Result A"));
    expect(await screen.findByText("Result A")).toBeInTheDocument();

    // A rename elsewhere invalidates the results, and that refetch fails.
    requestMock.mockImplementationOnce(() =>
      Promise.reject(new ShishoAPIError("Server down.", "upstream_error", 502)),
    );
    await invalidatePluginSearch(queryClient);
    await waitFor(() =>
      expect(
        queryClient
          .getQueryCache()
          .findAll({ queryKey: [PluginSearchQueryKey] })
          .some((q) => q.state.status === "error"),
      ).toBe(true),
    );

    expect(screen.getByText("Result A")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("names each identifier chip's remove button", async () => {
    const user = createUser();
    renderDialog(
      makeBook({
        files: [
          makeFile({
            identifiers: [{ type: "isbn_13", value: "9780000000002" }],
          } as Partial<File>),
        ],
      }),
    );

    await user.click(
      await screen.findByRole("button", {
        name: "Remove identifier ISBN-13: 9780000000002",
      }),
    );

    expect(screen.queryByText("9780000000002", { exact: false })).toBeNull();
  });
});
