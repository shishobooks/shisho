import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  invalidateCurrentUpload,
  useAddUploadBooks,
  useCurrentUpload,
  useEndUploadReview,
  useSkipUploadMatches,
  useStartUploadReview,
  useUploadBookPreview,
  useUploadMatches,
  useUploadMatchResults,
} from "@/hooks/queries/uploads";
import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type {
  MatchSearch,
  UploadBookStatus,
  UploadMatchResponse,
  UploadResponse,
} from "@/types";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const uploadWith = (status: UploadBookStatus): UploadResponse => ({
  id: 1,
  created_at: "",
  updated_at: "",
  revision: 2,
  finished_at: null,
  library_id: 1,
  library_path_id: 1,
  books: [
    {
      id: 1,
      title: "Dune",
      authors: [],
      status,
      library_id: 1,
      library_path_id: 1,
      error: null,
      book_id: status === "added" ? 9 : null,
      target_book_id: null,
      match_book_id: null,
      answer: null,
      question: null,
      asking: false,
      left_out: false,
      converting: false,
      blocked: null,
      addable: status === "review",
      target_lost: false,
      takes_copies: status === "review",
      metadata: "identify",
      details_file_id: null,
      details_order: [],
    },
  ],
  files: [],
  audiobooks: [],
  book_id: null,
  library_books: [],
  reviewing: false,
  matches_skipped: false,
  outcomes: [],
  review_ready: false,
  needs_review: false,
  metadata: "identify",
  questions_left: 0,
  pending: status !== "added",
  complete: status === "added",
});

