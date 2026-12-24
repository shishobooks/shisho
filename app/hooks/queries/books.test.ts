import {
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import { renderHook } from "@testing-library/react";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { API, ShishoAPIError } from "@/libraries/api";

import { QueryKey as BookmarksQueryKey } from "./bookmarks";
import {
  useCombineFiles,
  useDeleteFile,
  useReorderTracks,
  useSetFileCoverFromURL,
  useSplitFile,
  useUpdateFile,
  useUploadFileCover,
} from "./books";
import { QueryKey as ChaptersQueryKey } from "./chapters";
import { QueryKey as GenresQueryKey } from "./genres";
import { QueryKey as ReadingQueryKey } from "./reading";
import { QueryKey as SeriesQueryKey } from "./series";
import { QueryKey as TagsQueryKey } from "./tags";

const wrapper = ({ children }: { children: React.ReactNode }) => {
  const client = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  });
  return React.createElement(QueryClientProvider, { client }, children);
};

const cover = () =>
  new File(["cover-bytes"], "cover.jpg", { type: "image/jpeg" });

describe("useUploadFileCover", () => {
  let fetchSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    fetchSpy = vi.spyOn(globalThis, "fetch");
  });

  afterEach(() => {
    fetchSpy.mockRestore();
  });

  it("resolves to the updated file on success", async () => {
    fetchSpy.mockResolvedValue(Response.json({ id: 7 }));

    const { result } = renderHook(() => useUploadFileCover(), { wrapper });

    await expect(
      result.current.mutateAsync({ id: 7, file: cover() }),
    ).resolves.toEqual({ id: 7 });
    expect(fetchSpy).toHaveBeenCalledWith(
      "/api/books/files/7/cover",
      expect.objectContaining({ method: "POST", body: expect.any(FormData) }),
    );
  });

  it("rejects a proxy's non-JSON 413 page with a status-based API error", async () => {
    fetchSpy.mockResolvedValue(
      new Response("<html><body>413 Request Entity Too Large</body></html>", {
        status: 413,
        statusText: "Payload Too Large",
        headers: { "content-type": "text/html" },
      }),
    );

    const { result } = renderHook(() => useUploadFileCover(), { wrapper });
    const error = await result.current
      .mutateAsync({ id: 7, file: cover() })
      .catch((caught: unknown) => caught);

    expect(error).toBeInstanceOf(ShishoAPIError);
    expect(error).toMatchObject({
      message: "Request failed with status 413 (Payload Too Large)",
      code: undefined,
      status: 413,
    });
  });

  it("rejects a Shisho JSON error with its message and code", async () => {
    fetchSpy.mockResolvedValue(
      Response.json(
        {
          error: {
            code: "invalid_cover",
            message: "Cover must be an image",
            status_code: 422,
          },
        },
        { status: 422 },
      ),
    );

    const { result } = renderHook(() => useUploadFileCover(), { wrapper });
    const error = await result.current
      .mutateAsync({ id: 7, file: cover() })
      .catch((caught: unknown) => caught);

    expect(error).toBeInstanceOf(ShishoAPIError);
    expect(error).toMatchObject({
      message: "Cover must be an image",
      code: "invalid_cover",
      status: 422,
    });
  });
});

describe("useUpdateFile", () => {
  let requestSpy: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    requestSpy = vi.spyOn(API, "request").mockResolvedValue({ id: 7 });
  });

  afterEach(() => {
    requestSpy.mockRestore();
  });

  const invalidatedKeys = async (payload: object) => {
    const client = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    });
    const invalidate = vi.spyOn(client, "invalidateQueries");
    const { result } = renderHook(() => useUpdateFile(), {
      wrapper: ({ children }) =>
        React.createElement(QueryClientProvider, { client }, children),
    });
    await result.current.mutateAsync({ id: 7, payload });
    return invalidate.mock.calls.map(([filters]) => filters?.queryKey?.[0]);
  };

  // Promotion scans the File, which can add series, genres, and tags.
  it("refreshes series, genres, and tags when a file becomes a main file", async () => {
    const keys = await invalidatedKeys({ file_role: "main" });
    expect(keys).toEqual(
      expect.arrayContaining([
        SeriesQueryKey.ListSeries,
        GenresQueryKey.ListGenres,
        TagsQueryKey.ListTags,
      ]),
    );
  });

  // Making it a supplement drops its word count, which its sessions' pace
  // comes from.
  it("refreshes the book's reading record", async () => {
    const keys = await invalidatedKeys({ file_role: "supplement" });
    expect(keys).toContain(ReadingQueryKey.BookReading);
  });

  it("leaves series, genres, and tags alone for other edits", async () => {
    const keys = await invalidatedKeys({ name: "Edition" });
    expect(keys).not.toContain(SeriesQueryKey.ListSeries);
    expect(keys).not.toContain(GenresQueryKey.ListGenres);
    expect(keys).not.toContain(TagsQueryKey.ListTags);
  });
});

