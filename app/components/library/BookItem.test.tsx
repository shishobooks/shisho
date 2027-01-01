import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { setAuth } from "@/testing/auth";
import { mockCoverDimensions } from "@/testing/coverDimensions";
import { FileRoleMain, FileRoleSupplement, type Book } from "@/types";
import { formatDate, formatDateTime } from "@/utils/format";
import type { Permission } from "@/utils/permissions";

import BookItem from "./BookItem";

mockCoverDimensions();

beforeAll(() => {
  // @ts-expect-error - global defined by Vite
  globalThis.__APP_VERSION__ = "test";
});

// Mock mutation hooks, since they require a running API
vi.mock("@/hooks/queries/books", () => ({
  useDeleteBook: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useResyncBook: () => ({ mutateAsync: vi.fn(), isPending: false }),
}));

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const READS: Permission[] = ["books:read", "series:read", "people:read"];

beforeEach(() => setAuth({ permissions: [...READS, "books:write"] }));

function wrap(ui: React.ReactNode) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>
  );
}

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 1,
    title: "Test Book",
    created_at: "2024-01-01T00:00:00Z",
    updated_at: "2024-01-01T00:00:00Z",
    library_id: 1,
    ...overrides,
  } as Book;
}

describe("BookItem series number badge", () => {
  const seriesId = 42;

  it("shows badge when series_number is 0", () => {
    const book = makeBook({
      book_series: [
        {
          id: 1,
          book_id: 1,
          series_id: seriesId,
          series_number: 0,
        } as never,
      ],
      files: [
        {
          id: 10,
          file_role: FileRoleMain,
          file_type: "epub",
          reviewed: true,
        } as never,
      ],
    });
    render(wrap(<BookItem book={book} libraryId="1" seriesId={seriesId} />));
    // The badge should be a <span> with specific classes, containing "0"
    const badge = screen.getByText("0", { selector: "span" });
    expect(badge).toBeInTheDocument();
    expect(badge.className).toContain("bg-primary");
  });

  it("shows badge when series_number is a positive number", () => {
    const book = makeBook({
      book_series: [
        {
          id: 1,
          book_id: 1,
          series_id: seriesId,
          series_number: 3,
        } as never,
      ],
      files: [
        {
          id: 10,
          file_role: FileRoleMain,
          file_type: "epub",
          reviewed: true,
        } as never,
      ],
    });
    render(wrap(<BookItem book={book} libraryId="1" seriesId={seriesId} />));
    expect(screen.getByText("3")).toBeInTheDocument();
  });

  it("shows the complete range in the badge", () => {
    const book = makeBook({
      book_series: [
        {
          id: 1,
          book_id: 1,
          series_id: seriesId,
          series_number: 1,
          series_number_end: 3,
        } as never,
      ],
      files: [
        {
          id: 10,
          file_role: FileRoleMain,
          file_type: "epub",
          reviewed: true,
        } as never,
      ],
    });
    render(wrap(<BookItem book={book} libraryId="1" seriesId={seriesId} />));
    expect(screen.getByText("1-3", { selector: "span" })).toBeInTheDocument();
  });

  it("hides badge when series_number is null", () => {
    const book = makeBook({
      book_series: [
        {
          id: 1,
          book_id: 1,
          series_id: seriesId,
          series_number: null,
        } as never,
      ],
      files: [
        {
          id: 10,
          file_role: FileRoleMain,
          file_type: "epub",
          reviewed: true,
        } as never,
      ],
    });
    render(wrap(<BookItem book={book} libraryId="1" seriesId={seriesId} />));
    // The formatted output of null is "", so there should be no badge content
    // We check that "0" or any number text isn't rendered as a badge
    const title = screen.getByText("Test Book");
    // The title container should not have leading-[1.6] class
    expect(title.className).not.toContain("leading-[1.6]");
  });

  it("hides badge when series_number is undefined", () => {
    const book = makeBook({
      book_series: [
        {
          id: 1,
          book_id: 1,
          series_id: seriesId,
        } as never,
      ],
      files: [
        {
          id: 10,
          file_role: FileRoleMain,
          file_type: "epub",
          reviewed: true,
        } as never,
      ],
    });
    render(wrap(<BookItem book={book} libraryId="1" seriesId={seriesId} />));
    const title = screen.getByText("Test Book");
    expect(title.className).not.toContain("leading-[1.6]");
  });

  it("applies leading-[1.6] class when series_number is 0", () => {
    const book = makeBook({
      book_series: [
        {
          id: 1,
          book_id: 1,
          series_id: seriesId,
          series_number: 0,
        } as never,
      ],
      files: [
        {
          id: 10,
          file_role: FileRoleMain,
          file_type: "epub",
          reviewed: true,
        } as never,
      ],
    });
    render(wrap(<BookItem book={book} libraryId="1" seriesId={seriesId} />));
    const title = screen.getByText("Test Book");
    // The parent div that has leading-[1.6] is the closest ancestor with that class
    expect(title.closest("div")?.className).toContain("leading-[1.6]");
  });
});

