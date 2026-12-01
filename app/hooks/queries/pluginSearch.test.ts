import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import React from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { ALL_PERMISSIONS, setAuth } from "@/testing/auth";

import { useDeleteGenre, useMergeGenre, useUpdateGenre } from "./genres";
import { useDeletePerson, useMergePerson, useUpdatePerson } from "./people";
import { usePluginSearch } from "./plugins";
import {
  useDeletePublisher,
  useMergePublisher,
  useUpdatePublisher,
} from "./publishers";
import { useDeleteSeries, useMergeSeries, useUpdateSeries } from "./series";
import { useDeleteTag, useMergeTag, useUpdateTag } from "./tags";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

// Identify's results name the library's entities as they were when searched.
// Renaming, merging, or deleting one, or changing its Aliases, changes what a
// plugin's name resolves to, so each of those edits must search again, even
// while the Identify dialog stays mounted, as it does on a book card.
const mutations: [
  string,
  () => { mutateAsync: (v: never) => unknown },
  object,
][] = [
  ["update person", useUpdatePerson, { personId: 1, payload: {} }],
  ["merge person", useMergePerson, { targetId: 1, sourceId: 2 }],
  ["delete person", useDeletePerson, { personId: 1 }],
  ["update series", useUpdateSeries, { seriesId: 1, payload: {} }],
  ["merge series", useMergeSeries, { targetId: 1, sourceId: 2 }],
  ["delete series", useDeleteSeries, { seriesId: 1 }],
  ["update genre", useUpdateGenre, { genreId: 1, payload: {} }],
  ["merge genre", useMergeGenre, { targetId: 1, sourceId: 2 }],
  ["delete genre", useDeleteGenre, { genreId: 1 }],
  ["update tag", useUpdateTag, { tagId: 1, payload: {} }],
  ["merge tag", useMergeTag, { targetId: 1, sourceId: 2 }],
  ["delete tag", useDeleteTag, { tagId: 1 }],
  ["update publisher", useUpdatePublisher, { publisherId: 1, payload: {} }],
  ["merge publisher", useMergePublisher, { targetId: 1, sourceId: 2 }],
  ["delete publisher", useDeletePublisher, { publisherId: 1 }],
];

describe("Identify search results after entity edits", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    setAuth({ permissions: ALL_PERMISSIONS });
  });

  it.each(mutations)("searches again after %s", async (_, useEdit, vars) => {
    const request = vi
      .spyOn(API, "request")
      .mockImplementation(async (_method, path) =>
        path === "/plugins/search"
          ? { results: [], total_plugins: 0 }
          : { id: 1 },
      );
    const searches = () =>
      request.mock.calls.filter(([, path]) => path === "/plugins/search")
        .length;
    const client = new QueryClient({
      defaultOptions: {
        queries: { retry: false, staleTime: Infinity },
        mutations: { retry: false },
      },
    });

    const { result } = renderHook(
      () => ({
        search: usePluginSearch({ query: "Dune", bookId: 1 }),
        edit: useEdit(),
      }),
      {
        wrapper: ({ children }: { children: React.ReactNode }) =>
          React.createElement(QueryClientProvider, { client }, children),
      },
    );
    await waitFor(() => expect(result.current.search.isSuccess).toBe(true));
    expect(searches()).toBe(1);

    await act(async () => {
      await result.current.edit.mutateAsync(vars as never);
    });

    await waitFor(() => expect(searches()).toBe(2));
  });
});
