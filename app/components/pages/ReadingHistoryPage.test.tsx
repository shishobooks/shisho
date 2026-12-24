import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { toast, Toaster } from "sonner";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AuthProvider } from "@/components/contexts/Auth";
import { MobileNavProvider } from "@/contexts/MobileNav";
import { mockCoverDimensions } from "@/testing/coverDimensions";
import type { HistoryImport, ReadingHistoryEntry, ReadThrough } from "@/types";

import ReadingHistoryPage from "./ReadingHistoryPage";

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
  book_id: id,
  book_title: null,
  book_authors: null,
  book_identifiers: null,
  rating_units: null,
  begin_day: "2026-03-01",
  end_day: "2026-03-09",
  outcome: "finished",
  paused: false,
  ...overrides,
});

const attached: ReadingHistoryEntry = {
  read_through: readThrough(1),
  title: "Dune",
  authors: ["Frank Herbert"],
  unlinked: false,
  book: { id: 1, library_id: 7, cover_cache_key: "1-1" },
  can_reread: true,
  session_count: 2,
  pace: {
    words_per_minute: 250,
    comic_pages_per_hour: null,
    pdf_pages_per_hour: null,
    listening_speed: 1.35,
  },
  rating_units: 18,
  suggestions: [],
};

const unlinkedUnderway: ReadingHistoryEntry = {
  read_through: readThrough(2, {
    book_id: null,
    book_title: "Gone",
    book_authors: ["Ann Author"],
    rating_units: 14,
    end_day: undefined,
    outcome: "underway",
  }),
  title: "Gone",
  authors: ["Ann Author"],
  unlinked: true,
  book: null,
  can_reread: false,
  session_count: 0,
  pace: null,
  rating_units: 14,
  suggestions: [],
};

const unreachable: ReadingHistoryEntry = {
  read_through: readThrough(3, { outcome: "abandoned" }),
  title: "Elsewhere",
  authors: [],
  unlinked: false,
  book: null,
  can_reread: false,
  session_count: 0,
  pace: null,
  rating_units: null,
  suggestions: [],
};

const withSuggestion: ReadingHistoryEntry = {
  ...unlinkedUnderway,
  read_through: readThrough(4, {
    book_id: null,
    book_title: "Dune [Illustrated]",
    book_authors: ["Frank Herbert"],
  }),
  title: "Dune [Illustrated]",
  authors: ["Frank Herbert"],
  suggestions: [
    {
      book: { id: 9, library_id: 3, cover_cache_key: "9-1" },
      title: "Dune",
      subtitle: null,
      authors: ["Frank Herbert"],
      library_name: "Novels",
    },
  ],
};

const LocationDisplay = () => (
  <output data-testid="location">{useLocation().search}</output>
);

const renderPage = ({
  entries = [attached, unlinkedUnderway, unreachable],
  initialEntry = "/reading-history",
  demoMode = false,
  imports = [],
}: {
  entries?: ReadingHistoryEntry[];
  initialEntry?: string;
  demoMode?: boolean;
  imports?: HistoryImport[];
} = {}) => {
  mockCoverDimensions();
  vi.stubGlobal("__APP_VERSION__", "test");
  vi.stubGlobal(
    "matchMedia",
    vi.fn(() => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  );
  const fetchMock = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (input, init) => {
      const path = String(input).split("?")[0];
      if (path === "/api/auth/status")
        return Response.json({ needs_setup: false, demo_mode: demoMode });
      if (path === "/api/auth/me")
        return Response.json({
          id: 1,
          username: "reader",
          permissions: ["books:read"],
          role_name: "viewer",
        });
      if (path === "/api/user/libraries") return Response.json([]);
      if (path === "/api/reading/imports") return Response.json(imports);
      if (path === "/api/reading/history")
        return Response.json({
          items: entries,
          total: entries.length,
          years: [2026, 2024],
        });
      if (path === "/api/reading/read-throughs/1/sessions")
        return Response.json({
          time_zone: "America/Chicago",
          items: [
            {
              id: 11,
              started_at: "2026-03-02T01:30:00Z",
              ended_at: "2026-03-02T02:30:00Z",
              seconds: 3600,
              start_percentage: 0,
              end_percentage: 0.2,
              kind: "reading",
              source: "web_reader",
              measured: true,
              device_id: null,
              device_name: null,
              pace: null,
            },
            {
              id: 12,
              started_at: "2026-03-05T14:00:00Z",
              ended_at: "2026-03-05T14:45:00Z",
              seconds: 1800,
              start_percentage: 0.2,
              end_percentage: 0.3,
              kind: "reading",
              source: "kobo",
              measured: false,
              device_id: null,
              device_name: null,
              pace: null,
            },
          ],
        });
      if (
        init?.method === "DELETE" &&
        path.startsWith("/api/reading/sessions/")
      )
        return new Response(null, { status: 204 });
      if (init?.method === "DELETE" || init?.method === "POST")
        return Response.json({
          read_through: readThrough(2, { outcome: "finished" }),
          reading: null,
        });
      return Response.json({ items: [], total: 0 });
    });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <AuthProvider>
        <MobileNavProvider>
          <MemoryRouter initialEntries={[initialEntry]}>
            <Routes>
              <Route element={<ReadingHistoryPage />} path="/reading-history" />
            </Routes>
            <LocationDisplay />
            <Toaster />
          </MemoryRouter>
        </MobileNavProvider>
      </AuthProvider>
    </QueryClientProvider>,
  );
  return {
    fetchMock,
    user: userEvent.setup({ advanceTimers: vi.advanceTimersByTime }),
  };
};