describe("BookItem author links", () => {
  const book = makeBook({
    authors: [
      {
        id: 1,
        book_id: 1,
        person_id: 7,
        sort_order: 0,
        person: { id: 7, name: "Ada Author" },
      } as never,
    ],
  });

  it("links an author to their page for a role with People Read", () => {
    render(wrap(<BookItem book={book} libraryId="1" />));

    expect(screen.getByText("Ada Author").closest("a")).toHaveAttribute(
      "href",
      "/libraries/1/people/7",
    );
  });

  it("renders an author as text for a role without People Read", () => {
    setAuth({ permissions: ["books:read", "series:read", "books:write"] });
    render(wrap(<BookItem book={book} libraryId="1" />));

    expect(screen.getByText("Ada Author").closest("a")).toBeNull();
  });
});

describe("BookItem needs review badge", () => {
  it("shows badge when a main file has reviewed=false", () => {
    const book = makeBook({
      files: [
        {
          id: 10,
          file_role: FileRoleMain,
          file_type: "epub",
          reviewed: false,
        } as never,
      ],
    });
    render(wrap(<BookItem book={book} libraryId="1" />));
    expect(screen.getByText("Needs review")).toBeInTheDocument();
  });

  it("hides badge when all main files are reviewed", () => {
    const book = makeBook({
      files: [
        {
          id: 10,
          file_role: FileRoleMain,
          file_type: "epub",
          reviewed: true,
        } as never,
      ],
    });
    render(wrap(<BookItem book={book} libraryId="1" />));
    expect(screen.queryByText("Needs review")).not.toBeInTheDocument();
  });

  it("hides badge when there are no main files", () => {
    const book = makeBook({
      files: [
        {
          id: 10,
          file_role: FileRoleSupplement,
          file_type: "epub",
          reviewed: false,
        } as never,
      ],
    });
    render(wrap(<BookItem book={book} libraryId="1" />));
    expect(screen.queryByText("Needs review")).not.toBeInTheDocument();
  });

  it("hides badge when book has no files", () => {
    const book = makeBook({ files: [] });
    render(wrap(<BookItem book={book} libraryId="1" />));
    expect(screen.queryByText("Needs review")).not.toBeInTheDocument();
  });
});

describe("BookItem write controls", () => {
  it("shows the actions menu and Add to list for a user with Books Write", () => {
    render(wrap(<BookItem book={makeBook()} libraryId="1" />));
    expect(screen.getByTitle("Add to list")).toBeInTheDocument();
    expect(screen.getByLabelText("Book actions")).toBeInTheDocument();
  });

  it("hides the actions menu but keeps Add to list for a read-only user", () => {
    setAuth({ permissions: READS });
    render(wrap(<BookItem book={makeBook()} libraryId="1" />));
    expect(screen.getByTitle("Add to list")).toBeInTheDocument();
    expect(screen.queryByLabelText("Book actions")).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Test Book/ })).toHaveAttribute(
      "href",
      "/libraries/1/books/1",
    );
  });
});

