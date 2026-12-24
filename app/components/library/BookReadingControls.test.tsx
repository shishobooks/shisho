import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type {
  BookReadingResponse,
  ReadingStatus,
  ReadThrough,
  ReadThroughChangeResponse,
} from "@/types";

import BookReadingControls from "./BookReadingControls";
import ReadingHistory from "./ReadingHistory";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const reading = (
  overrides: Partial<BookReadingResponse> = {},
): BookReadingResponse => ({
  book_id: 7,
  status: null,
  rating: null,
  on_to_read: false,
  read_throughs: [],
  session_counts: {},
  paces: {},
  other_session_count: 0,
  positions: [],
  ...overrides,
});

const readThrough = (overrides: Partial<ReadThrough>): ReadThrough => ({
  id: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
  book_id: 7,
  book_title: null,
  book_authors: null,
  book_identifiers: null,
  rating_units: null,
  begin_day: undefined,
  end_day: undefined,
  outcome: "finished",
  paused: false,
  ...overrides,
});

// A change to a Read-through answers with it and the Book's reading record.
const changed = (record: BookReadingResponse): ReadThroughChangeResponse => ({
  read_through: readThrough({}),
  reading: record,
});

const renderControls = (initial: BookReadingResponse) => {
  const request = vi.spyOn(API, "request").mockResolvedValue(initial);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <BookReadingControls bookId={7} />
        <ReadingHistory bookId={7} title="Dune" />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return request;
};

const user = () => userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

const openStatusMenu = async (status: string) => {
  await user().click(
    await screen.findByRole("button", { name: `Reading status: ${status}` }),
  );
};

const menuItems = () =>
  screen.getAllByRole("menuitem").map((item) => item.textContent);

