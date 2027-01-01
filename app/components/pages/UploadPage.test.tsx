import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes, useParams } from "react-router-dom";
import { toast, Toaster } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { PluginSearchResult } from "@/hooks/queries/plugins";
import { QueryKey as UploadsQueryKey } from "@/hooks/queries/uploads";
import { API, ShishoAPIError } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import { mockCoverDimensions } from "@/testing/coverDimensions";
import type {
  UploadBookResponse,
  UploadFileResponse,
  UploadMatchResponse,
  UploadMetadataResponse,
  UploadOptionsResponse,
  UploadResponse,
} from "@/types";

import UploadPage from "./UploadPage";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

vi.mock("@/components/library/TopNav", () => ({ default: () => null }));

mockCoverDimensions();

const options: UploadOptionsResponse = {
  disabled_reason: null,
  destinations: [
    {
      library_id: 1,
      library_name: "Books",
      library_path_id: 11,
      path: "/books",
      organizes_files: true,
      identifies: false,
      unavailable_reason: null,
    },
  ],
};

const file = (
  id: number,
  overrides: Partial<UploadFileResponse> = {},
): UploadFileResponse => ({
  id,
  upload_book_id: null,
  position: id,
  storage_id: `s${id}`,
  name: `file${id}.epub`,
  folder: "",
  size: 1000,
  modified_at: null,
  status: "ready",
  problem: null,
  file_type: "epub",
  title: null,
  file_id: null,
  received_bytes: null,
  supplement: false,
  copy_of_file_id: null,
  copy_of_upload_file_id: null,
  copy_answer: null,
  convertible: false,
  converted_file_type: null,
  converted_size: null,
  can_be_main: true,
  asking_copy: false,
  copy_of_book_id: null,
  converted_name: null,
  converted_from: null,
  keeps_original: false,
  upload_audiobook_id: null,
  disc_number: null,
  track_number: null,
  duration_seconds: null,
  track_title: null,
  track_id: null,
  metadata: null,
  ...overrides,
});

// A Book as the test sets it; uploadOf works out whether it's addable and
// takes copies, as the server does, unless the test says, and lists its
// main files in the order they arrived in.
type BookFixture = Omit<
  UploadBookResponse,
  "addable" | "takes_copies" | "details_order"
> & {
  addable?: boolean;
  takes_copies?: boolean;
  details_order?: number[];
};

const book = (
  id: number,
  overrides: Partial<UploadBookResponse> = {},
): BookFixture => ({
  id,
  title: `Book ${id}`,
  authors: ["Ann Author"],
  status: "review",
  library_id: 1,
  library_path_id: 11,
  error: null,
  book_id: null,
  target_book_id: null,
  match_book_id: null,
  answer: null,
  question: null,
  asking: false,
  left_out: false,
  converting: false,
  blocked: null,
  target_lost: false,
  metadata: "identify",
  details_file_id: null,
  ...overrides,
});

const included = (
  b: BookFixture,
  files: UploadFileResponse[],
  statuses: string[],
) =>
  files.some(
    (f) =>
      f.upload_book_id === b.id &&
      statuses.includes(f.status) &&
      f.copy_answer !== "leave_out",
  );

// An Upload of books and files, with what the server works out of them.
const uploadOf = (
  books: BookFixture[],
  files: UploadFileResponse[],
): UploadResponse => {
  const pending =
    files.some(
      (f) =>
        ["waiting", "checking", "converting"].includes(f.status) ||
        (f.status === "ready" && f.upload_book_id === null),
    ) ||
    books.some(
      (b) =>
        b.status === "queued" ||
        b.status === "adding" ||
        (b.status === "review" &&
          !b.left_out &&
          included(b, files, ["ready", "converting"])),
    );
  const withAddable = books.map((b) => ({
    ...b,
    addable:
      b.addable ??
      (b.status === "review" &&
        (b.library_path_id !== null || b.target_book_id !== null) &&
        !b.left_out &&
        !b.converting &&
        b.blocked === null &&
        !b.asking &&
        included(b, files, ["ready"])),
  }));
  // As the server works it out: every file arrived and placed, nothing
  // being added, and some Book can be.
  const reviewReady =
    !files.some(
      (f) =>
        ["waiting", "checking", "converting"].includes(f.status) ||
        (f.status === "ready" && f.upload_book_id === null),
    ) &&
    !books.some((b) => b.status === "queued" || b.status === "adding") &&
    !books.some((b) => b.asking) &&
    withAddable.some((b) => b.addable);
  return {
    id: 3,
    created_at: "",
    updated_at: "",
    revision: 5,
    finished_at: null,
    library_id: 1,
    library_path_id: 11,
    book_id: null,
    books: books.map((b) => ({
      ...b,
      addable:
        b.addable ??
        (b.status === "review" &&
          (b.library_path_id !== null || b.target_book_id !== null) &&
          !b.left_out &&
          !b.converting &&
          b.blocked === null &&
          !b.asking &&
          included(b, files, ["ready"])),
      takes_copies:
        b.takes_copies ??
        (b.status === "review" || (b.status === "added" && b.book_id !== null)),
      details_order:
        b.details_order ??
        files
          .filter((f) => f.upload_book_id === b.id && !f.supplement)
          .map((f) => f.id),
    })),
    files,
    audiobooks: [],
    library_books: [],
    outcomes: [],
    reviewing: false,
    matches_skipped: false,
    review_ready: reviewReady,
    needs_review: false,
    metadata: "identify",
    questions_left: 0,
    pending,
    // As when an Add left it nothing to do, not even a copy left out that
    // can still be added.
    complete:
      !pending &&
      books.some((b) => b.status === "added") &&
      !files.some(
        (f) =>
          f.status === "ready" &&
          f.copy_answer === "leave_out" &&
          books.some(
            (b) =>
              b.id === f.upload_book_id &&
              (b.takes_copies ??
                (b.status === "review" ||
                  (b.status === "added" && b.book_id !== null))),
          ),
      ),
  };
};

const flush = () =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(50);
  });

// Serves the page's requests: the Upload as the server has it, which
// `answer` can change, and a change answered with that Upload unless
// `answer` throws.
const LibraryPage = () => <p>Library {useParams().libraryId}</p>;

const renderPage = ({
  upload,
  uploadOptions = options,
  answer,
  state,
  search = "?library=1",
  get,
  post,
}: {
  upload: UploadResponse | null;
  uploadOptions?: UploadOptionsResponse;
  state?: unknown;
  search?: string;
  /** Answers another GET the page makes. */
  get?: (path: string) => unknown;
  /** Answers a POST that returns something other than the Upload. */
  post?: (path: string) => unknown;
  answer?: (path: string, replace: (next: UploadResponse) => void) => void;
}) => {
  let current = upload;
  const request = vi
    .spyOn(API, "request")
    .mockImplementation(async (method, path) => {
      if (path === "/uploads/options") return uploadOptions;
      if (path === "/uploads/current" && method === "GET") {
        return current ?? undefined;
      }
      if (method === "GET" && get) return get(path);
      const posted = method === "POST" ? post?.(path) : undefined;
      if (posted !== undefined) return posted;
      if (path === "/plugins/search") return { results: [] };
      answer?.(path, (next) => {
        current = next;
      });
      // Finishing or discarding ends the Upload.
      if (path === "/uploads/current/finish" || method === "DELETE") {
        current = null;
        return undefined;
      }
      return current;
    });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[{ pathname: "/upload", search, state }]}>
        <Routes>
          <Route element={<UploadPage />} path="/upload" />
          <Route element={<LibraryPage />} path="/libraries/:libraryId" />
        </Routes>
      </MemoryRouter>
      <Toaster />
    </QueryClientProvider>,
  );
  return {
    client,
    request,
    user: userEvent.setup({ advanceTimers: vi.advanceTimersByTime }),
  };
};

const writes = (request: ReturnType<typeof vi.spyOn>) =>
  request.mock.calls
    .filter((call: unknown[]) => call[0] !== "GET")
    .map((call: unknown[]) => [call[0], call[1], call[2]]);