describe("useDeleteFile", () => {
  // Its sessions lose the length their pace comes from.
  it("refreshes the book's reading record", async () => {
    const requestSpy = vi.spyOn(API, "request").mockResolvedValue({});
    const client = new QueryClient();
    client.setQueryData([ReadingQueryKey.BookReading, 3], { book_id: 3 });
    const { result } = renderHook(() => useDeleteFile(), {
      wrapper: ({ children }) =>
        React.createElement(QueryClientProvider, { client }, children),
    });

    await result.current.mutateAsync(7);

    expect(
      client.getQueryState([ReadingQueryKey.BookReading, 3])?.isInvalidated,
    ).toBe(true);
    requestSpy.mockRestore();
  });
});

describe("useSetFileCoverFromURL", () => {
  it("posts the URL as JSON and resolves to the updated file", async () => {
    const requestSpy = vi.spyOn(API, "request").mockResolvedValue({ id: 7 });

    const { result } = renderHook(() => useSetFileCoverFromURL(), { wrapper });

    await expect(
      result.current.mutateAsync({
        id: 7,
        url: "https://example.com/cover.jpg",
      }),
    ).resolves.toEqual({ id: 7 });
    expect(requestSpy).toHaveBeenCalledWith(
      "POST",
      "/books/files/7/cover-url",
      { url: "https://example.com/cover.jpg" },
      null,
    );
    requestSpy.mockRestore();
  });
});

describe("useReorderTracks", () => {
  let requestSpy: ReturnType<typeof vi.spyOn>;

  afterEach(() => {
    requestSpy.mockRestore();
  });

  const invalidatedOnRefusal = async (status: number) => {
    requestSpy = vi
      .spyOn(API, "request")
      .mockRejectedValue(new ShishoAPIError("Refused", "conflict", status));
    const client = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    });
    const invalidate = vi.spyOn(client, "invalidateQueries");
    const { result } = renderHook(() => useReorderTracks(), {
      wrapper: ({ children }) =>
        React.createElement(QueryClientProvider, { client }, children),
    });
    await expect(
      result.current.mutateAsync({
        fileId: 5,
        payload: { listed_track_ids: [1, 2], track_ids: [2, 1] },
      }),
    ).rejects.toThrow();
    return invalidate.mock.calls.map(([filters]) => filters?.queryKey?.[0]);
  };

  // Someone else regrouped the File, which moved its chapters and Bookmarks
  // too, so a page still showing the old ones would save them back.
  it.each([404, 409, 422])(
    "reloads the File's chapters and Bookmarks when refused with a %i",
    async (status) => {
      const keys = await invalidatedOnRefusal(status);
      expect(keys).toEqual(
        expect.arrayContaining([
          ChaptersQueryKey.FileChapters,
          BookmarksQueryKey.FileBookmarks,
        ]),
      );
    },
  );

  it("reloads nothing for a refusal that changes nothing", async () => {
    expect(await invalidatedOnRefusal(403)).toEqual([]);
  });
});

// Their dialogs can't be closed while they save, so a save paused until the
// connection returns would hold the dialog open.
describe("Split, Combine and Reorder Tracks offline", () => {
  afterEach(() => {
    onlineManager.setOnline(true);
    vi.restoreAllMocks();
  });

  it.each([
    [
      "Split",
      () => {
        const split = useSplitFile();
        return () => split.mutateAsync({ fileId: 5 });
      },
    ],
    [
      "Combine",
      () => {
        const combine = useCombineFiles();
        return () =>
          combine.mutateAsync({ bookId: 7, payload: { file_ids: [1, 2] } });
      },
    ],
    [
      "Reorder Tracks",
      () => {
        const reorder = useReorderTracks();
        return () =>
          reorder.mutateAsync({
            fileId: 5,
            payload: { listed_track_ids: [1, 2], track_ids: [2, 1] },
          });
      },
    ],
  ])("%s fails at once rather than waiting", async (_name, useSave) => {
    const request = vi
      .spyOn(API, "request")
      .mockRejectedValue(new TypeError("Failed to fetch"));
    onlineManager.setOnline(false);
    const { result } = renderHook(useSave, { wrapper });

    await expect(result.current()).rejects.toThrow("Failed to fetch");
    expect(request).toHaveBeenCalled();
  });
});