describe("BookItem cover", () => {
  it("keys the cover URL on the book's cover_cache_key", () => {
    const book = makeBook({ cover_cache_key: "10-1704067200" });
    render(wrap(<BookItem book={book} libraryId="1" />));
    expect(screen.getByAltText("Test Book Cover")).toHaveAttribute(
      "src",
      "/api/books/1/cover?v=10-1704067200&size=512&aspect=book&r=2",
    );
  });

  it("asks for no cover when the book has none", () => {
    render(
      wrap(<BookItem book={makeBook({ cover_cache_key: "" })} libraryId="1" />),
    );
    expect(screen.queryByAltText("Test Book Cover")).toBeNull();
  });
});

describe("BookItem selection mode", () => {
  it("toggles selection from the keyboard and announces the selected state", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const onSelect = vi.fn();
    const book = makeBook();
    const { rerender } = render(
      wrap(
        <BookItem
          book={book}
          isSelected={false}
          isSelectionMode
          libraryId="1"
          onSelect={onSelect}
        />,
      ),
    );

    const toggle = screen.getByRole("button", { name: "Select Test Book" });
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    await user.tab();
    expect(toggle).toHaveFocus();
    await user.keyboard(" ");
    expect(onSelect).toHaveBeenCalledTimes(1);

    rerender(
      wrap(
        <BookItem
          book={book}
          isSelected
          isSelectionMode
          libraryId="1"
          onSelect={onSelect}
        />,
      ),
    );
    expect(
      screen.getByRole("button", { name: "Select Test Book" }),
    ).toHaveAttribute("aria-pressed", "true");
  });

  it("doesn't select the text between books on a shift-click", () => {
    render(
      wrap(
        <BookItem
          book={makeBook()}
          isSelectionMode
          libraryId="1"
          onShiftSelect={vi.fn()}
        />,
      ),
    );
    const card = screen.getByRole("button", { name: "Select Test Book" });
    // A prevented mousedown keeps the browser from extending the selection.
    expect(fireEvent.mouseDown(card, { shiftKey: true })).toBe(false);
    expect(fireEvent.mouseDown(card)).toBe(true);
  });
});

describe("BookItem reading status bookmark", () => {
  it.each([
    ["currently_reading", "Currently Reading"],
    ["paused", "Paused"],
    ["to_read", "To Read"],
    ["read", "Read"],
    ["did_not_finish", "Did Not Finish"],
  ] as const)("marks a %s book with its bookmark", (status, label) => {
    render(
      wrap(
        <BookItem book={makeBook({ reading_status: status })} libraryId="1" />,
      ),
    );
    const bookmark = screen.getByRole("img", { name: label });
    expect(bookmark).toHaveAttribute("data-status", status);
    // A bookmark, not a text badge that reads like "Needs review".
    expect(screen.queryByText(label)).not.toBeInTheDocument();
  });

  it("shows no bookmark without a status", () => {
    render(wrap(<BookItem book={makeBook()} libraryId="1" />));
    expect(
      screen.queryByRole("img", {
        name: /^(Currently Reading|Paused|To Read|Read|Did Not Finish)$/,
      }),
    ).not.toBeInTheDocument();
  });

  it("gives way to the selection checkbox in selection mode", () => {
    render(
      wrap(
        <BookItem
          book={makeBook({ reading_status: "read" })}
          isSelectionMode
          libraryId="1"
        />,
      ),
    );
    expect(screen.queryByRole("img", { name: "Read" })).not.toBeInTheDocument();
  });
});

