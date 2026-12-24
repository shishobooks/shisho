import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast, Toaster } from "sonner";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AuthProvider } from "@/components/contexts/Auth";
import { mockCoverDimensions } from "@/testing/coverDimensions";
import type {
  LinkReadThroughPreviewResponse,
  ReadingHistoryEntry,
  ReadThrough,
  ReadThroughSuggestion,
} from "@/types";

import { ChangeBookDialog } from "./ChangeBookDialog";

afterEach(() => {
  toast.dismiss();
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const readThrough = (
  id: number,
  overrides: Partial<ReadThrough> = {},
): ReadThrough => ({
  id,
  created_at: "2026-03-01T00:00:00Z",
  updated_at: "2026-03-01T00:00:00Z",
  book_id: null,
  book_title: "Gone",
  book_authors: ["Someone"],
  book_identifiers: null,
  rating_units: null,
  begin_day: "2026-03-01",
  end_day: "2026-03-09",
  outcome: "finished",
  paused: false,
  ...overrides,
});

const unlinked: ReadingHistoryEntry = {
  read_through: readThrough(5),
  title: "Gone",
  authors: ["Someone"],
  unlinked: true,
  book: null,
  can_reread: false,
  session_count: 0,
  pace: null,
  rating_units: null,
  suggestions: [],
};

const linked: ReadingHistoryEntry = {
  ...unlinked,
  read_through: readThrough(5, { book_id: 3, book_title: null }),
  unlinked: false,
  book: { id: 3, library_id: 1, cover_cache_key: "3-1" },
};

const noPrompts: LinkReadThroughPreviewResponse = {
  needs_reference_choice: false,
  can_keep_sessions_only: false,
  combines_with: null,
  days_conflict: false,
  book_days: null,
  read_through_days: null,
};

const book = (id: number, title: string, libraryId = 1) => ({
  id,
  library_id: libraryId,
  title,
  authors: [],
  files: [],
});

interface Posted {
  url: string;
  body: Record<string, unknown>;
}

const renderDialog = ({
  entry = unlinked,
  suggestion,
  preview = () => noPrompts,
  changed = readThrough(5, { book_id: 9 }),
  refuse,
  books = [book(3, "Current"), book(9, "Dune"), book(10, "Emma")],
  libraries = [{ id: 1, name: "Books" }],
}: {
  entry?: ReadingHistoryEntry;
  suggestion?: ReadThroughSuggestion;
  preview?: (query: URLSearchParams) => LinkReadThroughPreviewResponse;
  changed?: ReadThrough;
  refuse?: () => Response | null;
  books?: ReturnType<typeof book>[];
  libraries?: { id: number; name: string }[];
} = {}) => {
  mockCoverDimensions();
  vi.stubGlobal("__APP_VERSION__", "test");
  const posted: Posted[] = [];
  const previews: Record<string, string>[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = new URL(String(input), "http://x");
    const path = url.pathname;
    if (path === "/api/auth/status")
      return Response.json({ needs_setup: false, demo_mode: false });
    if (path === "/api/auth/me")
      return Response.json({
        id: 1,
        username: "reader",
        permissions: ["books:read"],
        role_name: "viewer",
      });
    if (path === "/api/books")
      return Response.json({ items: books, total: books.length });
    if (path === "/api/user/libraries") return Response.json(libraries);
    if (path === "/api/reading/read-throughs/5/book-preview") {
      previews.push(Object.fromEntries(url.searchParams));
      return Response.json(preview(url.searchParams));
    }
    if (path === "/api/reading/read-throughs/5/book" && init?.method) {
      posted.push({ url: path, body: JSON.parse(String(init.body)) });
      const refused = refuse?.();
      if (refused) return refused;
      return Response.json({ read_through: changed, reading: null });
    }
    return Response.json({});
  });
  const onOpenChange = vi.fn();
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <AuthProvider>
        <ChangeBookDialog
          entry={entry}
          onOpenChange={onOpenChange}
          open
          suggestion={suggestion}
        />
        <Toaster />
      </AuthProvider>
    </QueryClientProvider>,
  );
  return {
    onOpenChange,
    posted,
    previews,
    user: userEvent.setup({ advanceTimers: vi.advanceTimersByTime }),
  };
};