describe("BookReadingControls", () => {
  beforeEach(() => setAuth({ permissions: ["books:read"] }));
  afterEach(() => vi.restoreAllMocks());

  it("shows when a book underway was last read", async () => {
    vi.setSystemTime(new Date(2026, 10, 20, 12));
    renderControls(
      reading({
        status: "currently_reading",
        last_read_at: new Date(2026, 10, 15, 12).toISOString(),
        progress: 0.94,
      }),
    );

    expect(await screen.findByText("Last read 5 days ago")).toBeInTheDocument();
  });

  it("shows only the day for listening imported from Audible", async () => {
    vi.setSystemTime(new Date(2026, 10, 20, 12, 30));
    renderControls(
      reading({
        status: "currently_reading",
        // A placeholder from noon, not a time anyone listened at.
        last_read_at: new Date(2026, 10, 20, 12).toISOString(),
        last_read_day: "2026-11-20",
      }),
    );

    expect(await screen.findByText("Last read today")).toBeInTheDocument();
  });

  it("shows no last read without any", async () => {
    renderControls(reading({ status: "read" }));

    await screen.findByRole("button", { name: "Reading status: Read" });
    expect(screen.queryByText(/Last read/)).not.toBeInTheDocument();
  });

  it.each<[ReadingStatus | null, string, string]>([
    [null, "Track reading", "lucide-book-open"],
    ["to_read", "To Read", "lucide-clock"],
    ["currently_reading", "Currently Reading", "lucide-book-open"],
    ["paused", "Paused", "lucide-pause"],
    ["read", "Read", "lucide-check"],
    ["did_not_finish", "Did Not Finish", "lucide-x"],
    ["reference", "Reference", "lucide-library"],
  ])(
    "shows the %s bookmark's icon on the status button",
    async (status, label, iconClass) => {
      renderControls(reading({ status }));

      const button = await screen.findByRole("button", {
        name: `Reading status: ${label}`,
      });
      expect(button.querySelector(`svg.${iconClass}`)).not.toBeNull();
    },
  );

  it.each<[ReadingStatus | null, string, string[]]>([
    [
      null,
      "Track reading",
      ["Add to To Read", "Start reading", "Mark as read", "Mark as Reference"],
    ],
    [
      "to_read",
      "To Read",
      [
        "Remove from To Read",
        "Start reading",
        "Mark as read",
        "Mark as Reference",
      ],
    ],
    [
      "currently_reading",
      "Currently Reading",
      [
        "Pause",
        "Mark as read",
        "Mark as Did Not Finish",
        "Mark as Reference",
        "Mark as not started",
      ],
    ],
    [
      "paused",
      "Paused",
      [
        "Resume",
        "Mark as read",
        "Mark as Did Not Finish",
        "Mark as Reference",
        "Mark as not started",
      ],
    ],
    [
      "read",
      "Read",
      ["Add to To Read", "Read again", "Mark as read", "Mark as Reference"],
    ],
    [
      "did_not_finish",
      "Did Not Finish",
      ["Add to To Read", "Read again", "Mark as read", "Mark as Reference"],
    ],
    [
      "reference",
      "Reference",
      [
        "Add to To Read",
        "Start reading",
        "Mark as read",
        "Remove from Reference",
      ],
    ],
  ])(
    "offers only the valid transitions from %s",
    async (status, label, items) => {
      const underway = status === "currently_reading" || status === "paused";
      renderControls(
        reading({
          status,
          on_to_read: status === "to_read",
          read_throughs: underway
            ? [
                readThrough({
                  outcome: "underway",
                  paused: status === "paused",
                }),
              ]
            : [],
        }),
      );
      await openStatusMenu(label);
      expect(menuItems()).toEqual(items);
    },
  );

  it("marks a book being read as not started after confirming", async () => {
    const underway = readThrough({ id: 12, outcome: "underway" });
    const request = renderControls(
      reading({ status: "currently_reading", read_throughs: [underway] }),
    );
    await openStatusMenu("Currently Reading");
    await user().click(
      screen.getByRole("menuitem", { name: "Mark as not started" }),
    );
    expect(request).not.toHaveBeenCalledWith(
      "DELETE",
      expect.anything(),
      null,
      null,
    );

    request.mockResolvedValue(
      changed(reading({ status: "to_read", on_to_read: true })),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Mark as not started?",
    });
    await user().click(
      within(dialog).getByRole("button", { name: "Mark as not started" }),
    );

    expect(request).toHaveBeenCalledWith(
      "DELETE",
      "/reading/read-throughs/12",
      null,
      null,
    );
    expect(
      await screen.findByRole("button", { name: "Reading status: To Read" }),
    ).toBeInTheDocument();
  });

  it("offers Read again on a Reference book read before", async () => {
    renderControls(
      reading({ status: "reference", read_throughs: [readThrough({})] }),
    );
    await openStatusMenu("Reference");

    expect(menuItems()).toEqual([
      "Add to To Read",
      "Read again",
      "Mark as read",
      "Remove from Reference",
    ]);
  });

  it("marks a book Reference without confirming when nothing is underway", async () => {
    const request = renderControls(reading({ status: "read" }));
    await openStatusMenu("Read");
    request.mockResolvedValue(reading({ status: "reference" }));
    await user().click(
      screen.getByRole("menuitem", { name: "Mark as Reference" }),
    );

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(request).toHaveBeenCalledWith(
      "POST",
      "/reading/books/7/reference",
      { read_through_id: null },
      null,
    );
    expect(
      await screen.findByRole("button", { name: "Reading status: Reference" }),
    ).toBeInTheDocument();
  });

  it.each<["currently_reading" | "paused", string]>([
    ["currently_reading", "Currently Reading"],
    ["paused", "Paused"],
  ])(
    "confirms marking a %s book Reference, since its Read-through is deleted",
    async (status, label) => {
      const underway = readThrough({
        id: 12,
        outcome: "underway",
        paused: status === "paused",
      });
      const request = renderControls(
        reading({ status, read_throughs: [underway] }),
      );
      await openStatusMenu(label);
      await user().click(
        screen.getByRole("menuitem", { name: "Mark as Reference" }),
      );
      expect(request).not.toHaveBeenCalledWith(
        "POST",
        "/reading/books/7/reference",
        expect.anything(),
        null,
      );

      const dialog = await screen.findByRole("dialog", {
        name: "Mark as Reference?",
      });
      expect(dialog).toHaveTextContent(
        "Your current Read-through of this book is deleted from your reading history, and this can't be undone.",
      );
      expect(dialog).toHaveTextContent(
        "still counts toward your Reading Stats",
      );
      request.mockResolvedValue(reading({ status: "reference" }));
      await user().click(
        within(dialog).getByRole("button", { name: "Mark as Reference" }),
      );

      expect(request).toHaveBeenCalledWith(
        "POST",
        "/reading/books/7/reference",
        { read_through_id: 12 },
        null,
      );
      expect(
        await screen.findByRole("button", {
          name: "Reading status: Reference",
        }),
      ).toBeInTheDocument();
    },
  );

  it("reloads the book when the server refuses a stale Mark as Reference", async () => {
    const request = renderControls(reading({ status: "read" }));
    await openStatusMenu("Read");
    const gets = () =>
      request.mock.calls.filter(
        ([method, path]) => method === "GET" && path === "/reading/books/7",
      ).length;
    const before = gets();
    request.mockRejectedValueOnce(new Error("started since"));
    await user().click(
      screen.getByRole("menuitem", { name: "Mark as Reference" }),
    );

    await waitFor(() => expect(gets()).toBeGreaterThan(before));
  });

  it("closes the confirmation when the server refuses, so a new one is asked for", async () => {
    const underway = readThrough({ id: 12, outcome: "underway" });
    const request = renderControls(
      reading({ status: "currently_reading", read_throughs: [underway] }),
    );
    await openStatusMenu("Currently Reading");
    await user().click(
      screen.getByRole("menuitem", { name: "Mark as Reference" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Mark as Reference?",
    });
    request.mockRejectedValueOnce(new Error("started since"));
    await user().click(
      within(dialog).getByRole("button", { name: "Mark as Reference" }),
    );

    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "Mark as Reference?" }),
      ).not.toBeInTheDocument(),
    );
    expect(request).toHaveBeenCalledWith(
      "POST",
      "/reading/books/7/reference",
      { read_through_id: 12 },
      null,
    );
  });

  it("removes a book from Reference", async () => {
    const request = renderControls(reading({ status: "reference" }));
    await openStatusMenu("Reference");
    request.mockResolvedValue(reading({ status: "read" }));
    await user().click(
      screen.getByRole("menuitem", { name: "Remove from Reference" }),
    );

    expect(request).toHaveBeenCalledWith(
      "DELETE",
      "/reading/books/7/reference",
      null,
      null,
    );
    expect(
      await screen.findByRole("button", { name: "Reading status: Read" }),
    ).toBeInTheDocument();
  });

  it("adds a read book to To Read to plan a reread", async () => {
    const request = renderControls(reading({ status: "read" }));
    await openStatusMenu("Read");
    request.mockResolvedValue(reading({ status: "to_read", on_to_read: true }));
    await user().click(
      screen.getByRole("menuitem", { name: "Add to To Read" }),
    );

    expect(request).toHaveBeenCalledWith(
      "POST",
      "/reading/books/7/to-read",
      null,
      null,
    );
    expect(
      await screen.findByRole("button", { name: "Reading status: To Read" }),
    ).toBeInTheDocument();
  });

  it("shows a queued book's place on To Read, linked to the page", async () => {
    renderControls(
      reading({ status: "to_read", on_to_read: true, to_read_place: 3 }),
    );

    expect(
      await screen.findByRole("link", { name: "#3 on To Read" }),
    ).toHaveAttribute("href", "/to-read");
  });

  it("shows no place for a book off To Read", async () => {
    renderControls(reading({ status: "read" }));

    await screen.findByRole("button", { name: "Reading status: Read" });
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("removes a book from To Read", async () => {
    const request = renderControls(
      reading({ status: "to_read", on_to_read: true }),
    );
    await openStatusMenu("To Read");
    request.mockResolvedValue(reading());
    await user().click(
      screen.getByRole("menuitem", { name: "Remove from To Read" }),
    );

    expect(request).toHaveBeenCalledWith(
      "DELETE",
      "/reading/books/7/to-read",
      null,
      null,
    );
    expect(
      await screen.findByRole("button", {
        name: "Reading status: Track reading",
      }),
    ).toBeInTheDocument();
  });

  it("marks a book read with the day in the user's time zone", async () => {
    vi.setSystemTime(new Date("2026-10-31T20:00:00Z"));
    const request = vi
      .spyOn(API, "request")
      .mockImplementation(((_method: string, endpoint: string) =>
        Promise.resolve(
          endpoint === "/settings/user"
            ? { time_zone: "Pacific/Kiritimati" }
            : reading(),
        )) as never);
    const client = new QueryClient();
    client.setQueryData(["UserSettings"], { time_zone: "Pacific/Kiritimati" });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <BookReadingControls bookId={7} />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await openStatusMenu("Track reading");
    await user().click(screen.getByRole("menuitem", { name: "Mark as read" }));

    expect(request).toHaveBeenCalledWith(
      "POST",
      "/reading/books/7/finish",
      { today: "2026-11-01" },
      null,
    );
  });

  it("marks a book read with the browser's local day", async () => {
    vi.setSystemTime(new Date(2026, 9, 28, 23, 30));
    const request = renderControls(reading());
    await openStatusMenu("Track reading");
    request.mockResolvedValue(
      reading({
        status: "read",
        read_throughs: [readThrough({ end_day: "2026-10-28" })],
      }),
    );
    await user().click(screen.getByRole("menuitem", { name: "Mark as read" }));

    expect(request).toHaveBeenCalledWith(
      "POST",
      "/reading/books/7/finish",
      { today: "2026-10-28" },
      null,
    );
    expect(
      await screen.findByRole("button", { name: "Reading status: Read" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Read once, last finished Oct 2026"),
    ).toBeInTheDocument();
  });

  it("clears a rating", async () => {
    const request = renderControls(reading({ rating: 3.75 }));
    const slider = await screen.findByRole("slider", { name: "Rating" });
    expect(slider).toHaveAttribute("aria-valuetext", "3.75 stars");

    request.mockResolvedValue(reading());
    await user().click(screen.getByRole("button", { name: "Clear rating" }));
    expect(request).toHaveBeenCalledWith(
      "PUT",
      "/reading/books/7/rating",
      { rating: null },
      null,
    );
    await waitFor(() =>
      expect(screen.getByRole("slider", { name: "Rating" })).toHaveAttribute(
        "aria-valuetext",
        "Not rated",
      ),
    );
  });

  it("rates in quarter stars from the keyboard", async () => {
    const request = renderControls(reading({ rating: 3.5 }));
    const slider = await screen.findByRole("slider", { name: "Rating" });
    request.mockResolvedValue(reading({ rating: 3.75 }));
    slider.focus();
    await user().keyboard("{ArrowRight}");
    expect(request).toHaveBeenCalledWith(
      "PUT",
      "/reading/books/7/rating",
      { rating: 3.75 },
      null,
    );
  });

  it("confirms a saved rating", async () => {
    const success = vi.spyOn(toast, "success");
    const request = renderControls(reading({ rating: 3.5 }));
    const slider = await screen.findByRole("slider", { name: "Rating" });
    request.mockResolvedValue(reading({ rating: 3.75 }));
    slider.focus();
    await user().keyboard("{ArrowRight}");
    await waitFor(() =>
      expect(success).toHaveBeenCalledWith(
        "Rated 3.75 stars",
        expect.anything(),
      ),
    );
  });

  it("confirms a cleared rating", async () => {
    const success = vi.spyOn(toast, "success");
    const request = renderControls(reading({ rating: 3.75 }));
    await screen.findByRole("slider", { name: "Rating" });
    request.mockResolvedValue(reading());
    await user().click(screen.getByRole("button", { name: "Clear rating" }));
    await waitFor(() =>
      expect(success).toHaveBeenCalledWith("Rating cleared", expect.anything()),
    );
  });

  it("confirms only the latest of two quick ratings", async () => {
    const success = vi.spyOn(toast, "success");
    const request = renderControls(reading({ rating: 3.5 }));
    const slider = await screen.findByRole("slider", { name: "Rating" });
    const saves: ((record: BookReadingResponse) => void)[] = [];
    request.mockImplementation(
      () => new Promise((resolve) => saves.push(resolve as never)),
    );
    slider.focus();
    await user().keyboard("{ArrowRight}{ArrowRight}");
    expect(saves).toHaveLength(2);

    // The newer save answers first; the older one's answer is stale.
    saves[1](reading({ rating: 4 }));
    await waitFor(() =>
      expect(success).toHaveBeenCalledWith("Rated 4 stars", expect.anything()),
    );
    saves[0](reading({ rating: 3.75 }));
    await act(async () => {});
    expect(success).not.toHaveBeenCalledWith(
      "Rated 3.75 stars",
      expect.anything(),
    );
  });

  it("doesn't let a book left behind replace the next book's confirmation", async () => {
    const success = vi.spyOn(toast, "success");
    const request = renderControls(reading({ rating: 3 }));
    const first = await screen.findByRole("slider", { name: "Rating" });
    let finishFirst: (record: BookReadingResponse) => void = () => {};
    request.mockImplementationOnce(
      () => new Promise((resolve) => (finishFirst = resolve as never)),
    );
    first.focus();
    await user().keyboard("{ArrowRight}");

    // Leave for another book and rate it while the first save is pending.
    cleanup();
    request.mockResolvedValue(reading({ book_id: 7, rating: 4 }));
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <BookReadingControls bookId={7} />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    const second = await screen.findByRole("slider", { name: "Rating" });
    request.mockResolvedValue(reading({ rating: 4.25 }));
    second.focus();
    await user().keyboard("{ArrowRight}");
    await waitFor(() =>
      expect(success).toHaveBeenCalledWith(
        "Rated 4.25 stars",
        expect.anything(),
      ),
    );

    await act(async () => finishFirst(reading({ rating: 3.25 })));
    expect(success).not.toHaveBeenCalledWith(
      "Rated 3.25 stars",
      expect.anything(),
    );
  });

  it("reports a failed rating save without confirming it", async () => {
    const success = vi.spyOn(toast, "success");
    const error = vi.spyOn(toast, "error");
    const request = renderControls(reading({ rating: 3.5 }));
    const slider = await screen.findByRole("slider", { name: "Rating" });
    request.mockRejectedValue(new Error("boom"));
    slider.focus();
    await user().keyboard("{ArrowRight}");
    await waitFor(() => expect(error).toHaveBeenCalled());
    expect(success).not.toHaveBeenCalled();
    // The stars show what's saved, not the rating that failed.
    expect(slider).toHaveAttribute("aria-valuetext", "3.5 stars");
  });

  it("renders disabled in Demo Mode, with the demo's explanation", async () => {
    setAuth({ permissions: ["books:read"], demoMode: true });
    renderControls(
      reading({ status: "read", rating: 4, read_throughs: [readThrough({})] }),
    );
    expect(
      await screen.findByRole("button", { name: "Reading status: Read" }),
    ).toBeDisabled();
    expect(screen.getByRole("slider", { name: "Rating" })).toHaveAttribute(
      "data-disabled",
    );
    expect(
      screen.getByText("This action is unavailable in the demo."),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Clear rating" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Edit dates" })).toBeDisabled();
    expect(
      screen.getByRole("button", { name: "Delete Read-through" }),
    ).toBeDisabled();
  });
});