describe("BookItem last read", () => {
  const instant = new Date(2026, 10, 15, 12).toISOString();
  const book = {
    id: 7,
    library_id: 3,
    title: "Dune",
    reading_status: "currently_reading",
    last_read_at: instant,
    reading_progress: 0.94,
  } as Book;

  beforeEach(() => vi.setSystemTime(new Date(2026, 10, 20, 12)));

  it("shows the day, with the full time on hover, when asked to", async () => {
    render(wrap(<BookItem book={book} libraryId="3" showLastRead />));

    await userEvent
      .setup({ advanceTimers: vi.advanceTimersByTime })
      .hover(screen.getByText("Last read 5 days ago"));
    act(() => vi.advanceTimersByTime(800));
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      formatDateTime(instant),
    );
  });

  it("shows only the day for listening imported from Audible", () => {
    render(
      wrap(
        <BookItem
          book={{ ...book, last_read_day: "2026-11-15" }}
          libraryId="3"
          showLastRead
        />,
      ),
    );

    expect(screen.getByText("Last read 5 days ago")).toBeInTheDocument();
    expect(screen.getByText(formatDate("2026-11-15"))).toHaveClass("sr-only");
    expect(screen.queryByText(formatDateTime(instant))).not.toBeInTheDocument();
  });

  it("leaves it out everywhere else", () => {
    render(wrap(<BookItem book={book} libraryId="3" />));

    expect(screen.queryByText(/Last read/)).not.toBeInTheDocument();
  });

  it("opens the book's page from the cover and title alike", () => {
    render(wrap(<BookItem book={book} libraryId="3" showLastRead />));

    const links = screen
      .getAllByRole("link")
      .filter((link) => link.getAttribute("href")?.includes("/books/7"));
    expect(links).toHaveLength(1);
    expect(links[0]).toHaveAttribute("href", "/libraries/3/books/7");
  });

  it("keeps the progress bar off the cover", () => {
    render(wrap(<BookItem book={book} libraryId="3" />));

    expect(screen.getByRole("progressbar").className).toContain("top-full");
  });
});

describe("BookItem rating badge", () => {
  it("shows the signed-in user's Rating", () => {
    render(wrap(<BookItem book={makeBook({ rating: 4.25 })} libraryId="1" />));
    expect(screen.getByLabelText("Rated 4.25 stars")).toHaveTextContent("4.25");
  });

  it("shows no rating badge when unrated", () => {
    render(wrap(<BookItem book={makeBook()} libraryId="1" />));
    expect(screen.queryByLabelText(/^Rated/)).not.toBeInTheDocument();
  });

  it("stays in selection mode, away from the checkbox", () => {
    render(
      wrap(
        <BookItem
          book={makeBook({ rating: 4 })}
          isSelectionMode
          libraryId="1"
        />,
      ),
    );
    expect(screen.getByLabelText("Rated 4 stars")).toBeInTheDocument();
  });

  describe("reading progress", () => {
    it("shows how far through the book the reader is below the cover", () => {
      render(
        wrap(
          <BookItem
            book={makeBook({ reading_progress: 0.62 })}
            libraryId="1"
          />,
        ),
      );

      const bar = screen.getByRole("progressbar", { name: "62% through" });
      expect(bar).toHaveAttribute("aria-valuenow", "62");
    });

    it("puts the percentage on the bookmark of a book being read", () => {
      render(
        wrap(
          <BookItem
            book={makeBook({
              reading_status: "currently_reading",
              reading_progress: 0.62,
            })}
            libraryId="1"
          />,
        ),
      );

      expect(
        screen.getByRole("img", { name: "Currently Reading, 62% through" }),
      ).toHaveTextContent("62%");
    });

    it("shows an empty bar for a book just started", () => {
      render(
        wrap(
          <BookItem book={makeBook({ reading_progress: 0 })} libraryId="1" />,
        ),
      );

      expect(
        screen.getByRole("progressbar", { name: "0% through" }),
      ).toHaveAttribute("aria-valuenow", "0");
    });

    it("shows no bar without progress", () => {
      render(wrap(<BookItem book={makeBook()} libraryId="1" />));

      expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    });
  });
});