describe("Upload changes", () => {
  beforeEach(() => {
    setAuth({ permissions: ["uploads:write"] });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("shows what the server said while a change was on its way, not the change's older answer", async () => {
    // The server adds the Book, and says so, before the answer to Add
    // arrives.
    let server = uploadWith("review");
    let answerAdd: (() => void) | undefined;
    vi.spyOn(API, "request").mockImplementation(async (method, path) => {
      if (method === "GET" && path === "/uploads/current") return server;
      if (path === "/uploads/current/add") {
        const queued = uploadWith("queued");
        await new Promise<void>((resolve) => {
          answerAdd = resolve;
        });
        return queued;
      }
      throw new Error(`unexpected ${method} ${path}`);
    });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result } = renderHook(
      () => ({ current: useCurrentUpload(), add: useAddUploadBooks() }),
      { wrapper },
    );
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(result.current.current.data?.books[0].status).toBe("review");

    await act(async () => {
      result.current.add.mutate([]);
      await vi.advanceTimersByTimeAsync(10);
    });
    server = uploadWith("added");
    await act(async () => {
      void invalidateCurrentUpload(client);
      await vi.advanceTimersByTimeAsync(10);
      answerAdd?.();
      await vi.advanceTimersByTimeAsync(10);
    });

    expect(result.current.current.data?.books[0].status).toBe("added");
  });
});

describe("Searching again for an Upload's match", () => {
  beforeEach(() => {
    setAuth({ permissions: ["uploads:write", "books:read", "books:write"] });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("searches for what was asked, though an earlier search had the same run", async () => {
    const asked: string[] = [];
    vi.spyOn(API, "request").mockImplementation(async (method, path, body) => {
      if (method === "POST" && path === "/uploads/current/matches/5/search") {
        const { query } = body as MatchSearch;
        asked.push(query);
        return { results: [], total_plugins: 1, query };
      }
      throw new Error(`unexpected ${method} ${path}`);
    });
    // As the app has it: a query keeps its answer until told otherwise.
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const match = {
      upload_file_id: 5,
      library_id: 1,
      updated_at: "",
      results: { results: [], total_plugins: 1 },
    } as unknown as UploadMatchResponse;
    const { rerender } = renderHook(
      ({ search, m }: { search: MatchSearch; m: UploadMatchResponse }) =>
        useUploadMatchResults(m, search, 1),
      { wrapper, initialProps: { search: { query: "Dune" }, m: match } },
    );
    await act(() => vi.advanceTimersByTimeAsync(10));

    // Identify closed and opened again counts its runs from the start.
    rerender({ search: { query: "Foundation" }, m: match });
    await act(() => vi.advanceTimersByTimeAsync(10));
    // And the same search for a Book moved to another library searches
    // that library's plugins.
    rerender({
      search: { query: "Foundation" },
      m: { ...match, library_id: 2 },
    });
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(asked).toEqual(["Dune", "Foundation", "Foundation"]);
  });
});

describe("The review's Book previews", () => {
  beforeEach(() => {
    setAuth({ permissions: ["uploads:write", "books:read", "books:write"] });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("are asked for again only when the user changed the Upload", async () => {
    let server: UploadResponse = {
      ...uploadWith("review"),
      reviewing: true,
    };
    let previews = 0;
    vi.spyOn(API, "request").mockImplementation(async (method, path) => {
      if (method === "GET" && path === "/uploads/current") return server;
      if (method === "GET" && path === "/uploads/current/books/1/preview") {
        previews++;
        return { id: 0, title: "Dune", files: [] };
      }
      throw new Error(`unexpected ${method} ${path}`);
    });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    renderHook(() => [useCurrentUpload(), useUploadBookPreview(1)], {
      wrapper,
    });
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(previews).toBe(1);

    // A search found something: the Upload is as it was.
    await act(async () => {
      void invalidateCurrentUpload(client);
      await vi.advanceTimersByTimeAsync(10);
    });
    expect(previews).toBe(1);

    // Another tab kept a match, which counts a revision and changes no
    // Book.
    server = { ...server, revision: server.revision + 1 };
    await act(async () => {
      void invalidateCurrentUpload(client);
      await vi.advanceTimersByTimeAsync(10);
    });
    expect(previews).toBe(1);

    // Another tab changed a Book.
    server = {
      ...server,
      revision: server.revision + 1,
      books: server.books.map((b) => ({ ...b, title: "Children of Dune" })),
    };
    await act(async () => {
      void invalidateCurrentUpload(client);
      await vi.advanceTimersByTimeAsync(10);
    });
    expect(previews).toBe(2);
  });

  it("are kept going back to the files and on to the review when nothing changed", async () => {
    let server: UploadResponse = {
      ...uploadWith("review"),
      reviewing: true,
    };
    let previews = 0;
    vi.spyOn(API, "request").mockImplementation(async (method, path) => {
      if (method === "GET" && path === "/uploads/current") return server;
      if (method === "GET" && path === "/uploads/current/books/1/preview") {
        previews++;
        return { id: 0, title: "Dune", files: [] };
      }
      if (method === "POST" && path === "/uploads/current/arrange") {
        server = { ...server, revision: server.revision + 1, reviewing: false };
        return server;
      }
      if (method === "POST" && path === "/uploads/current/review") {
        server = { ...server, revision: server.revision + 1, reviewing: true };
        return server;
      }
      throw new Error(`unexpected ${method} ${path}`);
    });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result } = renderHook(
      () => ({
        current: useCurrentUpload(),
        preview: useUploadBookPreview(1),
        back: useEndUploadReview(),
        review: useStartUploadReview(),
      }),
      { wrapper },
    );
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(previews).toBe(1);

    await act(async () => {
      await result.current.back.mutateAsync();
      await result.current.review.mutateAsync();
      await vi.advanceTimersByTimeAsync(10);
    });
    expect(result.current.preview.data?.title).toBe("Dune");
    expect(previews).toBe(1);
  });

  it("has the matches current before a change in the review settles", async () => {
    let server: UploadResponse = {
      ...uploadWith("review"),
      reviewing: true,
    };
    let matchLists = 0;
    vi.spyOn(API, "request").mockImplementation(async (method, path) => {
      if (method === "GET" && path === "/uploads/current") return server;
      if (method === "GET" && path === "/uploads/current/matches") {
        matchLists++;
        return [];
      }
      if (method === "POST" && path === "/uploads/current/matches/skip") {
        server = { ...server, revision: server.revision + 1 };
        return server;
      }
      throw new Error(`unexpected ${method} ${path}`);
    });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result } = renderHook(
      () => ({
        current: useCurrentUpload(),
        matches: useUploadMatches(),
        skip: useSkipUploadMatches(),
      }),
      { wrapper },
    );
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(matchLists).toBe(1);

    // A change can drop or start over a match, which an Add queued after
    // it works out its matches from.
    await act(async () => {
      await result.current.skip.mutateAsync(true);
    });
    expect(matchLists).toBe(2);
  });

  it("asks for the matches again when the server said they changed while the first answer was on its way", async () => {
    const server: UploadResponse = { ...uploadWith("review"), reviewing: true };
    let matchLists = 0;
    let answerFirst: (() => void) | undefined;
    vi.spyOn(API, "request").mockImplementation(async (method, path) => {
      if (method === "GET" && path === "/uploads/current") return server;
      if (method === "GET" && path === "/uploads/current/matches") {
        matchLists++;
        if (matchLists === 1) {
          await new Promise<void>((resolve) => {
            answerFirst = resolve;
          });
        }
        return [];
      }
      throw new Error(`unexpected ${method} ${path}`);
    });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    renderHook(() => [useCurrentUpload(), useUploadMatches()], { wrapper });
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(matchLists).toBe(1);

    // A search finished before the first answer arrived.
    await act(async () => {
      void invalidateCurrentUpload(client);
      await vi.advanceTimersByTimeAsync(10);
      answerFirst?.();
      await vi.advanceTimersByTimeAsync(10);
    });
    expect(matchLists).toBe(2);
  });
});