describe("UploadPage", () => {
  beforeEach(() => {
    vi.stubGlobal("__APP_VERSION__", "test");
    setAuth({ permissions: ["books:read", "uploads:write"] });
  });

  afterEach(() => {
    toast.dismiss();
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("asks for nothing and offers nothing without the uploading permission", async () => {
    setAuth({ permissions: ["books:read", "books:write"] });
    const { request } = renderPage({ upload: null });
    await flush();

    expect(
      screen.getByText("Uploading isn't available here."),
    ).toBeInTheDocument();
    expect(request).not.toHaveBeenCalled();
  });

  it("leads back to the library it was opened from", async () => {
    renderPage({ upload: null });
    await flush();
    expect(screen.getByRole("link", { name: "Books" })).toHaveAttribute(
      "href",
      "/libraries/1",
    );
  });

  it("names the library it was opened from without linking it for a role that can't open it", async () => {
    setAuth({ permissions: ["uploads:write"] });
    renderPage({ upload: null });
    await flush();
    expect(screen.queryByRole("link", { name: "Books" })).toBeNull();
  });

  it("says why uploading is off before an Upload starts", async () => {
    renderPage({
      upload: null,
      uploadOptions: {
        ...options,
        disabled_reason: "The upload folder is inside a library.",
      },
    });
    await flush();

    expect(
      screen.getByText("The upload folder is inside a library."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Choose files" }),
    ).not.toBeInTheDocument();
  });

  it("lists Books to add, files still to arrive, and files that can't be added, with why", async () => {
    const upload = uploadOf(
      [
        book(1),
        book(2, { error: "This library folder is gone. Choose another." }),
      ],
      [
        file(1, { upload_book_id: 1 }),
        file(2, { upload_book_id: 2 }),
        file(3, { name: "big.cbz", status: "waiting", file_type: "cbz" }),
        file(4, { name: "locked.epub", status: "problem", problem: "drm" }),
        file(6, {
          name: "old.lit",
          status: "problem",
          problem: "unsupported",
          file_type: "lit",
        }),
      ],
    );
    const { request, user } = renderPage({ upload });
    await flush();

    const books = screen.getByRole("list", { name: "Books" });
    expect(within(books).getAllByRole("listitem")).toHaveLength(2);
    expect(within(books).getByText("Book 1")).toBeInTheDocument();
    expect(
      within(books).getByText("This library folder is gone. Choose another."),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Choose this file again to continue sending it."),
    ).toBeInTheDocument();

    const problems = screen
      .getByRole("heading", { name: "Can't be added" })
      .closest("section")!;
    expect(
      within(problems).getByText(
        "It's DRM-protected, so Shisho can't open it.",
      ),
    ).toBeInTheDocument();
    expect(
      within(problems).getByText("Shisho can't open .lit files."),
    ).toBeInTheDocument();

    // Nothing is added while the big file still arrives.
    expect(
      screen.queryByRole("button", { name: /^Add \d/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Review metadata" }),
    ).not.toBeInTheDocument();
    expect(writes(request)).toEqual([]);
    void user;
  });

  it("adds every Book once each file has arrived, or goes through the metadata first", async () => {
    const files = [
      file(1, { upload_book_id: 1 }),
      file(2, { upload_book_id: 2 }),
    ];
    const { request, user } = renderPage({
      upload: uploadOf([book(1), book(2)], files),
    });
    await flush();
    await user.click(screen.getByRole("button", { name: "Add 2 books" }));
    await flush();
    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/add",
        { upload_id: 3, revision: 5, matches: [] },
      ],
    ]);
  });

  it("goes to the review step when a Book has a file to identify", async () => {
    const upload = {
      ...uploadOf([book(1)], [file(1, { upload_book_id: 1 })]),
      needs_review: true,
    };
    const { request, user } = renderPage({ upload });
    await flush();
    expect(
      screen.queryByRole("button", { name: /^Add \d/ }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Review metadata" }));
    await flush();
    expect(writes(request)).toEqual([
      ["POST", "/uploads/current/review", { upload_id: 3, revision: 5 }],
    ]);
  });

  it("names the files to choose again, and says which it wanted when another is chosen", async () => {
    const upload = uploadOf(
      [book(1)],
      [
        file(1, { upload_book_id: 1 }),
        file(2, { name: "big.cbz", status: "waiting", file_type: "cbz" }),
      ],
    );
    const { user } = renderPage({ upload });
    await flush();

    const again = screen.getByRole("list", { name: "Files to choose again" });
    expect(within(again).getByText("big.cbz")).toBeInTheDocument();

    await user.upload(
      screen.getByLabelText("Files to upload"),
      new File(["x"], "other.epub"),
    );
    await flush();
    expect(
      screen.getByText("other.epub isn't a file this upload is waiting for."),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "Choose big.cbz again. Shisho knows each by its name, size, and when it last changed.",
      ),
    ).toBeInTheDocument();
  });

  it("shows the Upload as the server has it when a change is refused", async () => {
    const { user } = renderPage({
      upload: uploadOf([book(1)], [file(1, { upload_book_id: 1 })]),
      answer: (path, replace) => {
        if (!path.endsWith("/remove")) return;
        // Another tab took the book out first.
        replace(
          uploadOf(
            [book(1, { status: "removed" })],
            [file(1, { upload_book_id: 1, status: "removed" })],
          ),
        );
        throw new ShishoAPIError(
          "This upload changed since the page loaded, so your change wasn't saved. Check it and try again.",
          "conflict",
          409,
        );
      },
    });
    await flush();

    await user.click(screen.getByRole("button", { name: "More for Book 1" }));
    await user.click(
      screen.getByRole("menuitem", { name: "Remove from upload" }),
    );
    await flush();

    expect(
      screen.getByText(
        "This upload changed since the page loaded, so your change wasn't saved. Check it and try again.",
      ),
    ).toBeInTheDocument();
    // Removed lists files, each with the Book it was part of.
    const removed = within(
      screen.getByRole("heading", { name: "Removed" }).closest("section")!,
    );
    expect(removed.getByText("file1.epub")).toBeInTheDocument();
    expect(removed.getByText("Book 1")).toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "Books" })).toBeNull();
  });

  it("puts back a file taken out of the Upload", async () => {
    const upload = uploadOf(
      [book(1)],
      [
        file(1, { upload_book_id: 1 }),
        file(2, { name: "map.pdf", upload_book_id: 1, status: "removed" }),
      ],
    );
    const { request, user } = renderPage({ upload });
    await flush();

    await user.click(screen.getByRole("button", { name: "Put map.pdf back" }));
    await flush();
    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/files/2/restore",
        { upload_id: 3, revision: 5 },
      ],
    ]);
  });

  it("keeps a file taken out until the user finishes, even with nothing left", async () => {
    const upload = uploadOf(
      [{ ...book(1), status: "removed" }],
      [file(1, { name: "map.pdf", upload_book_id: 1, status: "removed" })],
    );
    const { request, user } = renderPage({ upload });
    await flush();

    expect(
      screen.queryByRole("heading", { name: "Upload complete" }),
    ).toBeNull();
    expect(
      screen.getByRole("button", { name: "Put map.pdf back" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Discard upload" }),
    ).toBeInTheDocument();
    // Nothing added isn't marked as a success.
    const status = screen.getByText("Nothing added").closest("div")!;
    expect(status.querySelector("svg")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Finish upload" }));
    await flush();
    expect(writes(request)).toEqual([
      ["POST", "/uploads/current/finish", { upload_id: 3, revision: 5 }],
    ]);
  });

  it("waits for the user after the rest is taken out, even with a Book added", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, { status: "added", book_id: 42 }),
          { ...book(2, { title: "Map" }), status: "removed" as const },
        ],
        [
          file(1, { upload_book_id: 1, status: "added" }),
          file(2, { name: "map.pdf", upload_book_id: 2, status: "removed" }),
        ],
      ),
      complete: false,
    };
    renderPage({ upload });
    await flush();

    expect(
      screen.queryByRole("heading", { name: "Upload complete" }),
    ).toBeNull();
    // Something was added, which the status marks.
    expect(
      screen.getByText("1 book added").closest("div")!.querySelector("svg"),
    ).not.toBeNull();
    expect(
      screen.getByRole("button", { name: "Put map.pdf back" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Finish upload" }),
    ).toBeInTheDocument();
  });

  it("lists removed files without putting them back once the Upload is done", async () => {
    const upload = uploadOf(
      [book(1, { status: "added", book_id: 42 })],
      [
        file(1, { upload_book_id: 1, status: "added" }),
        file(2, { name: "map.pdf", upload_book_id: 1, status: "removed" }),
      ],
    );
    renderPage({ upload });
    await flush();

    expect(
      screen.getByRole("heading", { name: "Upload complete" }),
    ).toBeInTheDocument();
    const removed = within(
      screen.getByRole("heading", { name: "Removed" }).closest("section")!,
    );
    expect(removed.getByText("map.pdf")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Put map.pdf back" }),
    ).toBeNull();
  });

  it("keeps each Book in its row as it's added, so the page doesn't move", async () => {
    const upload = uploadOf(
      [
        book(1, { status: "added", book_id: 42 }),
        book(2, { status: "adding" }),
        book(3, { status: "queued" }),
      ],
      [
        file(1, { upload_book_id: 1, status: "added" }),
        file(2, { upload_book_id: 2 }),
        file(3, { upload_book_id: 3 }),
      ],
    );
    renderPage({ upload });
    await flush();

    const rows = within(
      screen.getByRole("list", { name: "Books" }),
    ).getAllByRole("listitem");
    expect(rows).toHaveLength(3);
    expect(
      within(rows[0]).getByRole("link", { name: "Book 1" }),
    ).toHaveAttribute("href", "/libraries/1/books/42");
    expect(within(rows[1]).getByText("Adding…")).toBeInTheDocument();
    expect(
      within(rows[2]).getByText("Waiting to be added"),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "In your library" }),
    ).toBeNull();
  });

  it("links each added Book once everything is done, and finishes the Upload", async () => {
    const upload = uploadOf(
      [book(1, { status: "added", book_id: 42 })],
      [
        file(1, { upload_book_id: 1, status: "added" }),
        file(2, { name: "broken.epub", status: "problem", problem: "damaged" }),
      ],
    );
    const { request, user } = renderPage({ upload });
    await flush();

    expect(
      screen.getByRole("heading", { name: "Upload complete" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Book 1" })).toHaveAttribute(
      "href",
      "/libraries/1/books/42",
    );
    expect(
      screen.getByRole("button", { name: "1 file couldn't be added" }),
    ).toBeInTheDocument();

    // Done goes back to the library the page was opened from.
    await user.click(screen.getByRole("button", { name: "Done" }));
    await flush();
    expect(writes(request)).toEqual([
      ["POST", "/uploads/current/finish", { upload_id: 3, revision: 5 }],
    ]);
    expect(screen.getByText("Library 1")).toBeInTheDocument();
  });

  it("goes to the library at once when Done, saying so if the Upload couldn't finish", async () => {
    const upload = uploadOf(
      [book(1, { status: "added", book_id: 42 })],
      [file(1, { upload_book_id: 1, status: "added" })],
    );
    const { user } = renderPage({
      upload,
      answer: (path) => {
        if (path !== "/uploads/current/finish") return;
        throw new ShishoAPIError(
          "Shisho is shutting down.",
          "unavailable",
          503,
        );
      },
    });
    await flush();

    // Gone before the answer, so the start of a new Upload never shows.
    await user.click(screen.getByRole("button", { name: "Done" }));
    await flush();
    expect(screen.getByText("Library 1")).toBeInTheDocument();
    expect(screen.getByText("Shisho is shutting down.")).toBeInTheDocument();
  });

  it("goes to the library most Books went to when Done, if opened from none", async () => {
    const upload = uploadOf(
      [
        book(1, { status: "added", book_id: 41 }),
        book(2, { status: "added", book_id: 42, library_id: 2 }),
        book(3, { status: "added", book_id: 43, library_id: 2 }),
      ],
      [
        file(1, { upload_book_id: 1, status: "added" }),
        file(2, { upload_book_id: 2, status: "added" }),
        file(3, { upload_book_id: 3, status: "added" }),
      ],
    );
    const { user } = renderPage({
      upload,
      search: "",
      uploadOptions: {
        ...options,
        destinations: [
          ...options.destinations,
          {
            ...options.destinations[0],
            library_id: 2,
            library_name: "Comics",
            library_path_id: 21,
          },
        ],
      },
    });
    await flush();

    await user.click(screen.getByRole("button", { name: "Done" }));
    await flush();
    expect(screen.getByText("Library 2")).toBeInTheDocument();
  });

  it("doesn't go to or link a library the user can no longer reach", async () => {
    // Most Books went to library 2, which the user has since lost.
    const upload = uploadOf(
      [
        book(1, { status: "added", book_id: 41 }),
        book(2, { status: "added", book_id: 42, library_id: 2 }),
        book(3, { status: "added", book_id: 43, library_id: 2 }),
      ],
      [
        file(1, { upload_book_id: 1, status: "added" }),
        file(2, { upload_book_id: 2, status: "added" }),
        file(3, { upload_book_id: 3, status: "added" }),
      ],
    );
    const { user } = renderPage({ upload, search: "" });
    await flush();
    expect(screen.queryByRole("link", { name: "Book 2" })).toBeNull();
    expect(screen.getByRole("link", { name: "Book 1" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Done" }));
    await flush();
    expect(screen.getByText("Library 1")).toBeInTheDocument();
  });

  it("stays on the page when Done if the role can't open a library", async () => {
    setAuth({ permissions: ["uploads:write"] });
    const upload = uploadOf(
      [book(1, { status: "added", book_id: 42 })],
      [file(1, { upload_book_id: 1, status: "added" })],
    );
    const { user } = renderPage({ upload });
    await flush();

    await user.click(screen.getByRole("button", { name: "Done" }));
    await flush();
    expect(
      screen.getByRole("heading", { name: "Add books" }),
    ).toBeInTheDocument();
  });

  it("lists files still arriving in the Books table, below the Books", async () => {
    const upload = uploadOf(
      [book(1)],
      [
        file(1, { upload_book_id: 1 }),
        file(2, { name: "big.cbz", status: "waiting", file_type: "cbz" }),
        file(3, { name: "new.epub", status: "checking" }),
      ],
    );
    renderPage({ upload });
    await flush();

    const table = screen.getByRole("list", { name: "Books" }).parentElement!;
    const arriving = within(table).getByRole("list", {
      name: "Still arriving",
    });
    expect(within(arriving).getAllByRole("listitem")).toHaveLength(2);
    expect(within(arriving).getByText("big.cbz")).toBeInTheDocument();
    expect(within(arriving).getByText("Checking…")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Arriving" })).toBeNull();
  });

  it("says what a checked file without a Book waits for", async () => {
    const upload = uploadOf(
      [book(1, { status: "adding" })],
      [
        file(1, { upload_book_id: 1, folder: "Dune" }),
        file(2, { name: "Map.pdf", folder: "Dune", status: "ready" }),
        file(3, { name: "Notes.lit", folder: "Saga", status: "ready" }),
        file(4, { name: "Saga.epub", folder: "Saga", status: "waiting" }),
      ],
    );
    renderPage({ upload });
    await flush();

    const arriving = screen.getByRole("list", { name: "Still arriving" });
    const rows = within(arriving).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("Waiting for its book to be added");
    expect(rows[1]).toHaveTextContent("Waiting for the other files in Saga");
  });

  it("sets where Books go before any has arrived", async () => {
    const upload = uploadOf(
      [],
      [file(1, { name: "big.cbz", status: "waiting", file_type: "cbz" })],
    );
    renderPage({ upload });
    await flush();

    expect(
      screen.getByRole("combobox", { name: "Library for every book" }),
    ).toBeEnabled();
    expect(
      screen.getByRole("list", { name: "Still arriving" }),
    ).toBeInTheDocument();
  });

  it("starts a new Upload, not the last one's summary, when Add books is finishing it", async () => {
    const upload = uploadOf(
      [book(1, { status: "added", book_id: 42 })],
      [file(1, { upload_book_id: 1, status: "added" })],
    );
    renderPage({ upload, state: { finishing: upload.id } });
    await flush();

    expect(
      screen.getByRole("heading", { name: "Add books" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Upload complete" }),
    ).not.toBeInTheDocument();
  });

  it("shows the review when the Upload Add books was finishing has more to do", async () => {
    // Another tab put a file back, so finishing it was refused.
    const upload = uploadOf([book(1)], [file(1, { upload_book_id: 1 })]);
    const { client } = renderPage({ upload, state: { finishing: upload.id } });
    await flush();

    expect(
      screen.getByRole("button", { name: "Add 1 book" }),
    ).toBeInTheDocument();

    // Once it's done again, it's this Upload's summary, still open.
    act(() => {
      client.setQueryData([UploadsQueryKey.CurrentUpload], {
        ...upload,
        revision: 6,
        books: [{ ...upload.books[0], status: "added", book_id: 42 }],
        files: [{ ...upload.files[0], status: "added" }],
        pending: false,
        complete: true,
      });
    });
    await flush();
    expect(
      screen.getByRole("heading", { name: "Upload complete" }),
    ).toBeInTheDocument();
  });

  it("discards the Upload after asking, saying added Books stay", async () => {
    const upload = uploadOf(
      [book(1, { status: "added", book_id: 42 }), book(2)],
      [
        file(1, { upload_book_id: 1, status: "added" }),
        file(2, { upload_book_id: 2 }),
      ],
    );
    const { request, user } = renderPage({ upload });
    await flush();

    await user.click(screen.getByRole("button", { name: "Discard upload" }));
    const dialog = screen.getByRole("dialog");
    expect(
      within(dialog).getByText(
        /Books you've already added stay in your library/,
      ),
    ).toBeInTheDocument();
    expect(writes(request)).toEqual([]);

    await user.click(
      within(dialog).getByRole("button", { name: "Discard upload" }),
    );
    await flush();
    expect(writes(request)).toEqual([
      ["DELETE", "/uploads/current", { upload_id: 3, revision: 5 }],
    ]);
    expect(
      screen.getByRole("heading", { name: "Add books" }),
    ).toBeInTheDocument();
  });

  it("closes the discard confirmation when the page comes to show another Upload", async () => {
    const upload = uploadOf([book(1)], [file(1, { upload_book_id: 1 })]);
    const { client, request, user } = renderPage({ upload });
    await flush();

    await user.click(screen.getByRole("button", { name: "Discard upload" }));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    // Another tab discarded it and started another.
    act(() => {
      client.setQueryData([UploadsQueryKey.CurrentUpload], {
        ...upload,
        id: 4,
      });
    });
    await flush();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(writes(request)).toEqual([]);
  });
});

describe("UploadPage questions and corrections", () => {
  beforeEach(() => {
    vi.stubGlobal("__APP_VERSION__", "test");
    setAuth({ permissions: ["books:read", "uploads:write"] });
  });

  afterEach(() => {
    toast.dismiss();
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  const dune = {
    id: 41,
    title: "Dune",
    authors: ["Frank Herbert"],
    library_id: 1,
    library_name: "Books",
    file_types: ["epub"],
  };

  it("waits for every answer before adding, and links to the first question", async () => {
    const scrolled = vi
      .spyOn(HTMLElement.prototype, "scrollIntoView")
      .mockImplementation(() => {});
    vi.stubGlobal(
      "matchMedia",
      vi.fn(() => ({ matches: false })),
    );
    vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
      cb(0);
      return 0;
    });
    const upload = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune",
            match_book_id: 41,
            question: "in_library",
            asking: true,
          }),
          book(2),
        ],
        [file(1, { upload_book_id: 1 }), file(2, { upload_book_id: 2 })],
      ),
      library_books: [dune],
      questions_left: 1,
    };
    const { request, user } = renderPage({ upload });
    await flush();

    expect(
      screen.getByRole("heading", { name: "1 question for you" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Add \d/ })).toBeNull();
    await user.click(screen.getByRole("button", { name: "1 question left" }));
    await flush();
    expect(scrolled.mock.contexts[0]).toHaveAttribute(
      "id",
      "upload-question-book-1",
    );

    await user.click(screen.getByRole("button", { name: "Add to that book" }));
    await flush();
    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/books/1/answer",
        { upload_id: 3, revision: 5, answer: "existing", match_book_id: 41 },
      ],
    ]);
  });

  it("shrinks an answered question to one line that can be changed", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune",
            match_book_id: 41,
            target_book_id: 41,
            answer: "existing",
            question: "other_library",
          }),
        ],
        [file(1, { upload_book_id: 1 })],
      ),
      library_books: [{ ...dune, library_name: "Annex", library_id: 2 }],
    };
    const { request, user } = renderPage({ upload });
    await flush();

    expect(
      screen.getByRole("heading", { name: "1 question answered" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Adding to the book in Annex")).toBeInTheDocument();
    // Its file joins a Book already there, so it's no new Book.
    expect(screen.getByRole("button", { name: "Add 1 file" })).toBeEnabled();

    await user.click(
      screen.getByRole("button", { name: "Change answer for Dune" }),
    );
    await user.click(
      screen.getByRole("button", { name: "Make a new book here" }),
    );
    await flush();
    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/books/1/answer",
        { upload_id: 3, revision: 5, answer: "new", match_book_id: 41 },
      ],
    ]);
  });

  it("asks about a copy, and lists copies left out with a way to add them", async () => {
    const upload = {
      ...uploadOf(
        [book(1, { title: "Dune" }), book(2, { title: "Saga" })],
        [
          file(1, {
            name: "Dune.epub",
            upload_book_id: 1,
            copy_of_file_id: 9,
            copy_of_book_id: 41,
            asking_copy: true,
          }),
          file(2, {
            name: "Saga.epub",
            upload_book_id: 2,
            copy_of_upload_file_id: 3,
            copy_answer: "leave_out",
          }),
          file(3, { name: "Saga copy.epub", upload_book_id: 2 }),
        ],
      ),
      library_books: [dune],
      questions_left: 1,
    };
    const { request, user } = renderPage({ upload });
    await flush();

    expect(
      screen.getByText(/This exact file is already in Books, in/),
    ).toBeInTheDocument();
    const leftOut = screen
      .getByRole("heading", { name: "Left out" })
      .closest("section")!;
    expect(
      within(leftOut).getByText("Chosen more than once in this upload"),
    ).toBeInTheDocument();
    await user.click(
      within(leftOut).getByRole("button", { name: "Add Saga.epub anyway" }),
    );
    await user.click(screen.getByRole("button", { name: "Leave it out" }));
    await flush();
    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/files/2/copy",
        { upload_id: 3, revision: 5, answer: "add" },
      ],
      [
        "POST",
        "/uploads/current/files/1/copy",
        { upload_id: 3, revision: 5, answer: "leave_out" },
      ],
    ]);
  });

  it("asks nothing about a copy in a library the user lost", async () => {
    const upload = uploadOf(
      [book(1, { title: "Dune" })],
      [
        file(1, {
          name: "Dune.epub",
          upload_book_id: 1,
          copy_of_file_id: 9,
          copy_of_book_id: null,
          asking_copy: false,
        }),
      ],
    );
    renderPage({ upload });
    await flush();
    expect(screen.queryByText(/This exact file is/)).toBeNull();
    expect(screen.queryByText(/question/)).toBeNull();
  });

  it("offers nowhere to move a file to a role that can't see the library's books, when the upload has no other", async () => {
    setAuth({ permissions: ["uploads:write"] });
    const upload = uploadOf(
      [book(1, { title: "Dune" })],
      [file(1, { name: "Dune.epub", upload_book_id: 1 })],
    );
    const { user } = renderPage({ upload });
    await flush();
    await user.click(screen.getByRole("button", { name: "Files of Dune" }));
    await user.click(
      screen.getByRole("button", { name: "More for Dune.epub" }),
    );
    expect(
      screen.queryByRole("menuitem", { name: "Move to another book" }),
    ).toBeNull();
  });

  it("counts a Book's files of one format, and numbers them as the review does", async () => {
    const upload = uploadOf(
      [book(1, { title: "Dune" })],
      [
        file(1, { name: "Dune.epub", upload_book_id: 1 }),
        file(2, { name: "Dune A.m4b", upload_book_id: 1, file_type: "m4b" }),
        file(3, { name: "Dune B.m4b", upload_book_id: 1, file_type: "m4b" }),
      ],
    );
    const { user } = renderPage({ upload });
    await flush();
    expect(screen.getByText("M4B ×2")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Files of Dune" }));
    const row = (name: string) =>
      screen.getByText(name).closest("div.border-t") as HTMLElement;
    expect(within(row("Dune A.m4b")).getByText("M4B 1")).toBeInTheDocument();
    expect(within(row("Dune B.m4b")).getByText("M4B 2")).toBeInTheDocument();
    expect(within(row("Dune.epub")).getByText("EPUB")).toBeInTheDocument();
  });

  it("names an author once who holds two roles", async () => {
    const upload = uploadOf(
      [book(1, { title: "Saga", authors: ["Fiona Staples", "Fiona Staples"] })],
      [file(1, { name: "Saga.cbz", upload_book_id: 1, file_type: "cbz" })],
    );
    renderPage({ upload });
    await flush();
    expect(screen.getByText("Fiona Staples")).toBeInTheDocument();
  });

  it("opens a Book's files from anywhere on its row but its controls", async () => {
    const upload = uploadOf(
      [book(1, { title: "Dune" })],
      [file(1, { name: "Dune.epub", upload_book_id: 1 })],
    );
    const { user } = renderPage({ upload });
    await flush();
    const toggle = screen.getByRole("button", { name: "Files of Dune" });
    await user.click(screen.getByText("Dune"));
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    await user.click(screen.getByText("Dune"));
    expect(toggle).toHaveAttribute("aria-expanded", "false");

    await user.click(
      screen.getByRole("combobox", { name: "Library for Dune" }),
    );
    expect(toggle).toHaveAttribute("aria-expanded", "false");
  });

  it("names a row after the library's book it joins, for screen readers too", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune (Ace)",
            target_book_id: 41,
            match_book_id: 41,
            answer: "existing",
          }),
        ],
        [file(1, { upload_book_id: 1 })],
      ),
      library_books: [dune],
    };
    renderPage({ upload });
    await flush();
    expect(
      screen.getByRole("button", { name: "Files of Dune" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "More for Dune" }),
    ).toBeInTheDocument();
  });

  it("corrects a file's Book and role from its menu", async () => {
    const upload = uploadOf(
      [book(1, { title: "Dune" }), book(2, { title: "Saga" })],
      [
        file(1, { name: "Dune.epub", upload_book_id: 1 }),
        file(2, { name: "Dune.pdf", upload_book_id: 1, file_type: "pdf" }),
        file(3, { name: "Saga.epub", upload_book_id: 2 }),
      ],
    );
    const { request, user } = renderPage({ upload });
    await flush();
    await user.click(screen.getByRole("button", { name: "Files of Dune" }));

    await user.click(screen.getByRole("button", { name: "More for Dune.pdf" }));
    await user.click(
      screen.getByRole("menuitem", { name: "Make a separate book" }),
    );
    await flush();
    await user.click(screen.getByRole("button", { name: "More for Dune.pdf" }));
    await user.click(screen.getByRole("menuitem", { name: "Make supplement" }));
    await flush();
    await user.click(screen.getByRole("button", { name: "More for Dune.pdf" }));
    await user.click(
      screen.getByRole("menuitem", { name: "Move to another book" }),
    );
    await flush();
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByLabelText(/Saga/));
    await user.click(within(dialog).getByRole("button", { name: "Move file" }));
    await flush();

    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/files/2/move",
        { upload_id: 3, revision: 5, separate: true },
      ],
      [
        "POST",
        "/uploads/current/files/2/role",
        { upload_id: 3, revision: 5, supplement: true },
      ],
      [
        "POST",
        "/uploads/current/files/2/move",
        { upload_id: 3, revision: 5, upload_book_id: 2 },
      ],
    ]);
  });

  it("moves every file of a Book into another from the Book's menu", async () => {
    const upload = uploadOf(
      [book(1, { title: "Dune" }), book(2, { title: "Dune (Audio)" })],
      [
        file(1, { name: "Dune.epub", upload_book_id: 1 }),
        file(2, { name: "Dune.pdf", upload_book_id: 2, file_type: "pdf" }),
      ],
    );
    const { request, user } = renderPage({ upload });
    await flush();
    await user.click(
      screen.getByRole("button", { name: "More for Dune (Audio)" }),
    );
    await user.click(
      screen.getByRole("menuitem", { name: "Move files to another book" }),
    );
    await flush();
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByLabelText(/^Dune/));
    await user.click(
      within(dialog).getByRole("button", { name: "Move files" }),
    );
    await flush();

    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/books/2/move",
        { upload_id: 3, revision: 5, upload_book_id: 1 },
      ],
    ]);
  });

  it("keeps a file Shisho can't open as a supplement of a Book chosen for it", async () => {
    const upload = uploadOf(
      [book(1, { title: "Dune" })],
      [
        file(1, { name: "Dune.epub", upload_book_id: 1 }),
        file(2, {
          name: "Notes.lit",
          status: "problem",
          problem: "unsupported",
          file_type: "lit",
          can_be_main: false,
        }),
      ],
    );
    const { request, user } = renderPage({ upload });
    await flush();
    await user.click(
      screen.getByRole("button", { name: "Add Notes.lit as a supplement" }),
    );
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByLabelText(/Dune/));
    await user.click(
      within(dialog).getByRole("button", { name: "Add as supplement" }),
    );
    await flush();
    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/files/2/move",
        { upload_id: 3, revision: 5, upload_book_id: 1 },
      ],
    ]);
  });

  it("names each type a Book in a library has once, with how many", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune",
            match_book_id: 41,
            question: "in_library",
            asking: true,
          }),
        ],
        [file(1, { upload_book_id: 1 })],
      ),
      library_books: [{ ...dune, file_types: ["epub", "epub", "pdf"] }],
      questions_left: 1,
    };
    renderPage({ upload });
    await flush();
    expect(screen.getByText(/with 2 EPUBs and PDF/)).toBeInTheDocument();
  });

  it("adds to another book than the one asked about", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune",
            match_book_id: 41,
            question: "in_library",
            asking: true,
          }),
        ],
        [file(1, { upload_book_id: 1 })],
      ),
      library_books: [dune],
      questions_left: 1,
    };
    const saga = {
      id: 60,
      title: "Saga",
      library_id: 1,
      authors: [],
      files: [],
    };
    const { request, user } = renderPage({
      upload,
      get: (path) =>
        path === "/books" ? { items: [dune, saga], total: 2 } : [],
    });
    await flush();
    await user.click(screen.getByRole("button", { name: "Another book…" }));
    await flush();
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).queryByLabelText(/Dune/)).toBeNull();
    await user.click(within(dialog).getByLabelText(/Saga/));
    await user.click(
      within(dialog).getByRole("button", { name: "Add to this book" }),
    );
    await flush();
    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/books/1/answer",
        {
          upload_id: 3,
          revision: 5,
          answer: "existing",
          match_book_id: 41,
          book_id: 60,
        },
      ],
    ]);
  });

  it("offers no other book to a role that can't see the library's books", async () => {
    setAuth({ permissions: ["uploads:write"] });
    const upload = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune",
            match_book_id: 41,
            question: "in_library",
            asking: true,
          }),
        ],
        [file(1, { upload_book_id: 1 })],
      ),
      library_books: [dune],
      questions_left: 1,
    };
    renderPage({ upload });
    await flush();
    expect(
      screen.getByRole("button", { name: "Add to that book" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Another book…" })).toBeNull();
  });

  it("names the type of a converted copy's original when it keeps its name", async () => {
    const upload = {
      ...uploadOf(
        [book(1, { title: "Comic" })],
        [
          file(1, {
            name: "Comic.cbz",
            upload_book_id: 1,
            file_type: "cbz",
            convertible: true,
            converted_file_type: "cbz",
            converted_name: "Comic.cbz",
            converted_from: "rar",
            copy_of_file_id: 9,
            copy_of_book_id: 41,
            asking_copy: true,
          }),
        ],
      ),
      library_books: [dune],
      questions_left: 1,
    };
    renderPage({ upload });
    await flush();
    const question = screen
      .getByText(/it was converted from/)
      .closest("li") as HTMLElement;
    expect(question).toHaveTextContent(
      "The RAR file it was converted from is already in Books, in Dune. Add another copy?",
    );
  });

  it("doesn't count a copy still asked about among the files a Book question adds", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune",
            match_book_id: 41,
            question: "in_library",
          }),
        ],
        [
          file(1, {
            name: "Dune.epub",
            upload_book_id: 1,
            copy_of_file_id: 9,
            copy_of_book_id: 41,
            asking_copy: true,
          }),
          file(2, { name: "01 Dune.mp3", upload_book_id: 1, file_type: "mp3" }),
        ],
      ),
      library_books: [dune],
      questions_left: 2,
    };
    renderPage({ upload });
    await flush();
    expect(
      screen.getByText(/to that book\?/).closest("li") as HTMLElement,
    ).toHaveTextContent(/Add this file to that book\?/);
  });

  it("counts only what's still to add in a row shared with an added Book", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune",
            status: "added",
            book_id: 41,
            target_book_id: 41,
          }),
          book(2, { title: "Dune", target_book_id: 41, answer: "existing" }),
        ],
        [
          file(1, { name: "01.mp3", upload_book_id: 1, status: "added" }),
          file(2, { name: "02.mp3", upload_book_id: 1, status: "added" }),
          file(3, { name: "Dune.epub", upload_book_id: 2, size: 500 }),
        ],
      ),
      library_books: [dune],
    };
    const { user } = renderPage({ upload });
    await flush();

    const section = screen
      .getByRole("heading", { name: /^3 files/ })
      .closest("section") as HTMLElement;
    expect(
      within(section).getByRole("heading", { level: 2 }),
    ).toHaveTextContent("3 files2 files added");
    expect(within(section).getByText("500 B")).toBeInTheDocument();
    await user.click(
      within(section).getByRole("button", { name: "More for Dune" }),
    );
    expect(
      screen.getByRole("menuitem", { name: "Remove the files not added yet" }),
    ).toBeInTheDocument();
  });

  it("says which other book an answer chose", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune",
            match_book_id: 41,
            target_book_id: 60,
            answer: "existing",
            question: "in_library",
          }),
        ],
        [file(1, { upload_book_id: 1 })],
      ),
      library_books: [dune, { ...dune, id: 60, title: "Saga", file_types: [] }],
    };
    renderPage({ upload });
    await flush();
    expect(screen.getByText("Adding to Saga in Books")).toBeInTheDocument();
  });

  it("names a converted copy as it's added, and says its original is the copy", async () => {
    const upload = {
      ...uploadOf(
        [book(1, { title: "Harbor Lights" })],
        [
          file(1, {
            name: "Harbor Lights.qaw",
            upload_book_id: 1,
            file_type: "qaw",
            convertible: true,
            converted_file_type: "epub",
            converted_name: "Harbor Lights.epub",
            converted_from: "qaw",
            copy_of_file_id: 9,
            copy_of_book_id: 41,
            asking_copy: true,
          }),
        ],
      ),
      library_books: [dune],
      questions_left: 1,
    };
    renderPage({ upload });
    await flush();
    const question = screen
      .getByText(/which it was converted from/)
      .closest("li") as HTMLElement;
    expect(
      within(question).getByRole("heading", { name: /Harbor Lights\.epub/ }),
    ).toBeInTheDocument();
    expect(question).toHaveTextContent(
      "Harbor Lights.qaw, which it was converted from, is already in Books, in Dune. Add another copy?",
    );
  });

  it("counts new Books apart from files joining Books already there", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, { title: "Dune" }),
          book(2, { title: "Saga" }),
          book(3, { title: "Emma", target_book_id: 41 }),
        ],
        [
          file(1, { upload_book_id: 1 }),
          file(2, { upload_book_id: 2 }),
          file(3, { upload_book_id: 3 }),
        ],
      ),
      library_books: [dune],
    };
    renderPage({ upload });
    await flush();
    expect(
      screen.getByRole("button", { name: "Add 2 books and 1 file" }),
    ).toBeEnabled();
    expect(
      screen.getByRole("heading", { name: "2 books and 1 file" }),
    ).toBeInTheDocument();
  });

  it("says when nothing was added", async () => {
    const upload = uploadOf(
      [],
      [file(1, { name: "broken.epub", status: "problem", problem: "damaged" })],
    );
    renderPage({ upload });
    await flush();
    expect(screen.getByText(/Nothing added/)).toBeInTheDocument();
  });

  it("says a file's chosen Book is out of reach, and where it goes instead", async () => {
    const upload = uploadOf(
      [
        book(1, {
          title: "Dune",
          target_book_id: 41,
          answer: "existing",
          target_lost: true,
        }),
      ],
      [file(1, { upload_book_id: 1 })],
    );
    renderPage({ upload });
    await flush();
    expect(
      screen.getByText(
        "You can no longer add to the book you chose, so these files will make a new book.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByText(/To the book in/)).not.toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "Library for Dune" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add 1 book" })).toBeEnabled();
  });

  it("names a converted file as it's added, what it was, and what becomes of the original", async () => {
    const upload = uploadOf(
      [book(1, { title: "Comic" }), book(2, { title: "Story" })],
      [
        file(1, {
          name: "Comic.cbz",
          upload_book_id: 1,
          file_type: "cbz",
          convertible: true,
          converted_file_type: "cbz",
          converted_name: "Comic.cbz",
          converted_from: "rar",
          keeps_original: true,
        }),
        file(2, {
          name: "Story.qaw",
          upload_book_id: 2,
          file_type: "qaw",
          convertible: true,
          converted_file_type: "epub",
          converted_name: "Story.epub",
          converted_from: "qaw",
        }),
      ],
    );
    const { user } = renderPage({ upload });
    await flush();
    await user.click(screen.getByRole("button", { name: "Files of Comic" }));
    await user.click(screen.getByRole("button", { name: "Files of Story" }));
    expect(
      screen.getByText(
        "Converted from Comic.cbz, a RAR file. The original is kept as a supplement.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("Story.epub")).toBeInTheDocument();
    expect(
      screen.getByText(
        "Converted from Story.qaw. The original is deleted once it's added.",
      ),
    ).toBeInTheDocument();
  });

  it("shows a Book's main files before its supplements", async () => {
    const upload = uploadOf(
      [book(1, { title: "Atlas" })],
      [
        file(1, { name: "Map.pdf", upload_book_id: 1, supplement: true }),
        file(2, { name: "Atlas.epub", upload_book_id: 1 }),
      ],
    );
    const { user } = renderPage({ upload });
    await flush();
    await user.click(screen.getByRole("button", { name: "Files of Atlas" }));
    const names = screen
      .getAllByText(/^(Map\.pdf|Atlas\.epub)$/)
      .map((n) => n.textContent);
    expect(names).toEqual(["Atlas.epub", "Map.pdf"]);
  });

  it("shows files added to an already added Book in its row, and where they went", async () => {
    const upload = {
      ...uploadOf(
        [
          book(1, { title: "Starling", status: "added", book_id: 41 }),
          book(2, {
            title: "Starling",
            status: "added",
            book_id: 41,
            target_book_id: 41,
          }),
          book(3, {
            title: "Dune (Ace)",
            status: "added",
            book_id: 50,
            target_book_id: 50,
          }),
        ],
        [
          file(1, { upload_book_id: 1, status: "added" }),
          file(2, {
            name: "Old.lit",
            upload_book_id: 2,
            status: "added",
            supplement: true,
          }),
          file(3, { upload_book_id: 3, status: "added" }),
        ],
      ),
      library_books: [
        {
          ...dune,
          id: 41,
          title: "Starling",
          library_id: 1,
          library_name: "Books",
        },
        { ...dune, id: 50, library_id: 2, library_name: "Annex" },
      ],
    };
    renderPage({ upload });
    await flush();
    expect(screen.getAllByRole("link", { name: "Starling" })).toHaveLength(1);
    // Named as the library's Book its files joined.
    expect(screen.getByText("Dune")).toBeInTheDocument();
    expect(screen.queryByText("Dune (Ace)")).toBeNull();
    expect(screen.getByText("Books and Annex")).toBeInTheDocument();
    expect(screen.getByText(/1 book and 2 files added/)).toBeInTheDocument();
  });

  it("says a Book is converting, or why its library can't add it", async () => {
    const upload = uploadOf(
      [
        book(1, { title: "Story", converting: true }),
        book(2, {
          title: "Tale",
          blocked: "Books can't convert .qaw files. Choose a library that can.",
        }),
        book(3, { title: "Dune" }),
      ],
      [
        file(1, {
          name: "Story.qaw",
          upload_book_id: 1,
          status: "converting",
          file_type: "qaw",
          convertible: true,
        }),
        file(2, {
          name: "Tale.qaw",
          upload_book_id: 2,
          file_type: "qaw",
          convertible: true,
        }),
        file(3, { upload_book_id: 3 }),
      ],
    );
    renderPage({ upload });
    await flush();
    expect(screen.getByText(/Converting for Books/)).toBeInTheDocument();
    expect(
      screen.getByText(
        "Books can't convert .qaw files. Choose a library that can.",
      ),
    ).toBeInTheDocument();
    // Adding waits for the conversion.
    expect(
      screen.queryByRole("button", { name: /^Add \d/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByText(
        "Some books can't be added yet. Fix them or take them out to continue.",
      ),
    ).toBeInTheDocument();
  });

  it("adds the Books that can be added without one that can't", async () => {
    const upload = uploadOf(
      [
        book(1, {
          title: "Tale",
          blocked: "Books can't convert .qaw files. Choose a library that can.",
        }),
        book(2, { title: "Dune" }),
      ],
      [
        file(1, {
          name: "Tale.qaw",
          upload_book_id: 1,
          file_type: "qaw",
          convertible: true,
        }),
        file(2, { upload_book_id: 2 }),
      ],
    );
    renderPage({ upload });
    await flush();
    expect(
      screen.getByText(
        "1 book can't be added yet. The others can be added without it.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add 1 book" }),
    ).toBeInTheDocument();
  });

  it("starts an Upload of files for a Book from Add files", async () => {
    renderPage({
      upload: null,
      search: "?library=1&book=41",
      get: (path) =>
        path === "/books/41" ? { id: 41, title: "Dune" } : undefined,
    });
    await flush();
    expect(
      screen.getByRole("heading", { name: "Add files to Dune" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Every file you choose is added to this book/),
    ).toBeInTheDocument();
  });
  describe("audiobooks", () => {
    const track = (id: number, name: string, title: string) =>
      file(id, {
        upload_book_id: 1,
        name,
        file_type: "mp3",
        upload_audiobook_id: 7,
        track_title: title,
        duration_seconds: 65,
      });
    const audiobook = (
      overrides: Partial<UploadResponse["audiobooks"][number]> = {},
    ): UploadResponse["audiobooks"][number] => ({
      id: 7,
      pinned: false,
      order_confirmed: false,
      answer: null,
      join_file_id: null,
      upload_book_id: 1,
      file_ids: [2, 1],
      file_type: "mp3",
      asks_order: false,
      asking_order: false,
      arriving: false,
      join: null,
      asking_join: false,
      joins: false,
      join_order: [],
      join_paths: [],
      joined: null,
      ...overrides,
    });

    it("lists a Book's main files in the order the server says sets its details", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", details_order: [4, 2, 3] })],
          [
            track(1, "02 Dune.mp3", "Chapter 2"),
            track(2, "01 Dune.mp3", "Chapter 1"),
            file(3, { name: "Dune.epub", upload_book_id: 1 }),
            file(4, { name: "Dune.pdf", upload_book_id: 1, file_type: "pdf" }),
          ],
        ),
        audiobooks: [audiobook()],
      };
      const { user } = renderPage({ upload });
      await flush();
      // The row's formats come in the same order.
      expect(
        screen.getAllByText(/^(PDF|MP3|EPUB)$/).map((el) => el.textContent),
      ).toEqual(["PDF", "MP3", "EPUB"]);
      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      const order = ["Dune.pdf", "Audiobook, 2 Tracks", "Dune.epub"].map(
        (text) => screen.getByText(text),
      );
      for (let i = 1; i < order.length; i++) {
        expect(
          order[i - 1].compareDocumentPosition(order[i]) &
            Node.DOCUMENT_POSITION_FOLLOWING,
        ).toBeTruthy();
      }
    });

    it("lists main files no details order places in the order they were chosen, as the badges go", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", details_order: [] })],
          [
            track(1, "02 Dune.mp3", "Chapter 2"),
            track(2, "01 Dune.mp3", "Chapter 1"),
            file(3, {
              name: "Dune.pdf",
              upload_book_id: 1,
              file_type: "pdf",
              position: 0,
            }),
          ],
        ),
        audiobooks: [audiobook()],
      };
      const { user } = renderPage({ upload });
      await flush();
      expect(
        screen.getAllByText(/^(PDF|MP3)$/).map((el) => el.textContent),
      ).toEqual(["PDF", "MP3"]);
      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      expect(
        screen
          .getByText("Dune.pdf")
          .compareDocumentPosition(screen.getByText("Audiobook, 2 Tracks")) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
    });

    it("lists an audiobook's Tracks in the order they play, and splits it", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune" })],
          [
            track(1, "02 Dune.mp3", "Chapter 2"),
            track(2, "01 Dune.mp3", "Chapter 1"),
          ],
        ),
        audiobooks: [audiobook()],
      };
      const { request, user } = renderPage({ upload });
      await flush();

      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      expect(screen.getByText("Audiobook, 2 Tracks")).toBeInTheDocument();
      const tracks = screen.getByRole("list", { name: "Tracks" });
      const names = within(tracks)
        .getAllByRole("listitem")
        .map((li) => li.textContent);
      expect(names[0]).toContain("01 Dune.mp3");
      expect(names[0]).toContain("Chapter 1");
      expect(names[1]).toContain("02 Dune.mp3");

      await user.click(
        screen.getByRole("button", {
          name: "More for the audiobook of 01 Dune.mp3 and 1 more Track",
        }),
      );
      await user.click(
        screen.getByRole("menuitem", { name: "Split into separate Files" }),
      );
      await flush();
      expect(writes(request)).toEqual([
        [
          "POST",
          "/uploads/current/audiobooks/7/split",
          { upload_id: 3, revision: 5 },
        ],
      ]);
    });

    it("shows an audiobook of one file as that file, not as one Track", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [
            file(1, {
              upload_book_id: 1,
              name: "Dune.m4b",
              file_type: "m4b",
              upload_audiobook_id: 7,
              track_title: "Dune",
              duration_seconds: 65,
            }),
            file(2, { upload_book_id: 1, name: "Dune.epub" }),
          ],
        ),
        audiobooks: [audiobook({ file_ids: [1], file_type: "m4b" })],
      };
      const { request, user } = renderPage({ upload });
      await flush();

      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      expect(screen.queryByText(/1 Track/)).not.toBeInTheDocument();
      expect(
        screen.queryByRole("list", { name: "Tracks" }),
      ).not.toBeInTheDocument();
      expect(screen.getByText("Dune.m4b")).toBeInTheDocument();

      await user.click(
        screen.getByRole("button", { name: "More for Dune.m4b" }),
      );
      // In the order a file's menu has them.
      expect(screen.getAllByRole("menuitem").map((m) => m.textContent)).toEqual(
        [
          "Make supplement",
          "Make a separate book",
          "Move to another book",
          "Remove from upload",
        ],
      );
      await user.click(
        screen.getByRole("menuitem", { name: "Make supplement" }),
      );
      await flush();
      expect(writes(request)).toEqual([
        [
          "POST",
          "/uploads/current/files/1/role",
          { upload_id: 3, revision: 5, supplement: true },
        ],
      ]);
    });

    it("names a converted audiobook file as it's added, as any file", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [
            file(1, {
              upload_book_id: 1,
              name: "Dune.flac",
              file_type: "flac",
              size: 900,
              convertible: true,
              converted_file_type: "m4b",
              converted_name: "Dune.m4b",
              converted_from: "flac",
              converted_size: 300,
              upload_audiobook_id: 7,
            }),
            file(2, { upload_book_id: 1, name: "Dune.epub" }),
          ],
        ),
        audiobooks: [audiobook({ file_ids: [1], file_type: "m4b" })],
      };
      const { user } = renderPage({ upload });
      await flush();

      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      expect(screen.getByText("Dune.m4b")).toBeInTheDocument();
      expect(screen.queryByText("Dune.flac")).not.toBeInTheDocument();
      expect(
        screen.getByText(
          "Converted from Dune.flac. The original is deleted once it's added.",
        ),
      ).toBeInTheDocument();
      expect(screen.getByText("300 B")).toBeInTheDocument();
    });

    it("names a converted Track as it's added", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [
            file(1, {
              upload_book_id: 1,
              name: "Dune.flac",
              file_type: "flac",
              size: 900,
              convertible: true,
              converted_file_type: "m4b",
              converted_name: "Dune.m4b",
              converted_from: "flac",
              converted_size: 300,
              upload_audiobook_id: 7,
            }),
          ],
        ),
        audiobooks: [
          audiobook({ file_ids: [1], file_type: "m4b", arriving: true }),
        ],
      };
      const { user } = renderPage({ upload });
      await flush();

      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      const tracks = screen.getByRole("list", { name: "Tracks" });
      expect(within(tracks).getByText("Dune.m4b")).toBeInTheDocument();
      expect(within(tracks).getByText("300 B")).toBeInTheDocument();
      expect(screen.queryByText("Dune.flac")).not.toBeInTheDocument();
      expect(screen.queryByText("900 B")).not.toBeInTheDocument();
    });

    it("shows a file whose folder is still arriving as the audiobook it's starting", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [track(1, "01 Dune.mp3", "Chapter 1")],
        ),
        audiobooks: [audiobook({ file_ids: [1], arriving: true })],
      };
      const { user } = renderPage({ upload });
      await flush();

      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      expect(screen.getByText("Audiobook, 1 Track")).toBeInTheDocument();
    });

    it("asks about an audiobook of one file that's a copy as about that file", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune" })],
          [
            file(1, {
              upload_book_id: 1,
              name: "Dune.m4b",
              file_type: "m4b",
              upload_audiobook_id: 7,
              copy_of_file_id: 9,
              copy_of_book_id: 41,
              asking_copy: true,
            }),
          ],
        ),
        audiobooks: [audiobook({ file_ids: [1], file_type: "m4b" })],
        library_books: [dune],
        questions_left: 1,
      };
      renderPage({ upload });
      await flush();

      expect(
        screen.getByText(/This exact file is already in Books, in/),
      ).toBeInTheDocument();
      expect(screen.queryByText(/This Track is/)).not.toBeInTheDocument();
    });

    it("lists an audiobook left out as a copy once, and adds every Track", async () => {
      const copy = { copy_of_file_id: 9, copy_answer: "leave_out" as const };
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [
            { ...track(1, "02 Dune.mp3", "Chapter 2"), ...copy },
            {
              ...track(2, "01 Dune.mp3", "Chapter 1"),
              ...copy,
              copy_of_book_id: 41,
            },
          ],
        ),
        audiobooks: [audiobook()],
        library_books: [dune],
      };
      const { request, user } = renderPage({ upload });
      await flush();

      const leftOut = screen
        .getByRole("heading", { name: "Left out" })
        .closest("section")!;
      const add = within(leftOut).getAllByRole("button", { name: /anyway/ });
      expect(add.map((b) => b.getAttribute("aria-label"))).toEqual([
        "Add 01 Dune.mp3 and 1 more Track anyway",
      ]);
      await user.click(add[0]);
      await flush();
      expect(writes(request)).toEqual([
        [
          "POST",
          "/uploads/current/files/2/copy",
          { upload_id: 3, revision: 5, answer: "add" },
        ],
      ]);
    });

    it("combines an audiobook with the one the user picks", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [
            track(1, "01 Dune.mp3", "Chapter 1"),
            track(2, "02 Dune.mp3", "Chapter 2"),
            track(3, "03 Dune.mp3", "Chapter 3"),
          ],
        ),
        audiobooks: [
          audiobook({ id: 7, pinned: true, file_ids: [1] }),
          audiobook({ id: 8, pinned: true, file_ids: [2] }),
          audiobook({ id: 9, pinned: true, file_ids: [3] }),
        ],
      };
      const { request, user } = renderPage({ upload });
      await flush();

      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      await user.click(
        screen.getByRole("button", {
          name: "More for 01 Dune.mp3",
        }),
      );
      // As a file's menu starts, before what only an audiobook can do.
      expect(screen.getAllByRole("menuitem")[0]).toHaveTextContent(
        "Make supplement",
      );
      await user.click(
        screen.getByRole("menuitem", { name: "Combine with 03 Dune.mp3" }),
      );
      await flush();
      expect(writes(request)).toEqual([
        [
          "POST",
          "/uploads/current/audiobooks/7/combine",
          { upload_id: 3, revision: 5, audiobook_ids: [9] },
        ],
      ]);
    });

    it("asks nothing about the order while Tracks are still arriving", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [
            track(1, "Prologue.mp3", "Prologue"),
            track(2, "Arrakis.mp3", "Arrakis"),
          ],
        ),
        audiobooks: [audiobook({ asks_order: true, arriving: true })],
      };
      renderPage({ upload });
      await flush();
      expect(screen.queryByText("Order checked")).not.toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: "This order is right" }),
      ).not.toBeInTheDocument();
    });

    it("asks to check the order of Tracks nothing numbers", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [
            track(1, "Prologue.mp3", "Prologue"),
            track(2, "Arrakis.mp3", "Arrakis"),
          ],
        ),
        audiobooks: [audiobook({ asks_order: true, asking_order: true })],
        questions_left: 1,
      };
      const { request, user } = renderPage({ upload });
      await flush();

      expect(
        screen.getByRole("heading", { name: "1 question for you" }),
      ).toBeInTheDocument();
      expect(
        screen.getByText(/Neither the tags nor the names of these 2 files/),
      ).toBeInTheDocument();
      await user.click(
        screen.getByRole("button", { name: "This order is right" }),
      );
      await flush();
      expect(writes(request)).toEqual([
        [
          "POST",
          "/uploads/current/audiobooks/7/order",
          { upload_id: 3, revision: 5, file_ids: [2, 1] },
        ],
      ]);
    });

    it("asks whether Tracks join the library Book's audiobook, showing where they go", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", match_book_id: 41 })],
          [track(1, "Disc 2.mp3", "Disc 2")],
        ),
        audiobooks: [
          audiobook({
            file_ids: [1],
            asking_join: true,
            join: {
              id: 90,
              book_id: 41,
              file_type: "mp3",
              narrators: ["Scott Brick"],
              tracks: [
                {
                  id: 501,
                  relative_path: "Disc 1/01.mp3",
                  title: "Disc 1",
                  duration_seconds: 60,
                },
                {
                  id: 503,
                  relative_path: "Disc 3/01.mp3",
                  title: "Disc 3",
                  duration_seconds: 60,
                },
              ],
            },
            join_order: [
              { track_id: 501, file_id: null },
              { track_id: null, file_id: 1 },
              { track_id: 503, file_id: null },
            ],
            join_paths: ["Disc 2/Disc 2.mp3"],
          }),
        ],
        library_books: [
          {
            id: 41,
            title: "Dune",
            authors: ["Frank Herbert"],
            library_id: 1,
            library_name: "Books",
            file_types: ["mp3"],
          },
        ],
        questions_left: 1,
      };
      const { request, user } = renderPage({ upload });
      await flush();

      expect(
        screen.getByText(/audiobook of 2 Tracks, narrated by Scott Brick/),
      ).toBeInTheDocument();
      const rows = screen
        .getAllByText(/^Disc \d\/(01|Disc 2)\.mp3$/)
        .map((el) => el.textContent);
      // Shown where it would go, beside the File's own.
      expect(rows).toEqual([
        "Disc 1/01.mp3",
        "Disc 2/Disc 2.mp3",
        "Disc 3/01.mp3",
      ]);
      expect(screen.getByText("New")).toBeInTheDocument();
      // Only the new Track moves.
      for (const name of ["Disc 1/01.mp3", "Disc 3/01.mp3"]) {
        for (const control of [
          `Drag ${name}`,
          `Move ${name} up`,
          `Move ${name} down`,
        ]) {
          expect(screen.getByRole("button", { name: control })).toBeDisabled();
        }
      }
      expect(
        screen.getByRole("button", { name: "Drag Disc 2/Disc 2.mp3" }),
      ).toBeEnabled();
      expect(
        screen.getByRole("button", { name: "Move Disc 2/Disc 2.mp3 up" }),
      ).toBeEnabled();
      expect(
        screen.getByText(
          /Add this file to it as a Track, where you put it below/,
        ),
      ).toBeInTheDocument();

      await user.click(screen.getByRole("button", { name: "Add as Tracks" }));
      await flush();
      expect(writes(request)).toEqual([
        [
          "POST",
          "/uploads/current/audiobooks/7/answer",
          {
            upload_id: 3,
            revision: 5,
            answer: "tracks",
            join_file_id: 90,
            order: [
              { track_id: 501, file_id: null },
              { track_id: null, file_id: 1 },
              { track_id: 503, file_id: null },
            ],
          },
        ],
      ]);
    });
    it("tells Tracks of one name apart by their disc folders", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [
            { ...track(1, "Track 01.mp3", "One"), folder: "Dune/Disc 1" },
            { ...track(2, "Track 01.mp3", "Two"), folder: "Dune/Disc 2" },
          ],
        ),
        audiobooks: [audiobook({ file_ids: [1, 2] })],
      };
      const { user } = renderPage({ upload });
      await flush();

      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      const tracks = screen.getByRole("list", { name: "Tracks" });
      const names = within(tracks)
        .getAllByRole("listitem")
        .map((li) => li.textContent);
      expect(names[0]).toContain("Disc 1/Track 01.mp3");
      expect(names[1]).toContain("Disc 2/Track 01.mp3");
      // Their menus, and the order dialog, name them the same way.
      expect(
        screen.getByRole("button", { name: "More for Disc 1/Track 01.mp3" }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "More for Disc 2/Track 01.mp3" }),
      ).toBeInTheDocument();
      await user.click(
        screen.getByRole("button", {
          name: "More for the audiobook of Disc 1/Track 01.mp3 and 1 more Track",
        }),
      );
      await user.click(
        screen.getByRole("menuitem", { name: "Reorder Tracks" }),
      );
      const dialog = await screen.findByRole("dialog");
      expect(within(dialog).getByText("Disc 1/Track 01.mp3")).toBeVisible();
      expect(within(dialog).getByText("Disc 2/Track 01.mp3")).toBeVisible();
      expect(within(dialog).queryByText(/^Dune\//)).not.toBeInTheDocument();
    });

    it("keeps the disc folders of an audiobook split into one per disc", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false })],
          [
            { ...track(1, "Track 01.mp3", "One"), folder: "Dune/Disc 1" },
            { ...track(2, "Track 02.mp3", "Two"), folder: "Dune/Disc 1" },
            {
              ...track(3, "Track 01.mp3", "Three"),
              folder: "Dune/Disc 2",
              upload_audiobook_id: 8,
            },
            {
              ...track(4, "Track 01.mp3", "Four"),
              folder: "Dune/Disc 3",
              upload_audiobook_id: 9,
              status: "converting" as const,
            },
          ],
        ),
        audiobooks: [
          audiobook({ file_ids: [1, 2] }),
          audiobook({ id: 8, file_ids: [3] }),
          audiobook({ id: 9, file_ids: [4] }),
        ],
      };
      const { user } = renderPage({ upload });
      await flush();

      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      const tracks = screen.getByRole("list", { name: "Tracks" });
      const names = within(tracks)
        .getAllByRole("listitem")
        .map((li) => li.textContent);
      expect(names[0]).toContain("Disc 1/Track 01.mp3");
      expect(names[1]).toContain("Disc 1/Track 02.mp3");
      // The others, one file each, show as files with their folders.
      expect(screen.getByText("Disc 2/Track 01.mp3")).toBeInTheDocument();
      expect(screen.getByText("Disc 3/Track 01.mp3")).toBeInTheDocument();
      expect(screen.getByText("Converting…")).toBeInTheDocument();

      // The others' menus are told apart by their folders, as is its own,
      // which tells them apart too.
      expect(
        screen.getByRole("button", { name: "More for Disc 2/Track 01.mp3" }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "More for Disc 3/Track 01.mp3" }),
      ).toBeInTheDocument();
      await user.click(
        screen.getByRole("button", {
          name: "More for the audiobook of Disc 1/Track 01.mp3 and 1 more Track",
        }),
      );
      expect(
        screen.getByRole("menuitem", {
          name: "Combine with Disc 2/Track 01.mp3",
        }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("menuitem", {
          name: "Combine with Disc 3/Track 01.mp3",
        }),
      ).toBeInTheDocument();
    });

    it("numbers Tracks that joined a library's audiobook by their places there", async () => {
      const upload = {
        ...uploadOf(
          [
            book(1, {
              title: "Dune",
              status: "added",
              book_id: 41,
              asking: false,
            }),
          ],
          [{ ...track(1, "Disc 2.mp3", "Disc 2"), status: "added" as const }],
        ),
        audiobooks: [
          audiobook({
            file_ids: [1],
            answer: "tracks",
            join_file_id: 90,
            joined: { places: [2], paths: ["CD2/Disc 2.mp3"], of: 3 },
          }),
        ],
      };
      const { user } = renderPage({ upload });
      await flush();

      await user.click(screen.getByRole("button", { name: "Files of Dune" }));
      expect(
        screen.getByText(
          "1 Track added to the audiobook in the library, of 3 Tracks",
        ),
      ).toBeInTheDocument();
      const tracks = screen.getByRole("list", { name: "Tracks" });
      expect(within(tracks).getByRole("listitem").textContent).toMatch(
        /^2CD2\/Disc 2\.mp3/,
      );
    });

    it("doesn't offer a copy left out of a Book in a library the user lost", async () => {
      const upload = {
        ...uploadOf(
          [
            book(1, {
              title: "Dune",
              status: "added",
              book_id: 41,
              asking: false,
              takes_copies: false,
            }),
          ],
          [
            file(1, {
              name: "Dune.epub",
              upload_book_id: 1,
              copy_of_file_id: 9,
              copy_of_book_id: 41,
              copy_answer: "leave_out",
            }),
            { ...track(2, "01 Dune.mp3", "One"), status: "added" as const },
          ],
        ),
        audiobooks: [audiobook({ file_ids: [2] })],
        pending: false,
      };
      renderPage({ upload });
      await flush();

      expect(
        screen.getByRole("heading", { name: "Upload complete" }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: "Add Dune.epub anyway" }),
      ).not.toBeInTheDocument();
    });

    it("still offers a copy left out of a Book added without it", async () => {
      const upload = {
        ...uploadOf(
          [
            book(1, {
              title: "Dune",
              status: "added",
              book_id: 41,
              asking: false,
            }),
          ],
          [
            file(1, {
              name: "Dune.epub",
              upload_book_id: 1,
              copy_of_file_id: 9,
              copy_of_book_id: 41,
              copy_answer: "leave_out",
            }),
            { ...track(2, "01 Dune.mp3", "One"), status: "added" as const },
          ],
        ),
        audiobooks: [audiobook({ file_ids: [2] })],
        pending: false,
        library_books: [dune],
      };
      const { request, user } = renderPage({ upload });
      await flush();

      expect(
        screen.queryByRole("heading", { name: "Upload complete" }),
      ).not.toBeInTheDocument();
      await user.click(
        screen.getByRole("button", { name: "Add Dune.epub anyway" }),
      );
      await flush();
      expect(writes(request)).toEqual([
        [
          "POST",
          "/uploads/current/files/1/copy",
          { upload_id: 3, revision: 5, answer: "add" },
        ],
      ]);
    });

    it("doesn't count an audiobook still asked about as a copy in a Book question", async () => {
      const upload = {
        ...uploadOf(
          [
            book(1, {
              title: "Dune",
              match_book_id: 41,
              question: "in_library",
            }),
          ],
          [
            file(1, { name: "Dune.epub", upload_book_id: 1 }),
            {
              ...track(2, "01 Dune.mp3", "One"),
              copy_of_file_id: 9,
              copy_of_book_id: 41,
              asking_copy: true,
            },
            track(3, "02 Dune.mp3", "Two"),
            track(4, "03 Dune.mp3", "Three"),
          ],
        ),
        audiobooks: [audiobook({ file_ids: [2, 3, 4] })],
        library_books: [dune],
        questions_left: 2,
      };
      renderPage({ upload });
      await flush();
      const question = screen
        .getByText(/to that book\?/)
        .closest("li") as HTMLElement;
      expect(question).toHaveTextContent(/Add this file to that book\?/);
      expect(within(question).queryByText("MP3")).toBeNull();
    });

    it("isn't complete while a copy left out can still be added", async () => {
      const upload = {
        ...uploadOf(
          [book(1, { title: "Dune", asking: false, left_out: true })],
          [
            file(1, {
              name: "Dune.epub",
              upload_book_id: 1,
              copy_of_file_id: 9,
              copy_of_book_id: 41,
              copy_answer: "leave_out",
            }),
          ],
        ),
        pending: false,
        library_books: [dune],
      };
      renderPage({ upload });
      await flush();

      expect(
        screen.queryByRole("heading", { name: "Upload complete" }),
      ).not.toBeInTheDocument();
      expect(
        screen.getByRole("button", {
          name: "1 copy left out, which you can still add",
        }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "Add Dune.epub anyway" }),
      ).toBeInTheDocument();
    });
  });
});