describe("ReadingHistory", () => {
  beforeEach(() => setAuth({ permissions: ["books:read"] }));
  afterEach(() => vi.restoreAllMocks());

  it("shows nothing for an unread book", async () => {
    const request = renderControls(reading());
    await screen.findByRole("button", {
      name: "Reading status: Track reading",
    });
    expect(request).toHaveBeenCalled();
    expect(screen.queryByText("Reading history")).not.toBeInTheDocument();
  });

  it("lists each Read-through with its dates and outcome", async () => {
    renderControls(
      reading({
        status: "did_not_finish",
        read_throughs: [
          readThrough({
            id: 2,
            outcome: "abandoned",
            begin_day: "2026-06-01",
            end_day: "2026-06-10",
          }),
          readThrough({ id: 1, end_day: "2024-03-02" }),
        ],
      }),
    );
    expect(await screen.findByText("Reading history")).toBeInTheDocument();
    expect(
      screen.getByText(
        "Read once, last finished Mar 2024 · Didn't finish once",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("Jun 1, 2026 to Jun 10, 2026")).toBeInTheDocument();
    expect(
      screen.getByText("Ended Mar 2, 2024, start date unknown"),
    ).toBeInTheDocument();
  });

  it("clears a start date", async () => {
    const request = renderControls(
      reading({
        status: "read",
        read_throughs: [
          readThrough({ begin_day: "2026-03-01", end_day: "2026-03-20" }),
        ],
      }),
    );
    await user().click(
      await screen.findByRole("button", { name: "Edit dates" }),
    );
    const started = screen.getByLabelText("Started");
    expect(started).toHaveTextContent("Mar 1, 2026");
    await user().click(started);
    await user().click(await screen.findByRole("button", { name: "Clear" }));
    expect(screen.getByLabelText("Started")).toHaveTextContent("Unknown");
    request.mockResolvedValue(
      changed(
        reading({
          status: "read",
          read_throughs: [readThrough({ end_day: "2026-03-20" })],
        }),
      ),
    );
    await user().click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "PATCH",
        "/reading/read-throughs/1",
        { begin_day: null, end_day: "2026-03-20" },
        null,
      ),
    );
    expect(
      await screen.findByText("Ended Mar 20, 2026, start date unknown"),
    ).toBeInTheDocument();
  });

  it("deletes a Read-through after confirming", async () => {
    const request = renderControls(
      reading({ status: "read", read_throughs: [readThrough({ id: 5 })] }),
    );
    await user().click(
      await screen.findByRole("button", { name: "Delete Read-through" }),
    );
    request.mockResolvedValue(changed(reading()));
    await user().click(screen.getByRole("button", { name: "Delete" }));

    expect(request).toHaveBeenCalledWith(
      "DELETE",
      "/reading/read-throughs/5",
      null,
      null,
    );
    await waitFor(() =>
      expect(screen.queryByText("Reading history")).not.toBeInTheDocument(),
    );
  });

  it("says deleting the read underway resets the book and its To Read place", async () => {
    renderControls(
      reading({
        status: "currently_reading",
        read_throughs: [readThrough({ id: 5, outcome: "underway" })],
      }),
    );
    await user().click(
      await screen.findByRole("button", { name: "Delete Read-through" }),
    );

    expect(
      await screen.findByText(/Every file opens at the start again/),
    ).toBeInTheDocument();
  });

  it("picks a finish date from the calendar", async () => {
    vi.setSystemTime(new Date(2026, 2, 25, 12));
    const request = renderControls(
      reading({
        status: "read",
        read_throughs: [
          readThrough({ begin_day: "2026-03-01", end_day: "2026-03-20" }),
        ],
      }),
    );
    await user().click(
      await screen.findByRole("button", { name: "Edit dates" }),
    );
    await user().click(screen.getByLabelText("Finished"));
    // Days after today can't be picked.
    expect(
      await screen.findByRole("button", { name: /March 26th, 2026/ }),
    ).toBeDisabled();
    await user().click(
      screen.getByRole("button", { name: /March 18th, 2026/ }),
    );
    expect(screen.getByLabelText("Finished")).toHaveTextContent("Mar 18, 2026");

    request.mockResolvedValue(changed(reading()));
    await user().click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "PATCH",
        "/reading/read-throughs/1",
        { begin_day: "2026-03-01", end_day: "2026-03-18" },
        null,
      ),
    );
  });
});
