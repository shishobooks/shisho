import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeAll, describe, expect, it, vi } from "vitest";

import { API, ShishoAPIError } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import { mockCoverDimensions } from "@/testing/coverDimensions";
import type { SeriesResponse } from "@/types";

import SeriesList, { SeriesCard } from "./SeriesList";

mockCoverDimensions();

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

vi.mock("@/components/library/LibraryLayout", () => ({
  default: ({ children }: { children: ReactNode }) => <>{children}</>,
}));

beforeAll(() => {
  window.matchMedia = vi.fn(() => ({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  })) as unknown as typeof window.matchMedia;
});

const series = {
  id: 3,
  name: "Saga",
  library_id: 1,
  book_count: 2,
  cover_cache_key: "12-1704067200",
} as SeriesResponse;

describe("SeriesCard", () => {
  it("keys the cover URL on the series' cover_cache_key", () => {
    render(
      <MemoryRouter>
        <SeriesCard
          aspectClass="aspect-[2/3]"
          isAudiobook={false}
          libraryId="1"
          seriesItem={series}
        />
      </MemoryRouter>,
    );

    expect(screen.getByAltText("Saga Cover")).toHaveAttribute(
      "src",
      "/api/series/3/cover?v=12-1704067200&size=512&aspect=book&r=2",
    );
  });

  it("asks for no cover when the series has none", () => {
    render(
      <MemoryRouter>
        <SeriesCard
          aspectClass="aspect-[2/3]"
          isAudiobook={false}
          libraryId="1"
          seriesItem={{ ...series, cover_cache_key: "" }}
        />
      </MemoryRouter>,
    );

    expect(screen.queryByAltText("Saga Cover")).toBeNull();
  });
});

describe("SeriesList search failure", () => {
  it("reports a failed search after the unfiltered list loaded", async () => {
    setAuth({ permissions: ["books:read", "series:read"] });
    // The unfiltered list loads; any search fails.
    vi.spyOn(API, "request").mockImplementation(
      async (_method, path, _payload, query) => {
        if (path === "/settings/user") return { gallery_size: "m" };
        if (path === "/user/libraries") return [];
        if (path === "/series" && (query as { search?: string })?.search) {
          throw new ShishoAPIError(
            "Internal Server Error",
            "internal_server_error",
            500,
          );
        }
        return { items: [], total: 0 };
      },
    );
    const user = userEvent.setup();
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <MemoryRouter initialEntries={["/libraries/1/series"]}>
          <Routes>
            <Route
              element={<SeriesList />}
              path="/libraries/:libraryId/series"
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    expect(await screen.findByText("No series yet")).toBeInTheDocument();

    await user.type(screen.getByPlaceholderText("Search series..."), "zzz");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /^Failed to load series/,
    );
  });
});

describe("SeriesList sort", () => {
  it("sends the sort from the URL to the API", async () => {
    setAuth({ permissions: ["books:read", "series:read"] });
    const request = vi
      .spyOn(API, "request")
      .mockImplementation(async (_method, path) => {
        if (path === "/settings/user") return { gallery_size: "m" };
        if (path === "/user/libraries") return [];
        return { items: [], total: 0 };
      });
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <MemoryRouter
          initialEntries={["/libraries/1/series?sort=book_count:desc"]}
        >
          <Routes>
            <Route
              element={<SeriesList />}
              path="/libraries/:libraryId/series"
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByText("Sorted by:")).toBeInTheDocument();
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "GET",
        "/series",
        null,
        expect.objectContaining({ sort: "book_count:desc" }),
        expect.anything(),
      ),
    );
  });
});
