import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes, useParams } from "react-router-dom";
import { toast, Toaster } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { QueryKey as UploadsQueryKey } from "@/hooks/queries/uploads";
import { API, ShishoAPIError } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type {
  UploadBook,
  UploadFileResponse,
  UploadOptionsResponse,
  UploadResponse,
} from "@/types";

import UploadPage from "./UploadPage";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

vi.mock("@/components/library/TopNav", () => ({ default: () => null }));

const options: UploadOptionsResponse = {
  disabled_reason: null,
  destinations: [
    {
      library_id: 1,
      library_name: "Books",
      library_path_id: 11,
      path: "/books",
      organizes_files: true,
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
  ...overrides,
});

const book = (id: number, overrides: Partial<UploadBook> = {}): UploadBook => ({
  id,
  title: `Book ${id}`,
  authors: ["Ann Author"],
  status: "review",
  library_id: 1,
  library_path_id: 11,
  error: null,
  book_id: null,
  ...overrides,
});

const uploadOf = (
  books: UploadBook[],
  files: UploadFileResponse[],
): UploadResponse => ({
  id: 3,
  created_at: "",
  updated_at: "",
  revision: 5,
  finished_at: null,
  library_id: 1,
  library_path_id: 11,
  books,
  files,
});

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
}: {
  upload: UploadResponse | null;
  uploadOptions?: UploadOptionsResponse;
  state?: unknown;
  search?: string;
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
        file(5, { name: "talk.m4b", status: "problem", problem: "audio" }),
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
      within(problems).getByText("Audiobooks can't be uploaded yet."),
    ).toBeInTheDocument();
    expect(
      within(problems).getByText("Shisho can't open .lit files."),
    ).toBeInTheDocument();

    // Books are added while the big file still arrives.
    await user.click(screen.getByRole("button", { name: "Add 2 books" }));
    await flush();
    expect(writes(request)).toEqual([
      ["POST", "/uploads/current/add", { upload_id: 3, revision: 5 }],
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

    await user.click(
      screen.getByRole("button", { name: "Remove Book 1 from the upload" }),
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
