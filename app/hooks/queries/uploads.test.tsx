import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  invalidateCurrentUpload,
  useAddUploadBooks,
  useCurrentUpload,
} from "@/hooks/queries/uploads";
import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type { UploadBookStatus, UploadResponse } from "@/types";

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
    },
  ],
  files: [],
  audiobooks: [],
  book_id: null,
  library_books: [],
  matches: [],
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
      result.current.add.mutate();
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