const historyRequests = () =>
  vi
    .mocked(globalThis.fetch)
    .mock.calls.map(([input]) => String(input))
    .filter((url) => url.split("?")[0] === "/api/reading/history")
    .map((url) => Object.fromEntries(new URL(url, "http://x").searchParams));

const row = (title: string) =>
  screen.getByText(title).closest("li") as HTMLElement;

describe("ReadingHistoryPage", () => {
  it("links only Books the user can still reach", async () => {
    renderPage();

    const dune = await screen.findByRole("link", { name: "Dune" });
    expect(dune).toHaveAttribute("href", "/libraries/7/books/1");
    expect(screen.queryByRole("link", { name: "Gone" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Elsewhere" })).toBeNull();
    expect(within(row("Gone")).getByText("Unlinked")).toBeVisible();
    expect(within(row("Elsewhere")).queryByText("Unlinked")).toBeNull();
    // A Book out of reach says why it has no link.
    expect(
      within(row("Elsewhere")).getByText("No access to this library"),
    ).toBeVisible();
    expect(
      within(row("Gone")).queryByText("No access to this library"),
    ).toBeNull();
    expect(
      within(row("Dune")).queryByText("No access to this library"),
    ).toBeNull();
    expect(within(row("Dune")).getByText("Frank Herbert")).toBeVisible();
  });

  it("shows the pace of a Read-through that has one", async () => {
    renderPage();

    await screen.findByText("Dune");
    expect(
      within(row("Dune")).getByText("250 words per minute · 1.35×"),
    ).toBeVisible();
    expect(within(row("Gone")).queryByText(/×/)).toBeNull();
  });

  it("shows the Rating of every row that has one", async () => {
    renderPage();

    await screen.findByRole("link", { name: "Dune" });
    expect(within(row("Dune")).getByLabelText("Rated 4.5 stars")).toBeVisible();
    expect(within(row("Gone")).getByLabelText("Rated 3.5 stars")).toBeVisible();
    expect(within(row("Elsewhere")).queryByLabelText(/^Rated/)).toBeNull();
  });

  it("filters by outcome and to Unlinked Read-throughs", async () => {
    const { user } = renderPage();
    await screen.findByText("Gone");

    await user.click(screen.getByRole("button", { name: "Did Not Finish" }));
    await waitFor(() =>
      expect(historyRequests()).toContainEqual({
        limit: "50",
        offset: "0",
        outcome: "abandoned",
      }),
    );
    expect(
      screen.getByRole("button", { name: "Did Not Finish" }),
    ).toHaveAttribute("aria-pressed", "true");

    // Unlinked narrows the outcome chosen, so it's a switch, not another
    // outcome button.
    expect(screen.queryByRole("button", { name: /Unlinked/ })).toBeNull();
    await user.click(screen.getByRole("switch", { name: "Unlinked only" }));
    await waitFor(() =>
      expect(historyRequests()).toContainEqual({
        limit: "50",
        offset: "0",
        outcome: "abandoned",
        unlinked: "true",
      }),
    );
    expect(screen.getByRole("switch", { name: "Unlinked only" })).toBeChecked();
  });

  it("filters by the years it has, and opens a year from the URL", async () => {
    const { user } = renderPage({ initialEntry: "/reading-history?year=2019" });
    await screen.findByText("Gone");
    expect(historyRequests()[0]).toMatchObject({ year: "2019" });

    await user.click(screen.getByRole("combobox", { name: "Year" }));
    const options = screen
      .getAllByRole("option")
      .map((option) => option.textContent);
    expect(options).toEqual(["2026", "2024", "2019", "All time"]);

    await user.click(screen.getByRole("option", { name: "2024" }));
    await waitFor(() =>
      expect(historyRequests()).toContainEqual({
        limit: "50",
        offset: "0",
        year: "2024",
      }),
    );

    await user.click(screen.getByRole("combobox", { name: "Year" }));
    await user.click(screen.getByRole("option", { name: "All time" }));
    await waitFor(() =>
      expect(historyRequests()[historyRequests().length - 1]).toEqual({
        limit: "50",
        offset: "0",
      }),
    );
  });

  it.each(["abc", "10000", "999", "0000", "0x7e8"])(
    "drops year=%s from the URL and shows all time",
    async (value) => {
      renderPage({
        initialEntry: `/reading-history?year=${value}&outcome=finished`,
      });
      await screen.findByText("Gone");
      await waitFor(() =>
        expect(screen.getByTestId("location")).toHaveTextContent(
          /^\?outcome=finished$/,
        ),
      );
      expect(historyRequests().every((query) => !("year" in query))).toBe(true);
      expect(screen.getByRole("combobox", { name: "Year" })).toHaveTextContent(
        "All time",
      );
    },
  );

  it("offers a reread only where the Book can be read again", async () => {
    const { user } = renderPage();
    await screen.findByText("Gone");

    await user.click(screen.getByRole("button", { name: "Actions for Dune" }));
    expect(
      await screen.findByRole("menuitem", { name: "Start a reread" }),
    ).toBeVisible();
    await user.keyboard("{Escape}");

    await user.click(screen.getByRole("button", { name: "Actions for Gone" }));
    expect(
      await screen.findByRole("menuitem", { name: "Mark as finished" }),
    ).toBeVisible();
    expect(
      screen.queryByRole("menuitem", { name: "Start a reread" }),
    ).toBeNull();
  });

  it("ends an Unlinked Read-through underway", async () => {
    const { fetchMock, user } = renderPage();
    await screen.findByText("Gone");

    await user.click(screen.getByRole("button", { name: "Actions for Gone" }));
    await user.click(
      await screen.findByRole("menuitem", { name: "Mark as Did Not Finish" }),
    );

    await waitFor(() => {
      const post = fetchMock.mock.calls.find(
        ([, init]) => init?.method === "POST",
      );
      expect(post?.[0]).toBe("/api/reading/read-throughs/2/abandon");
      expect(JSON.parse(String(post?.[1]?.body))).toHaveProperty("today");
    });
  });

  it("offers Change book on every row, linked or not", async () => {
    const { user } = renderPage();
    await screen.findByText("Gone");

    for (const title of ["Dune", "Gone", "Elsewhere"]) {
      await user.click(
        screen.getByRole("button", { name: `Actions for ${title}` }),
      );
      await user.click(
        await screen.findByRole("menuitem", { name: "Change book" }),
      );
      const dialog = await screen.findByRole("dialog", {
        name: "Change book",
      });
      expect(dialog).toHaveTextContent(`Read-through of ${title}`);
      await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    }
  });

  it("edits dates with the Book page's dialog", async () => {
    const { user } = renderPage();
    await screen.findByText("Gone");

    await user.click(screen.getByRole("button", { name: "Actions for Gone" }));
    await user.click(
      await screen.findByRole("menuitem", { name: "Edit dates" }),
    );

    const dialog = await screen.findByRole("dialog", { name: "Edit dates" });
    expect(within(dialog).getByText("Started")).toBeVisible();
  });

  it("deletes a Read-through after confirming", async () => {
    const { fetchMock, user } = renderPage();
    await screen.findByText("Gone");

    await user.click(screen.getByRole("button", { name: "Actions for Gone" }));
    await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
    const confirm = await screen.findByRole("dialog", {
      name: "Delete this Read-through?",
    });
    expect(
      within(confirm).getByText(/won't count in your reading history/),
    ).toBeVisible();
    await user.click(within(confirm).getByRole("button", { name: "Delete" }));

    await waitFor(() => {
      const del = fetchMock.mock.calls.find(
        ([, init]) => init?.method === "DELETE",
      );
      expect(del?.[0]).toBe("/api/reading/read-throughs/2");
    });
  });

  it("lists a Read-through's sessions and deletes one after confirming", async () => {
    const { fetchMock, user } = renderPage();
    await screen.findByText("Dune");
    expect(
      within(row("Gone")).queryByRole("button", { name: /session/ }),
    ).not.toBeInTheDocument();

    const toggle = within(row("Dune")).getByRole("button", {
      name: "2 sessions",
    });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    const sessions = await screen.findByRole("list", {
      name: "Sessions of Dune",
    });
    // 01:30 UTC on March 2 is still March 1 in Chicago.
    expect(sessions).toHaveTextContent(
      "Mar 1, 7:30 PM to 8:30 PM · 1h 0m · 0% to 20% · Shisho web reader",
    );
    expect(sessions).toHaveTextContent("Kobo (estimated)");

    await user.click(
      within(sessions).getByRole("button", {
        name: "Delete session of Dune, Mar 5, 8:00 AM to 8:45 AM",
      }),
    );
    const confirm = await screen.findByRole("dialog", {
      name: "Delete this reading session?",
    });
    await user.click(within(confirm).getByRole("button", { name: "Delete" }));
    await waitFor(() => {
      const del = fetchMock.mock.calls.find(
        ([input, init]) =>
          init?.method === "DELETE" &&
          String(input).startsWith("/api/reading/sessions/"),
      );
      expect(del?.[0]).toBe("/api/reading/sessions/12");
    });
  });

  it("suggests a Book for an Unlinked Read-through, and links it through Change book", async () => {
    const { user } = renderPage({ entries: [attached, withSuggestion] });
    await screen.findByText("Dune [Illustrated]");

    const suggested = within(row("Dune [Illustrated]"));
    expect(
      await suggested.findByText("This might be a book in your library"),
    ).toBeVisible();
    expect(suggested.getByRole("link", { name: "Dune" })).toHaveAttribute(
      "href",
      "/libraries/3/books/9",
    );
    // Only the unlinked row has one.
    expect(screen.getAllByText(/This might be/)).toHaveLength(1);

    await user.click(suggested.getByRole("button", { name: "Link to Dune" }));

    const dialog = await screen.findByRole("dialog", { name: "Change book" });
    expect(
      within(dialog).getByRole("radio", {
        name: "Suggested: Dune, by Frank Herbert",
      }),
    ).toBeChecked();
  });

  it("rejects a suggestion with Not this book", async () => {
    const { user, fetchMock } = renderPage({
      entries: [withSuggestion],
    });
    await screen.findByText("Dune [Illustrated]");

    await user.click(
      screen.getByRole("button", { name: "Not this book: Dune" }),
    );

    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/reading/read-throughs/4/suggestions/9",
        expect.objectContaining({ method: "DELETE" }),
      ),
    );
    expect(await screen.findByText("Suggestion removed")).toBeVisible();
  });

  it("disables a suggestion's writes in Demo Mode", async () => {
    renderPage({ entries: [withSuggestion], demoMode: true });
    await screen.findByText("Dune [Illustrated]");

    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Not this book: Dune" }),
      ).toBeDisabled(),
    );
    expect(screen.getByRole("button", { name: "Link to Dune" })).toBeDisabled();
  });

  it("filters to Read-throughs with a suggested book", async () => {
    const { user } = renderPage();
    await screen.findByText("Gone");

    await user.click(
      screen.getByRole("switch", { name: "With a suggested book" }),
    );

    await waitFor(() =>
      expect(historyRequests()).toContainEqual({
        limit: "50",
        offset: "0",
        suggested: "true",
      }),
    );
    expect(
      screen.getByRole("switch", { name: "With a suggested book" }),
    ).toBeChecked();
  });

  it("names a suggestion's library only when the user reaches more than one", async () => {
    renderPage({ entries: [withSuggestion] });
    await screen.findByText("Dune [Illustrated]");
    const suggestion = within(
      screen.getByRole("link", { name: "Dune" }).closest("li") as HTMLElement,
    );

    expect(suggestion.getByText("Frank Herbert")).toBeVisible();
    expect(suggestion.queryByText(/Novels/)).toBeNull();
  });

  it("says when nothing matches the filters", async () => {
    renderPage({ entries: [], initialEntry: "/reading-history?unlinked=true" });

    expect(await screen.findByText("No matching Read-throughs")).toBeVisible();
  });

  it("offers an import, and links to it from the empty state", async () => {
    renderPage({ entries: [] });

    expect(await screen.findByText("No reading history yet")).toBeVisible();
    expect(
      screen.getByRole("link", {
        name: "Import from Goodreads, StoryGraph, or Audible",
      }),
    ).toHaveAttribute("href", "/reading-history/import");
    expect(screen.getByRole("link", { name: "Import" })).toHaveAttribute(
      "href",
      "/reading-history/import",
    );
  });

  it("lists the imports applied, and what each brought in", async () => {
    renderPage({
      imports: [
        {
          id: 3,
          created_at: "2026-03-01T00:00:00Z",
          updated_at: "2026-03-01T00:00:00Z",
          service: "storygraph",
          applied_at: "2026-03-01T12:00:00Z",
          read_throughs_created: 12,
          unlinked_created: 3,
          read_throughs_updated: 2,
          read_throughs_linked: 0,
          ratings_set: 4,
          rows_skipped: 1,
          to_read_added: 5,
          lists_created: 2,
          list_entries_added: 7,
          sessions_created: 0,
        },
      ],
    });

    const imports = await screen.findByRole("list", { name: "Imports" });
    expect(imports).toHaveTextContent(/^Imported from StoryGraph/);
    expect(imports).toHaveTextContent(
      "12 Read-throughs added (3 unlinked), 2 updated, 4 Ratings set, 5 books added to To Read, 7 books added to Lists (2 new Lists)",
    );
  });
});
