import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import {
  AnnotationColorPink,
  AnnotationKindBookmark,
  AnnotationKindHighlight,
  PlacementExact,
  PlacementNotFound,
  type AnnotationResponse,
  type Book,
  type BookFileAnnotations,
  type File,
} from "@/types";

import BookAnnotations from "./BookAnnotations";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const timestamps = {
  created_at: "2027-01-01T00:00:00Z",
  updated_at: "2027-01-01T00:00:00Z",
};

const annotation = (
  fields: Partial<AnnotationResponse> & { id: number; file_id: number },
): AnnotationResponse => ({
  ...timestamps,
  kind: AnnotationKindBookmark,
  color: null,
  note: null,
  page: null,
  seconds: null,
  text: null,
  chapter: null,
  fraction: null,
  cfi: null,
  placement: null,
  ...fields,
});

const file = (id: number, file_type: string, display_name: string) =>
  ({
    ...timestamps,
    id,
    book_id: 7,
    library_id: 1,
    file_type,
    file_role: "main",
    display_name,
  }) as unknown as File;

const book = {
  ...timestamps,
  id: 7,
  library_id: 1,
  title: "Test Book",
  files: [
    file(41, "epub", "Novel"),
    file(42, "pdf", "Scan"),
    file(43, "m4b", "Audiobook"),
  ],
} as unknown as Book;

const renderSection = async (groups: BookFileAnnotations[]) => {
  const request = vi.spyOn(API, "request").mockResolvedValue(groups);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <BookAnnotations book={book} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return request;
};

beforeEach(() => {
  setAuth({ permissions: ["books:read"] });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("BookAnnotations", () => {
  it("lists each File's annotations under its name, linking into its reader", async () => {
    const request = await renderSection([
      {
        file_id: 41,
        file_type: "epub",
        annotations: [
          annotation({
            id: 1,
            file_id: 41,
            kind: AnnotationKindHighlight,
            color: AnnotationColorPink,
            text: "It was a bright cold day.",
            chapter: "Chapter 1",
            note: "Opening line",
            placement: PlacementExact,
          }),
          annotation({
            id: 4,
            file_id: 41,
            kind: AnnotationKindHighlight,
            color: AnnotationColorPink,
            text: "A passage that changed.",
            placement: PlacementNotFound,
          }),
          annotation({ id: 2, file_id: 41, text: "Later on" }),
        ],
      },
      {
        file_id: 42,
        file_type: "pdf",
        annotations: [annotation({ id: 3, file_id: 42, page: 11 })],
      },
      {
        file_id: 43,
        file_type: "m4b",
        annotations: [annotation({ id: 5, file_id: 43, seconds: 3725 })],
      },
    ]);

    const novel = await screen.findByRole("region", { name: "Novel" });
    expect(request).toHaveBeenCalledWith(
      "GET",
      "/reading/books/7/annotations",
      null,
      null,
      expect.anything(),
    );
    expect(
      screen.getByRole("heading", { name: "Bookmarks and Highlights" }),
    ).toBeInTheDocument();
    const novelItems = within(novel).getAllByRole("listitem");
    expect(novelItems.map((item) => item.textContent)).toEqual([
      "Chapter 1It was a bright cold day.Opening line",
      "Later on…",
      "A passage that changed.Couldn't find this passage",
    ]);
    const highlight = within(novel).getByRole("link", {
      name: /bright cold day/,
    });
    expect(highlight).toHaveAttribute(
      "href",
      "/libraries/1/books/7/files/41/read?annotation=1",
    );
    expect(within(highlight).getByRole("img", { name: "Pink" })).toBeVisible();
    // A passage the reader can't find has nowhere to go.
    expect(
      within(novel).queryByRole("link", { name: /passage that changed/ }),
    ).toBeNull();

    const scan = screen.getByRole("region", { name: "Scan" });
    expect(within(scan).getByRole("link", { name: /Page 12/ })).toHaveAttribute(
      "href",
      "/libraries/1/books/7/files/42/read?annotation=3",
    );

    const audiobook = screen.getByRole("region", { name: "Audiobook" });
    expect(
      within(audiobook).getByRole("link", { name: /1:02:05/ }),
    ).toHaveAttribute("href", "/libraries/1/books/7/files/43/read");
  });

  it("shows nothing when the user has marked nothing in the Book", async () => {
    const request = await renderSection([]);

    await vi.waitFor(() => expect(request).toHaveBeenCalled());
    expect(
      screen.queryByRole("heading", { name: "Bookmarks and Highlights" }),
    ).toBeNull();
  });
});