describe("UploadPage metadata", () => {
  beforeEach(() => {
    vi.stubGlobal("__APP_VERSION__", "test");
    setAuth({ permissions: ["books:read", "books:write", "uploads:write"] });
  });

  afterEach(() => {
    toast.dismiss();
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  const identifying: UploadOptionsResponse = {
    ...options,
    destinations: options.destinations.map((d) => ({ ...d, identifies: true })),
  };

  const metadataOf = (
    fileId: number,
    bookId: number,
    state: UploadMetadataResponse["state"],
    overrides: Partial<UploadMetadataResponse> = {},
  ): UploadMetadataResponse => ({
    id: fileId,
    upload_book_id: bookId,
    book_id: 40 + bookId,
    file_id: fileId,
    position: 0,
    mode: "identify",
    state,
    sets_book: true,
    plugin_scope: null,
    plugin_id: null,
    plugin_name: null,
    confidence: null,
    error: null,
    ...overrides,
  });

  it("says a Book is mixed when one of its files is set otherwise", async () => {
    const upload = uploadOf(
      [book(1, { metadata: "automatic" })],
      [
        file(1, { upload_book_id: 1 }),
        file(2, { upload_book_id: 1, name: "Dune.mobi", metadata: "identify" }),
      ],
    );
    renderPage({ upload, uploadOptions: identifying });
    await flush();

    expect(
      screen.getByRole("combobox", { name: "Metadata for Book 1" }),
    ).toHaveTextContent(/^Mixed$/);
    expect(
      screen.getByRole("combobox", { name: "Metadata for every book" }),
    ).toHaveTextContent(/^Mixed$/);
  });

  it("offers no metadata choice for Tracks joining an audiobook in the library", async () => {
    const tracks = [1, 2].map((id) =>
      file(id, {
        upload_book_id: 1,
        name: `0${id} Dune.mp3`,
        file_type: "mp3",
        upload_audiobook_id: 7,
      }),
    );
    const joining: UploadResponse["audiobooks"][number] = {
      id: 7,
      pinned: false,
      order_confirmed: true,
      answer: "tracks",
      join_file_id: 90,
      upload_book_id: 1,
      file_ids: [1, 2],
      file_type: "mp3",
      asks_order: false,
      asking_order: false,
      arriving: false,
      join: {
        id: 90,
        book_id: 41,
        file_type: "mp3",
        narrators: [],
        tracks: [],
      },
      asking_join: false,
      joins: true,
      join_order: [],
      join_paths: ["CD2/01 Dune.mp3", "CD2/02 Dune.mp3"],
      joined: null,
    };
    const upload = {
      ...uploadOf([book(1, { title: "Dune", target_book_id: 41 })], tracks),
      audiobooks: [joining],
    };
    const { user } = renderPage({ upload, uploadOptions: identifying });
    await flush();

    expect(
      screen.queryByRole("combobox", { name: "Metadata for Dune" }),
    ).toBeNull();
    await user.click(screen.getByRole("button", { name: "Files of Dune" }));
    expect(
      screen.queryByRole("combobox", { name: /^Metadata for the audiobook/ }),
    ).toBeNull();
    expect(screen.getAllByText("Keeps the file's metadata")).toHaveLength(2);
    // Nor for every book, when no other Book fills anything in.
    expect(
      screen.queryByRole("combobox", { name: "Metadata for every book" }),
    ).toBeNull();
  });

  it("offers no metadata choice for a Book of supplements alone", async () => {
    const upload = uploadOf(
      [book(1), book(2, { target_book_id: 41 })],
      [
        file(1, { upload_book_id: 1 }),
        file(2, {
          upload_book_id: 2,
          name: "Map.pdf",
          file_type: "pdf",
          supplement: true,
        }),
      ],
    );
    renderPage({ upload, uploadOptions: identifying });
    await flush();

    expect(
      screen.getByRole("combobox", { name: "Metadata for Book 1" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("combobox", { name: "Metadata for Book 2" }),
    ).toBeNull();
  });

  it("chooses Identify or Automatic for a Book, every Book, or one file", async () => {
    const upload = uploadOf(
      [book(1), book(2, { metadata: "automatic" })],
      [
        file(1, { upload_book_id: 1 }),
        file(2, { upload_book_id: 1, name: "Dune.mobi" }),
        file(3, { upload_book_id: 2 }),
      ],
    );
    const { request, user } = renderPage({
      upload,
      uploadOptions: identifying,
    });
    await flush();

    const all = screen.getByRole("combobox", {
      name: "Metadata for every book",
    });
    expect(all).toHaveTextContent("Mixed");
    await user.click(all);
    await user.click(screen.getByRole("option", { name: /^Automatic/ }));
    await flush();

    await user.click(
      screen.getByRole("combobox", { name: "Metadata for Book 1" }),
    );
    await user.click(screen.getByRole("option", { name: /^Automatic/ }));
    await flush();

    await user.click(screen.getByRole("button", { name: "Files of Book 1" }));
    await user.click(
      screen.getByRole("combobox", { name: "Metadata for Dune.mobi" }),
    );
    await user.click(screen.getByRole("option", { name: /^Automatic/ }));
    await flush();

    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/metadata",
        { upload_id: 3, revision: 5, metadata: "automatic" },
      ],
      [
        "POST",
        "/uploads/current/books/1/metadata",
        { upload_id: 3, revision: 5, metadata: "automatic" },
      ],
      [
        "POST",
        "/uploads/current/files/2/metadata",
        { upload_id: 3, revision: 5, metadata: "automatic" },
      ],
    ]);
  });

  it("offers no choice to a role that can't edit books, which gets Automatic", async () => {
    setAuth({ permissions: ["books:read", "uploads:write"] });
    renderPage({
      upload: uploadOf([book(1)], [file(1, { upload_book_id: 1 })]),
      uploadOptions: identifying,
    });
    await flush();

    expect(
      screen.queryByRole("combobox", { name: /^Metadata for/ }),
    ).toBeNull();
    expect(screen.getByText("Automatic")).toBeInTheDocument();
  });

  it("offers no choice for a library without metadata plugins, and links to edit the Book once added", async () => {
    renderPage({
      upload: uploadOf([book(1)], [file(1, { upload_book_id: 1 })]),
    });
    await flush();
    expect(
      screen.queryByRole("combobox", { name: /^Metadata for/ }),
    ).toBeNull();
    expect(screen.getByText("No metadata plugins")).toBeInTheDocument();
    cleanup();
    vi.restoreAllMocks();

    renderPage({
      upload: uploadOf(
        [book(1, { status: "added", book_id: 42 })],
        [file(1, { upload_book_id: 1, status: "added", file_id: 7 })],
      ),
    });
    await flush();
    expect(screen.getByRole("link", { name: "Edit the book" })).toHaveAttribute(
      "href",
      "/libraries/1/books/42",
    );
  });

  it("offers the metadata choices of the library a Book joins", async () => {
    const annex = {
      ...options.destinations[0],
      library_id: 2,
      library_name: "Annex",
      library_path_id: 21,
      path: "/annex",
    };
    const upload = {
      ...uploadOf(
        [book(1, { title: "Dune", target_book_id: 41, match_book_id: 41 })],
        [file(1, { upload_book_id: 1 })],
      ),
      library_books: [
        {
          id: 41,
          title: "Dune",
          authors: [],
          library_id: 2,
          library_name: "Annex",
          file_types: ["epub"],
        },
      ],
    };
    // Its own library has no plugins; the one it joins does.
    renderPage({
      upload,
      uploadOptions: {
        ...options,
        destinations: [...options.destinations, { ...annex, identifies: true }],
      },
    });
    await flush();
    expect(
      screen.getAllByRole("combobox", { name: /^Metadata for/ }).length,
    ).toBeGreaterThan(0);
    cleanup();

    // And the other way around.
    renderPage({
      upload,
      uploadOptions: {
        ...options,
        destinations: [{ ...options.destinations[0], identifies: true }, annex],
      },
    });
    await flush();
    expect(
      screen.queryByRole("combobox", { name: /^Metadata for/ }),
    ).toBeNull();
  });

  it("lists each Book's matches on the review step, and goes back to the files", async () => {
    const upload = {
      ...uploadOf([book(1)], [file(1, { upload_book_id: 1 })]),
      reviewing: true,
      needs_review: true,
    };
    const match: UploadMatchResponse = {
      id: 1,
      updated_at: "",
      upload_file_id: 1,
      library_id: 1,
      sets_book: true,
      joins: false,
      status: "searching",
      error: null,
      reviewed: false,
      skipped: false,
      upload_book_id: 1,
      preview_file_id: -1,
      search: { query: "Book 1" },
      results: null,
      picked: null,
      draft: null,
    };
    const { request, user } = renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? [match]
          : path === "/uploads/current/books/1/preview"
            ? { id: 0, title: "Book 1", files: [] }
            : undefined,
    });
    await flush();

    expect(
      screen.getByRole("heading", { name: "Review the metadata" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Searching for 1 file")).toBeInTheDocument();
    // Adding waits for the searches, so no match is missed.
    expect(screen.getByRole("button", { name: "Add 1 book" })).toBeDisabled();
    expect(
      screen.getByRole("img", { name: "Sets the book's details" }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Back/ }));
    await flush();
    expect(writes(request)).toEqual([
      ["POST", "/uploads/current/arrange", { upload_id: 3, revision: 5 }],
    ]);
  });

  it("shows a question that comes back during the review, and returns to it once answered", async () => {
    // The Book Dune was to join was deleted while the user reviewed.
    const lost = {
      ...uploadOf(
        [
          book(1, {
            title: "Dune",
            match_book_id: 41,
            target_book_id: 41,
            answer: "existing",
            question: "in_library",
            asking: true,
            target_lost: true,
          }),
        ],
        [file(1, { upload_book_id: 1 })],
      ),
      library_books: [
        {
          id: 41,
          title: "Dune",
          authors: ["Frank Herbert"],
          library_id: 1,
          library_name: "Books",
          file_types: ["epub"],
        },
      ],
      reviewing: true,
      needs_review: true,
      questions_left: 1,
    };
    renderPage({
      upload: lost,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? []
          : path === "/uploads/current/books/1/preview"
            ? { id: 0, title: "Dune", files: [] }
            : undefined,
    });
    await flush();

    expect(
      screen.getByRole("heading", { name: "1 question for you" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Review the metadata" }),
    ).toBeNull();
    expect(
      screen.getByRole("button", { name: "1 question left" }),
    ).toBeInTheDocument();
  });

  it("says on the review a Book whose chosen Book is gone will be a new one", async () => {
    const upload = {
      ...uploadOf(
        [book(1, { answer: "existing", target_lost: true })],
        [file(1, { upload_book_id: 1 })],
      ),
      reviewing: true,
      needs_review: true,
    };
    renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? []
          : path === "/uploads/current/books/1/preview"
            ? { id: 0, title: "Book 1", files: [] }
            : undefined,
    });
    await flush();

    expect(
      screen.getByRole("heading", { name: "Review the metadata" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "You can no longer add to the book you chose, so these files will make a new book.",
      ),
    ).toBeInTheDocument();
  });

  it("asks for a review of each weak match only until it's reviewed", async () => {
    const upload = {
      ...uploadOf(
        [book(1), book(2)],
        [file(1, { upload_book_id: 1 }), file(2, { upload_book_id: 2 })],
      ),
      reviewing: true,
      needs_review: true,
    };
    const weak = (id: number, reviewed: boolean): UploadMatchResponse => ({
      id,
      updated_at: "",
      upload_file_id: id,
      library_id: 1,
      sets_book: true,
      joins: false,
      status: "found",
      error: null,
      reviewed,
      skipped: false,
      upload_book_id: id,
      preview_file_id: -id,
      search: { query: `Book ${id}` },
      results: {
        results: [
          {
            title: `Book ${id}`,
            plugin_scope: "local",
            plugin_id: "alpha",
            plugin_name: "Alpha",
            confidence: 0.6,
            confidence_threshold: 0.85,
          } as PluginSearchResult,
        ],
        total_plugins: 1,
      },
      picked: null,
      draft: null,
    });
    renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? [weak(1, true), weak(2, false)]
          : path.startsWith("/uploads/current/books/")
            ? { id: 0, title: "Book", files: [] }
            : undefined,
    });
    await flush();

    expect(screen.getByText("1 of 2 books reviewed")).toBeInTheDocument();
    expect(screen.getByText("1 weak match to review")).toBeInTheDocument();
    const reviewed = document.getElementById("upload-book-1")!;
    expect(reviewed).toHaveClass("border-green-600/50");
    expect(within(reviewed).getByText("Reviewed")).toBeInTheDocument();
    const weakBook = document.getElementById("upload-book-2")!;
    expect(weakBook).toHaveClass("border-amber-500/60");
    expect(within(weakBook).getByText("Weak match")).toBeInTheDocument();
  });

  // A Book of an EPUB whose match is accepted, and a PDF nothing was
  // found for.
  const epubAndPdf = () => {
    const found = {
      title: "Dune",
      plugin_scope: "local",
      plugin_id: "alpha",
      plugin_name: "Alpha",
      confidence: 0.95,
      confidence_threshold: 0.85,
    } as PluginSearchResult;
    const matchOf = (
      id: number,
      overrides: Partial<UploadMatchResponse>,
    ): UploadMatchResponse => ({
      id,
      updated_at: "",
      upload_file_id: id,
      library_id: 1,
      sets_book: false,
      joins: false,
      status: "found",
      error: null,
      reviewed: false,
      skipped: false,
      upload_book_id: 1,
      preview_file_id: -id,
      search: { query: "Dune" },
      results: { results: [], total_plugins: 1 },
      picked: null,
      draft: null,
      ...overrides,
    });
    return {
      found,
      upload: {
        ...uploadOf(
          [book(1, { title: "Dune" })],
          [
            file(1, { upload_book_id: 1, name: "Dune.epub" }),
            file(2, { upload_book_id: 1, name: "Dune.pdf", file_type: "pdf" }),
          ],
        ),
        reviewing: true,
        needs_review: true,
      },
      matches: [
        matchOf(1, {
          sets_book: true,
          reviewed: true,
          results: { results: [found], total_plugins: 1 },
        }),
        matchOf(2, {}),
      ],
      preview: {
        id: 0,
        title: "Dune",
        files: [
          { id: -1, file_type: "epub", filepath: "/books/Dune/Dune.epub" },
          { id: -2, file_type: "pdf", filepath: "/books/Dune/Dune.pdf" },
        ],
      },
    };
  };

  it("shows the cover of the file of a format added first, as the book gets", async () => {
    const { upload, matches } = epubAndPdf();
    renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? matches
          : path === "/uploads/current/books/1/preview"
            ? {
                id: 0,
                title: "Dune",
                // Listed in the order they're added.
                files: [
                  {
                    id: -1,
                    file_type: "epub",
                    filepath: "/books/Dune/Dune.epub",
                    cover_image_filename: "dune.jpg",
                  },
                  {
                    id: -2,
                    file_type: "epub",
                    filepath: "/books/Dune/Dune (Ace).epub",
                    cover_image_filename: "ace.jpg",
                  },
                ],
              }
            : undefined,
    });
    await flush();
    const card = screen.getByRole("article", { name: "Dune" });
    const cover = card.querySelector("img");
    expect(cover?.getAttribute("src")).toMatch(
      /^\/api\/uploads\/current\/files\/1\/cover/,
    );
  });

  it("says a card's files on Automatic are filled in beside its matches", async () => {
    const { upload, matches, preview } = epubAndPdf();
    upload.files[1] = { ...upload.files[1], metadata: "automatic" };
    renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? [matches[0]]
          : path === "/uploads/current/books/1/preview"
            ? preview
            : undefined,
    });
    await flush();
    const card = screen.getByRole("article", { name: "Dune" });
    expect(
      within(card).getByText("Files on Automatic are filled in when added"),
    ).toBeInTheDocument();
  });

  it("names a card as Add will, after the file that sets the book's details", async () => {
    const { upload, matches, preview } = epubAndPdf();
    // Named after the file that arrived first.
    upload.books[0] = { ...upload.books[0], title: "dune scan" };
    renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? matches
          : path === "/uploads/current/books/1/preview"
            ? {
                ...preview,
                authors: [{ person: { name: "Frank Herbert" } }],
              }
            : undefined,
    });
    await flush();
    const card = screen.getByRole("article", { name: "Dune" });
    expect(within(card).getByText(/^Frank Herbert/)).toBeInTheDocument();
  });

  it("shows each file's changes as the site shows them, its menu, and whether it's accepted", async () => {
    const { found, upload, matches, preview } = epubAndPdf();
    const changed = {
      ...found,
      title: "Dune Messiah",
      language: "en",
      identifiers: [{ type: "asin", value: "B00B7NPRY8" }],
    };
    matches[0] = {
      ...matches[0],
      results: { results: [changed], total_plugins: 1 },
    };
    const { user } = renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? matches
          : path === "/uploads/current/books/1/preview"
            ? preview
            : undefined,
    });
    await flush();

    await user.click(screen.getByRole("button", { name: "Compare each file" }));
    const epub = screen.getByRole("region", { name: "EPUB" });
    expect(within(epub).getByRole("img", { name: "Accepted" })).toBeVisible();
    expect(
      within(epub).getByRole("row", { name: "Title Dune Dune Messiah" }),
    ).toBeVisible();
    expect(
      within(epub).getByRole("row", { name: "Language None English (en)" }),
    ).toBeVisible();
    // As Identify's search shows them, a pill each.
    const ids = within(epub).getByRole("row", { name: /^Identifiers/ });
    expect(within(ids).getByText("ASIN: B00B7NPRY8")).toHaveAttribute(
      "data-slot",
      "badge",
    );
    expect(
      within(epub).getByRole("button", { name: "More for the EPUB" }),
    ).toBeVisible();
    const pdf = screen.getByRole("region", { name: "PDF" });
    expect(within(pdf).queryByRole("img", { name: "Accepted" })).toBeNull();
  });

  it("compares a PDF's cover page with the new one as pages, undimmed", async () => {
    const { found, upload, matches, preview } = epubAndPdf();
    matches[1] = {
      ...matches[1],
      reviewed: true,
      results: { results: [{ ...found, cover_page: 2 }], total_plugins: 1 },
    };
    const pdfPreview = {
      ...preview,
      files: [
        preview.files[0],
        {
          ...preview.files[1],
          cover_image_filename: "dune.pdf.cover.jpg",
          cover_page: 0,
          page_count: 10,
        },
      ],
    };
    const { user } = renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? matches
          : path === "/uploads/current/books/1/preview"
            ? pdfPreview
            : undefined,
    });
    await flush();

    await user.click(screen.getByRole("button", { name: "Compare each file" }));
    const pdf = screen.getByRole("region", { name: "PDF" });
    const now = within(pdf).getByRole("button", {
      name: "View the PDF's current cover larger",
    });
    // Drawn as it is, as Identify draws it.
    expect(now).not.toHaveClass("opacity-60");

    await user.click(now);
    const viewer = screen.getByRole("dialog", { name: /^Dune · PDF/ });
    await user.click(
      within(viewer).getByRole("button", { name: /Side by side/ }),
    );
    expect(within(viewer).getByAltText("PDF current cover")).toHaveAttribute(
      "src",
      expect.stringMatching(/\/files\/2\/pages\/0\?/),
    );
    expect(within(viewer).getByAltText("PDF new cover")).toHaveAttribute(
      "src",
      expect.stringMatching(/\/files\/2\/pages\/2\?/),
    );
  });

  it("compares a PDF's cover found beside it as the image it is", async () => {
    const { found, upload, matches, preview } = epubAndPdf();
    matches[1] = {
      ...matches[1],
      reviewed: true,
      results: { results: [{ ...found, cover_page: 2 }], total_plugins: 1 },
    };
    const pdfPreview = {
      ...preview,
      files: [
        preview.files[0],
        {
          ...preview.files[1],
          cover_image_filename: "Dune.pdf.cover.jpg",
          cover_source: "existing_cover",
          cover_page: 0,
          page_count: 10,
        },
      ],
    };
    const { user } = renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? matches
          : path === "/uploads/current/books/1/preview"
            ? pdfPreview
            : undefined,
    });
    await flush();

    await user.click(screen.getByRole("button", { name: "Compare each file" }));
    await user.click(
      within(screen.getByRole("region", { name: "PDF" })).getByRole("button", {
        name: "View the PDF's current cover larger",
      }),
    );
    const viewer = screen.getByRole("dialog", { name: /^Dune · PDF/ });
    expect(
      within(viewer).getByAltText("PDF current cover").getAttribute("src"),
    ).not.toMatch(/\/pages\//);
  });

  it("starts Review on the first file not accepted, found or not, and keeps its search", async () => {
    const { found, upload, matches, preview } = epubAndPdf();
    const { user } = renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? matches
          : path === "/uploads/current/books/1/preview"
            ? preview
            : undefined,
      post: (path) =>
        path === "/uploads/current/matches/2/search"
          ? {
              results: [{ ...found, title: "Dune Messiah" }],
              total_plugins: 1,
            }
          : undefined,
    });
    await flush();

    await user.click(screen.getByRole("button", { name: "Review Dune" }));
    await flush();
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/2 of 2/)).toBeInTheDocument();
    const query = within(dialog).getByRole("textbox", {
      name: "Search by title, author, or ISBN",
    });
    expect(query).toHaveValue("Dune");

    await user.clear(query);
    await user.type(query, "Dune Messiah");
    await user.click(within(dialog).getByRole("button", { name: "Search" }));
    await flush();
    await user.click(
      within(dialog).getByRole("button", { name: /Dune Messiah/ }),
    );
    await flush();
    expect(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Accept",
      }),
    ).toBeInTheDocument();

    // Back to the search, as the user left it.
    await user.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: "Back" }),
    );
    await flush();
    expect(
      within(screen.getByRole("dialog")).getByRole("textbox", {
        name: "Search by title, author, or ISBN",
      }),
    ).toHaveValue("Dune Messiah");
  });

  it("asks before going to another file while this one's changes aren't kept", async () => {
    const { upload, matches, preview } = epubAndPdf();
    const { user } = renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? matches
          : path === "/uploads/current/books/1/preview"
            ? preview
            : undefined,
    });
    await flush();

    await user.click(screen.getByRole("button", { name: "Compare each file" }));
    await user.click(
      within(screen.getByRole("region", { name: "EPUB" })).getByRole("button", {
        name: "Review this file",
      }),
    );
    await flush();
    const dialog = screen.getByRole("dialog");
    const name = within(dialog).getByRole("textbox", { name: "Name" });
    await user.clear(name);
    await user.type(name, "Dune (Ace)");
    const files = within(dialog).getByRole("group", { name: "Files" });
    await user.click(within(files).getByRole("button", { name: "PDF" }));
    const unsaved = screen.getByRole("dialog", { name: "Unsaved Changes" });
    await user.click(within(unsaved).getByRole("button", { name: "Stay" }));
    expect(within(dialog).getByRole("textbox", { name: "Name" })).toHaveValue(
      "Dune (Ace)",
    );

    await user.click(within(files).getByRole("button", { name: "PDF" }));
    await user.click(
      within(screen.getByRole("dialog", { name: "Unsaved Changes" })).getByRole(
        "button",
        { name: "Discard Changes" },
      ),
    );
    await flush();
    expect(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "PDF",
        pressed: true,
      }),
    ).toBeInTheDocument();
  });

  it("has another file set the book's details from its menu", async () => {
    const { upload, matches, preview } = epubAndPdf();
    const { request, user } = renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? matches
          : path === "/uploads/current/books/1/preview"
            ? preview
            : undefined,
    });
    await flush();

    await user.click(screen.getByRole("button", { name: "More for the PDF" }));
    await user.click(
      screen.getByRole("menuitem", { name: "Use for the book's details" }),
    );
    await flush();
    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/books/1/details-file",
        { upload_id: 3, revision: 5, file_id: 2 },
      ],
    ]);

    // The file that sets them already does.
    await user.click(screen.getByRole("button", { name: "More for the EPUB" }));
    expect(
      screen.queryByRole("menuitem", { name: "Use for the book's details" }),
    ).toBeNull();
  });

  it("lists a Book's files as the review does, the one that sets its details first", async () => {
    const upload = uploadOf(
      [book(1, { title: "Dune", details_order: [2, 1] })],
      [
        file(1, { upload_book_id: 1, name: "Dune.pdf", file_type: "pdf" }),
        file(2, { upload_book_id: 1, name: "Dune.epub" }),
      ],
    );
    const { user } = renderPage({ upload });
    await flush();

    await user.click(screen.getByRole("button", { name: "Files of Dune" }));
    const names = screen
      .getAllByText(/^Dune\.(pdf|epub)$/)
      .map((el) => el.textContent);
    expect(names).toEqual(["Dune.epub", "Dune.pdf"]);
  });

  it("says every file's metadata is kept once the matches are skipped", async () => {
    const upload = {
      ...uploadOf([book(1)], [file(1, { upload_book_id: 1 })]),
      reviewing: true,
      needs_review: true,
      matches_skipped: true,
    };
    const match: UploadMatchResponse = {
      id: 1,
      updated_at: "",
      upload_file_id: 1,
      library_id: 1,
      sets_book: true,
      joins: false,
      status: "found",
      error: null,
      reviewed: false,
      skipped: false,
      upload_book_id: 1,
      preview_file_id: -1,
      search: { query: "Book 1" },
      results: { results: [], total_plugins: 1 },
      picked: null,
      draft: null,
    };
    const { request, user } = renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? [match]
          : path === "/uploads/current/books/1/preview"
            ? { id: 0, title: "Book 1", files: [] }
            : undefined,
    });
    await flush();

    expect(
      screen.getByText("Keeping every file's metadata"),
    ).toBeInTheDocument();
    expect(screen.queryByText("Applied as each book is added")).toBeNull();
    // Said once, by the row, not again by its file.
    expect(screen.getAllByText("Keeps the file's metadata")).toHaveLength(1);
    expect(screen.getByText("Not identified")).toBeInTheDocument();
    expect(
      screen.queryByRole("img", { name: "Sets the book's details" }),
    ).toBeNull();

    await user.click(
      screen.getAllByRole("button", { name: "Use the matches" })[0],
    );
    await flush();
    expect(writes(request)).toEqual([
      [
        "POST",
        "/uploads/current/matches/skip",
        { upload_id: 3, revision: 5, skipped: false },
      ],
    ]);
  });

  it("says only the skipped files keep their metadata when others are on Automatic", async () => {
    const upload = {
      ...uploadOf(
        [book(1)],
        [
          file(1, { upload_book_id: 1 }),
          file(2, {
            upload_book_id: 1,
            name: "Dune.pdf",
            file_type: "pdf",
            metadata: "automatic",
          }),
        ],
      ),
      reviewing: true,
      needs_review: true,
      matches_skipped: true,
    };
    const match: UploadMatchResponse = {
      id: 1,
      updated_at: "",
      upload_file_id: 1,
      library_id: 1,
      sets_book: true,
      joins: false,
      status: "found",
      error: null,
      reviewed: false,
      skipped: false,
      upload_book_id: 1,
      preview_file_id: -1,
      search: { query: "Book 1" },
      results: { results: [], total_plugins: 1 },
      picked: null,
      draft: null,
    };
    renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? [match]
          : path === "/uploads/current/books/1/preview"
            ? { id: 0, title: "Book 1", files: [] }
            : undefined,
    });
    await flush();

    expect(screen.getByText("No matches to apply")).toBeInTheDocument();
    expect(screen.queryByText("Keeping every file's metadata")).toBeNull();
    expect(screen.getByText("Keeps the file's metadata")).toBeInTheDocument();
    expect(screen.queryByText("Keeps the files' metadata")).toBeNull();
    expect(
      screen.getByText("Files on Automatic are filled in when added"),
    ).toBeInTheDocument();
  });

  it("says a plugin failed, not that nothing was found", async () => {
    const upload = {
      ...uploadOf([book(1)], [file(1, { upload_book_id: 1 })]),
      reviewing: true,
      needs_review: true,
    };
    const match: UploadMatchResponse = {
      id: 1,
      updated_at: "",
      upload_file_id: 1,
      library_id: 1,
      sets_book: true,
      joins: false,
      status: "found",
      error: null,
      reviewed: false,
      skipped: false,
      upload_book_id: 1,
      preview_file_id: -1,
      search: { query: "Book 1" },
      results: {
        results: [],
        total_plugins: 1,
        errors: [
          {
            plugin_scope: "local",
            plugin_id: "down",
            plugin_name: "Plugin down",
            message: "the service is down",
          },
        ],
      },
      picked: null,
      draft: null,
    };
    renderPage({
      upload,
      uploadOptions: identifying,
      get: (path) =>
        path === "/uploads/current/matches"
          ? [match]
          : path === "/uploads/current/books/1/preview"
            ? { id: 0, title: "Book 1", files: [] }
            : undefined,
    });
    await flush();

    expect(screen.getByText("Plugin down failed")).toBeInTheDocument();
    expect(
      screen.getByText("The search failed. Try again."),
    ).toBeInTheDocument();
    expect(screen.queryByText("No match")).toBeNull();
  });

  it("says what came of each file once added", async () => {
    const upload = {
      ...uploadOf(
        [book(1, { status: "added", book_id: 41 })],
        [
          file(1, { upload_book_id: 1, status: "added", file_id: 7 }),
          file(2, {
            upload_book_id: 1,
            status: "added",
            file_id: 8,
            name: "Dune.mobi",
          }),
          file(3, {
            upload_book_id: 1,
            status: "added",
            file_id: 9,
            name: "Dune.cbz",
          }),
        ],
      ),
      outcomes: [
        metadataOf(7, 1, "accepted"),
        metadataOf(8, 1, "filled", {
          mode: "automatic",
          plugin_name: "Alpha",
        }),
        metadataOf(9, 1, "no_match", { mode: "automatic" }),
      ],
    };
    const { user } = renderPage({ upload, uploadOptions: identifying });
    await flush();

    expect(
      screen.getByText(
        "1 identified, 1 filled in automatically, 1 with no match found",
      ),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Files of Book 1" }));
    expect(screen.getByText("Identified")).toBeInTheDocument();
    expect(screen.getByText("Filled in automatically")).toBeInTheDocument();
    expect(screen.getByText("No match found")).toBeInTheDocument();
  });

  it("says what of an applied match couldn't be applied", async () => {
    const upload = {
      ...uploadOf(
        [book(1, { status: "added", book_id: 41 })],
        [file(1, { upload_book_id: 1, status: "added", file_id: 7 })],
      ),
      outcomes: [
        metadataOf(7, 1, "accepted", {
          error: "Cover was not applied: the cover could not be downloaded.",
        }),
      ],
    };
    const { user } = renderPage({ upload, uploadOptions: identifying });
    await flush();

    await user.click(screen.getByRole("button", { name: "Files of Book 1" }));
    expect(
      screen.getByText(
        "Cover was not applied: the cover could not be downloaded.",
      ),
    ).toBeInTheDocument();
  });
});