const linkButton = () => screen.getByRole("button", { name: "Link" });

describe("ChangeBookDialog", () => {
  it("links an unlinked Read-through to the chosen book", async () => {
    const { user, posted, previews, onOpenChange } = renderDialog();

    await user.click(await screen.findByRole("radio", { name: /Dune/ }));
    await waitFor(() => expect(linkButton()).toBeEnabled());
    expect(previews[0]).toMatchObject({ book_id: "9" });
    expect(previews[0].today).toMatch(/^\d{4}-\d{2}-\d{2}$/);

    await user.click(linkButton());

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0].body).toMatchObject({ book_id: 9 });
    expect(posted[0].body).not.toHaveProperty("keep_days");
    expect(posted[0].body).not.toHaveProperty("reference");
    expect(await screen.findByText("Read-through linked")).toBeVisible();
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    // The Read-through is on the book now, so there's nothing to preview.
    expect(previews).toHaveLength(1);
  });

  it("opens from a suggestion with its book chosen, and links it", async () => {
    const { user, posted, previews } = renderDialog({
      suggestion: {
        book: { id: 9, library_id: 1, cover_cache_key: "9-1" },
        title: "Dune",
        subtitle: null,
        authors: ["Frank Herbert"],
        library_name: "Books",
      },
    });

    const suggested = await screen.findByRole("radio", {
      name: "Suggested: Dune, by Frank Herbert",
    });
    expect(suggested).toBeChecked();
    // The suggested book is listed once, first, not again in the list.
    expect(screen.getAllByRole("radio", { name: /Dune/ })).toHaveLength(1);
    await waitFor(() => expect(linkButton()).toBeEnabled());
    expect(previews[0]).toMatchObject({ book_id: "9" });

    await user.click(linkButton());

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0].body).toMatchObject({ book_id: 9 });
    expect(await screen.findByText("Read-through linked")).toBeVisible();
  });

  it("asks before Cancel drops another book chosen over the suggestion", async () => {
    const suggestion = {
      book: { id: 9, library_id: 1, cover_cache_key: "9-1" },
      title: "Dune",
      subtitle: null,
      authors: [],
      library_name: "Books",
    };
    const { user, onOpenChange } = renderDialog({ suggestion });

    await screen.findByRole("radio", { name: "Suggested: Dune" });
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    // The suggestion alone is no change, so Cancel just closes.
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(screen.queryByText("Unsaved Changes")).not.toBeInTheDocument();

    onOpenChange.mockClear();
    await user.click(await screen.findByRole("radio", { name: /Emma/ }));
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(await screen.findByText("Unsaved Changes")).toBeVisible();
    expect(onOpenChange).not.toHaveBeenCalled();
  });

  it("asks for a Reference choice when linking a suggestion needs one", async () => {
    const { user, posted } = renderDialog({
      entry: {
        ...unlinked,
        read_through: readThrough(5, {
          outcome: "underway",
          end_day: undefined,
        }),
      },
      suggestion: {
        book: { id: 9, library_id: 1, cover_cache_key: "9-1" },
        title: "Dune",
        subtitle: null,
        authors: [],
        library_name: "Books",
      },
      // The server keeps asking, whatever was chosen so far.
      preview: () => ({ ...noPrompts, needs_reference_choice: true }),
    });

    await screen.findByRole("radio", { name: "Suggested: Dune" });
    expect(linkButton()).toBeDisabled();
    await user.click(
      await screen.findByRole("radio", { name: /Mark it finished/ }),
    );
    await waitFor(() => expect(linkButton()).toBeEnabled());
    await user.click(linkButton());

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0].body).toMatchObject({ book_id: 9, reference: "finish" });
  });

  it("offers no unlink option for an unlinked Read-through", async () => {
    renderDialog();

    await screen.findByRole("radio", { name: /Dune/ });
    expect(screen.queryByRole("radio", { name: /Unlinked/ })).toBeNull();
  });

  it("unlinks a linked Read-through and leaves its own book out of the list", async () => {
    const { user, posted, previews } = renderDialog({
      entry: linked,
      changed: readThrough(5),
    });

    await screen.findByRole("radio", { name: /Dune/ });
    expect(screen.queryByRole("radio", { name: /Current/ })).toBeNull();

    await user.click(screen.getByRole("radio", { name: /Unlinked/ }));
    await user.click(screen.getByRole("button", { name: "Unlink" }));

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0].body).toMatchObject({ book_id: null });
    expect(previews).toHaveLength(0);
    expect(await screen.findByText("Read-through unlinked")).toBeVisible();
  });

  it("asks whose dates to keep when the book's Read-through has other dates", async () => {
    const { user, posted } = renderDialog({
      preview: () => ({
        ...noPrompts,
        combines_with: readThrough(8, {
          book_id: 9,
          begin_day: "2026-03-03",
          end_day: "2026-03-09",
        }),
        days_conflict: true,
        book_days: { begin_day: "2026-03-03", end_day: "2026-03-09" },
        read_through_days: { begin_day: "2026-03-01", end_day: "2026-03-09" },
      }),
      changed: readThrough(8, { book_id: 9 }),
    });

    await user.click(await screen.findByRole("radio", { name: /Dune/ }));
    const keepBook = await screen.findByRole("radio", {
      name: /Keep the book's dates/,
    });
    expect(keepBook).toBeChecked();
    await user.click(
      screen.getByRole("radio", { name: /Use this Read-through's dates/ }),
    );
    await user.click(linkButton());

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0].body).toMatchObject({
      book_id: 9,
      keep_days: "read_through",
    });
    expect(
      await screen.findByText("Combined with the book's Read-through"),
    ).toBeVisible();
  });

  it("says the Read-throughs combine when their dates agree", async () => {
    const { user } = renderDialog({
      preview: () => ({
        ...noPrompts,
        combines_with: readThrough(8, { book_id: 9, begin_day: undefined }),
      }),
    });

    await user.click(await screen.findByRole("radio", { name: /Dune/ }));

    expect(
      await screen.findByText(/They'll be combined into one/),
    ).toBeVisible();
    expect(
      screen.queryByRole("radio", { name: /Keep the book's dates/ }),
    ).toBeNull();
  });

  it("needs a choice before linking one underway to a Reference book", async () => {
    const { user, posted, previews } = renderDialog({
      entry: {
        ...unlinked,
        read_through: readThrough(5, {
          outcome: "underway",
          end_day: undefined,
        }),
      },
      preview: (query) =>
        // The server keeps asking, whatever was chosen so far.
        ({
          ...noPrompts,
          needs_reference_choice: true,
          can_keep_sessions_only: query.get("book_id") === "0",
        }),
    });

    await user.click(await screen.findByRole("radio", { name: /Dune/ }));
    await screen.findByRole("radio", { name: /Mark it finished/ });
    expect(
      screen.getByRole("radio", { name: /Mark it Did Not Finish/ }),
    ).toBeVisible();
    expect(
      screen.getByRole("radio", { name: /Remove Reference/ }),
    ).toBeVisible();
    expect(
      screen.queryByRole("radio", { name: /Keep only its reading sessions/ }),
    ).toBeNull();
    expect(linkButton()).toBeDisabled();

    await user.click(screen.getByRole("radio", { name: /Remove Reference/ }));
    await waitFor(() => expect(linkButton()).toBeEnabled());
    expect(previews[previews.length - 1]).toMatchObject({
      reference: "remove_reference",
    });
    await user.click(linkButton());

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0].body).toMatchObject({
      book_id: 9,
      reference: "remove_reference",
    });
  });

  it("offers keeping only the sessions when the Read-through has some", async () => {
    const { user } = renderDialog({
      preview: () => ({
        ...noPrompts,
        needs_reference_choice: true,
        can_keep_sessions_only: true,
      }),
    });

    await user.click(await screen.findByRole("radio", { name: /Dune/ }));

    expect(
      await screen.findByRole("radio", {
        name: /Keep only its reading sessions/,
      }),
    ).toBeVisible();
  });

  it("says the Read-through went when only its sessions are kept", async () => {
    const { user, posted } = renderDialog({
      preview: () => ({
        ...noPrompts,
        needs_reference_choice: true,
        can_keep_sessions_only: true,
      }),
    });

    await user.click(await screen.findByRole("radio", { name: /Dune/ }));
    await user.click(
      await screen.findByRole("radio", {
        name: /Keep only its reading sessions/,
      }),
    );
    await waitFor(() => expect(linkButton()).toBeEnabled());
    await user.click(linkButton());

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0].body).toMatchObject({ reference: "sessions_only" });
    expect(
      await screen.findByText(
        "Read-through deleted, and its reading sessions kept",
      ),
    ).toBeVisible();
  });

  it("asks again when the book changed since it was checked", async () => {
    let conflict = false;
    const { user, posted, previews } = renderDialog({
      preview: () =>
        conflict
          ? {
              ...noPrompts,
              combines_with: readThrough(8, { book_id: 9 }),
              days_conflict: true,
              book_days: { begin_day: "2026-03-03", end_day: "2026-03-09" },
              read_through_days: {
                begin_day: "2026-03-01",
                end_day: "2026-03-09",
              },
            }
          : noPrompts,
      refuse: () => {
        if (posted.length > 1) return null;
        conflict = true;
        return Response.json(
          {
            error: {
              code: "invalid_state",
              message:
                "This book has a Read-through with different dates. Choose which dates to keep.",
            },
          },
          { status: 422 },
        );
      },
    });

    await user.click(await screen.findByRole("radio", { name: /Dune/ }));
    await waitFor(() => expect(linkButton()).toBeEnabled());
    await user.click(linkButton());

    expect(await screen.findByText(/Choose which dates to keep/)).toBeVisible();
    expect(
      await screen.findByRole("radio", { name: /Keep the book's dates/ }),
    ).toBeChecked();
    expect(previews.length).toBeGreaterThan(1);
    await user.click(linkButton());

    await waitFor(() => expect(posted).toHaveLength(2));
    expect(posted[1].body).toMatchObject({ keep_days: "book" });
  });

  it("drops a choice the book stops offering", async () => {
    let sessions = true;
    const { user, posted } = renderDialog({
      preview: () => ({
        ...noPrompts,
        needs_reference_choice: true,
        can_keep_sessions_only: sessions,
      }),
      refuse: () => {
        sessions = false;
        return Response.json(
          {
            error: {
              code: "invalid_state",
              message: "This Read-through has no reading sessions to keep.",
            },
          },
          { status: 422 },
        );
      },
    });

    await user.click(await screen.findByRole("radio", { name: /Dune/ }));
    await user.click(
      await screen.findByRole("radio", {
        name: /Keep only its reading sessions/,
      }),
    );
    await waitFor(() => expect(linkButton()).toBeEnabled());
    await user.click(linkButton());

    expect(
      await screen.findByText(/no reading sessions to keep/),
    ).toBeVisible();
    await waitFor(() =>
      expect(
        screen.queryByRole("radio", { name: /Keep only its reading sessions/ }),
      ).toBeNull(),
    );
    expect(linkButton()).toBeDisabled();
    expect(posted).toHaveLength(1);
  });

  it("names each book's library when the user reaches several", async () => {
    renderDialog({
      books: [book(9, "Dune", 1), book(11, "Dune", 2)],
      libraries: [
        { id: 1, name: "Ebooks" },
        { id: 2, name: "Audiobooks" },
      ],
    });

    expect(
      await screen.findByRole("radio", { name: /Dune.*Ebooks/ }),
    ).toBeVisible();
    expect(
      await screen.findByRole("radio", { name: /Dune.*Audiobooks/ }),
    ).toBeVisible();
  });

  it("leaves out the library when the user reaches only one", async () => {
    renderDialog({ libraries: [{ id: 1, name: "Ebooks" }] });

    await screen.findByRole("radio", { name: /Dune/ });
    expect(screen.queryByText("Ebooks")).toBeNull();
  });

  it("calls it a move for a Read-through already on a book", async () => {
    const { user } = renderDialog({ entry: linked });

    await user.click(await screen.findByRole("radio", { name: /Dune/ }));

    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Move" })).toBeEnabled(),
    );
    expect(screen.queryByRole("button", { name: "Link" })).toBeNull();
  });
});
