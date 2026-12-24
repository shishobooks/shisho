import {
  keepPreviousData,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type {
  BookReadingResponse,
  ReadThrough,
  ReadThroughSessionsResponse,
} from "@/types";

import ReadingHistory from "./ReadingHistory";
import { BookOtherSessions } from "./ReadThroughSessions";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const readThrough = (id: number, end_day: string): ReadThrough => ({
  id,
  created_at: "2026-03-01T00:00:00Z",
  updated_at: "2026-03-01T00:00:00Z",
  book_id: 7,
  book_title: null,
  book_authors: null,
  book_identifiers: null,
  rating_units: null,
  begin_day: "2026-03-01",
  end_day,
  outcome: "finished",
  paused: false,
});

const reading: BookReadingResponse = {
  book_id: 7,
  status: "read",
  rating: null,
  on_to_read: false,
  read_throughs: [readThrough(2, "2026-05-02"), readThrough(1, "2026-03-09")],
  session_counts: { 1: 2, 2: 0 },
  paces: {
    1: {
      words_per_minute: null,
      comic_pages_per_hour: null,
      pdf_pages_per_hour: null,
      listening_speed: 1.35,
    },
  },
  other_session_count: 0,
  positions: [],
};

const sessions: ReadThroughSessionsResponse = {
  time_zone: "UTC",
  items: [
    {
      id: 31,
      started_at: "2026-03-02T19:00:00Z",
      ended_at: "2026-03-02T20:00:00Z",
      seconds: 3600,
      day_only: false,
      start_percentage: 0,
      end_percentage: 0.4,
      pace: {
        words_per_minute: null,
        comic_pages_per_hour: null,
        pdf_pages_per_hour: null,
        listening_speed: 1.2,
      },
      kind: "listening",
      source: "web_reader",
      measured: true,
      device_id: null,
      device_name: null,
    },
    // Imported from Audible, which logs no time of day.
    {
      id: 32,
      started_at: "2026-03-05T12:00:00Z",
      ended_at: "2026-03-05T12:21:00Z",
      seconds: 1260,
      day_only: true,
      start_percentage: 0.4,
      end_percentage: 0.47,
      kind: "listening",
      source: "audible",
      measured: true,
      device_id: null,
      device_name: null,
      pace: null,
    },
  ],
};

// As the app's client does, a query shows what it had while its next key
// loads.
const appLikeClient = () =>
  new QueryClient({
    defaultOptions: {
      queries: { retry: false, placeholderData: keepPreviousData },
    },
  });

describe("ReadingHistory on a book's page", () => {
  beforeEach(() => setAuth({ permissions: ["books:read"] }));
  afterEach(() => vi.restoreAllMocks());

  it("lists a read's sessions and deletes one after confirming", async () => {
    const request = vi
      .spyOn(API, "request")
      .mockImplementation(async (method, path) => {
        if (path === "/reading/books/7") return reading;
        if (path === "/reading/read-throughs/1/sessions") return sessions;
        if (method === "DELETE") return undefined;
        return {};
      });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <ReadingHistory bookId={7} title="Dune" />
      </QueryClientProvider>,
    );

    const toggle = await screen.findByRole("button", { name: "2 sessions" });
    // Only a Read-through with a pace shows one.
    expect(screen.getAllByText(/×/)).toHaveLength(1);
    expect(screen.getByText("1.35×")).toBeVisible();
    // Only the read with sessions offers them.
    expect(screen.getAllByRole("button", { name: /session/ })).toHaveLength(1);
    await user.click(toggle);
    const list = await screen.findByRole("list", { name: "Sessions of Dune" });
    expect(list).toHaveTextContent(
      "Mar 2, 7:00 PM to 8:00 PM · 1h 0m · 0% to 40% · 1.2× · Shisho web player",
    );
    // A session that knows only its day says its day alone.
    expect(list).toHaveTextContent("Mar 5 · 21m · 40% to 47% · Audible");

    await user.click(
      within(list).getByRole("button", {
        name: /^Delete session of Dune, Mar 2/,
      }),
    );
    const confirm = await screen.findByRole("dialog", {
      name: "Delete this reading session?",
    });
    await user.click(within(confirm).getByRole("button", { name: "Delete" }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "DELETE",
        "/reading/sessions/31",
        null,
        null,
      ),
    );
  });

  it("lists the sessions on no Read-through apart, and says reimporting brings Audible's back", async () => {
    const request = vi
      .spyOn(API, "request")
      .mockImplementation(async (method, path) => {
        if (path === "/reading/books/7") {
          return { ...reading, read_throughs: [], other_session_count: 1 };
        }
        if (path === "/reading/books/7/other-sessions") {
          return { ...sessions, items: [sessions.items[1]] };
        }
        if (method === "DELETE") return undefined;
        return {};
      });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <ReadingHistory bookId={7} title="Dune" />
      </QueryClientProvider>,
    );

    expect(await screen.findByText("Not in a Read-through")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "1 session" }));
    const list = await screen.findByRole("list", { name: "Sessions of Dune" });
    expect(list).toHaveTextContent("Mar 5 · 21m · 40% to 47% · Audible");

    // Two sessions can share a day, so how far it went tells them apart.
    await user.click(
      within(list).getByRole("button", {
        name: "Delete session of Dune, Mar 5, 40% to 47%",
      }),
    );
    const confirm = await screen.findByRole("dialog", {
      name: "Delete this reading session?",
    });
    expect(confirm).toHaveTextContent(
      "Dune, Mar 5, 40% to 47%. Its time stops counting toward your Reading Stats until you import your Audible history again, which brings it back.",
    );
    await user.click(within(confirm).getByRole("button", { name: "Delete" }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "DELETE",
        "/reading/sessions/32",
        null,
        null,
      ),
    );
  });

  it("starts over on another book, showing none of the last one's while it loads", async () => {
    // Book 8's record waits, as one does while the page moves to it.
    let finishBook8 = (): void => undefined;
    vi.spyOn(API, "request").mockImplementation(async (_method, path) => {
      if (path === "/reading/books/7") return reading;
      if (path === "/reading/read-throughs/1/sessions") return sessions;
      if (path === "/reading/books/8") {
        return new Promise((resolve) => {
          finishBook8 = () => resolve({ ...reading, book_id: 8 });
        });
      }
      return {};
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const client = appLikeClient();
    const page = (bookId: number, title: string) => (
      <QueryClientProvider client={client}>
        <ReadingHistory bookId={bookId} title={title} />
      </QueryClientProvider>
    );
    const { rerender } = render(page(7, "Dune"));
    await user.click(await screen.findByRole("button", { name: "2 sessions" }));
    expect(
      await screen.findByRole("list", { name: "Sessions of Dune" }),
    ).toBeVisible();

    rerender(page(8, "Hyperion"));
    // Dune's Read-throughs would be deleted under Hyperion's name.
    expect(screen.queryByRole("button", { name: /session/ })).toBeNull();
    expect(screen.queryByRole("list", { name: /^Sessions of/ })).toBeNull();
    finishBook8();

    // Coming back doesn't reopen what was open before.
    rerender(page(7, "Dune"));
    expect(
      await screen.findByRole("button", { name: "2 sessions" }),
    ).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("list", { name: /^Sessions of/ })).toBeNull();
  });
});

describe("BookOtherSessions", () => {
  beforeEach(() => setAuth({ permissions: ["books:read"] }));
  afterEach(() => vi.restoreAllMocks());

  it("never offers another book's sessions while the next book's load", async () => {
    vi.spyOn(API, "request").mockImplementation(async (_method, path) => {
      if (path === "/reading/books/7/other-sessions") {
        return { ...sessions, items: [sessions.items[1]] };
      }
      if (path === "/reading/books/8/other-sessions") {
        return new Promise(() => undefined);
      }
      return {};
    });
    const client = appLikeClient();
    const list = (bookId: number, title: string) => (
      <QueryClientProvider client={client}>
        <BookOtherSessions bookId={bookId} title={title} />
      </QueryClientProvider>
    );
    const { rerender } = render(list(7, "Dune"));
    expect(
      await screen.findByRole("list", { name: "Sessions of Dune" }),
    ).toBeVisible();

    rerender(list(8, "Hyperion"));
    expect(screen.queryByRole("list", { name: /^Sessions of/ })).toBeNull();
    expect(
      screen.queryByRole("button", { name: /^Delete session/ }),
    ).toBeNull();
  });
});
