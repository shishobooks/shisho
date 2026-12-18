import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import React from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type { Permission } from "@/utils/permissions";

import {
  QueryKey,
  useAllPluginOrders,
  usePluginSearch,
  useReloadPlugin,
  useUninstallPlugin,
  useUpdatePlugin,
  useUpdatePluginVersion,
  type PluginSearchParams,
} from "./plugins";
import { PluginSearchQueryKey } from "./pluginSearch";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

// Mock the API layer so the mutation completes without a real HTTP call.
vi.mock("@/libraries/api", async () => {
  const actual = await vi.importActual<object>("@/libraries/api");
  return {
    ...actual,
    API: {
      request: vi.fn().mockResolvedValue(undefined),
    },
  };
});

const makeWrapper = (client: QueryClient) => {
  const Wrapper = ({ children }: { children: React.ReactNode }) =>
    React.createElement(QueryClientProvider, { client }, children);
  return Wrapper;
};

describe("useUninstallPlugin", () => {
  // AdvancedOrderSection reads from [PluginOrder, <hookType>] and
  // LibraryPluginsTab reads from [LibraryPluginOrder, libraryId, hookType].
  // Both caches must be invalidated on uninstall so the removed plugin stops
  // appearing — otherwise the order lists keep showing a now-gone plugin.
  it("invalidates plugin order queries (global and library-scoped) on success", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });

    // Seed caches so we can detect invalidation via state.isInvalidated.
    client.setQueryData([QueryKey.PluginOrder, "metadataEnricher"], []);
    client.setQueryData(
      [QueryKey.LibraryPluginOrder, "lib-1", "metadataEnricher"],
      { customized: false, plugins: [] },
    );

    const { result } = renderHook(() => useUninstallPlugin(), {
      wrapper: makeWrapper(client),
    });

    await act(async () => {
      await result.current.mutateAsync({ scope: "shisho", id: "test" });
    });

    await waitFor(() => {
      const globalOrder = client.getQueryState([
        QueryKey.PluginOrder,
        "metadataEnricher",
      ]);
      expect(globalOrder?.isInvalidated).toBe(true);
    });

    const libraryOrder = client.getQueryState([
      QueryKey.LibraryPluginOrder,
      "lib-1",
      "metadataEnricher",
    ]);
    expect(libraryOrder?.isInvalidated).toBe(true);
  });

  it("does not invalidate unrelated library-scoped queries", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });

    // Unrelated library-scoped queries, e.g. a library's books and settings,
    // must not refetch on every uninstall.
    client.setQueryData(["libraries", "lib-1", "books"], []);
    client.setQueryData(["libraries", "lib-1", "settings"], {});

    const { result } = renderHook(() => useUninstallPlugin(), {
      wrapper: makeWrapper(client),
    });

    await act(async () => {
      await result.current.mutateAsync({ scope: "shisho", id: "test" });
    });

    expect(
      client.getQueryState(["libraries", "lib-1", "books"])?.isInvalidated,
    ).toBe(false);
    expect(
      client.getQueryState(["libraries", "lib-1", "settings"])?.isInvalidated,
    ).toBe(false);
  });
});

describe("useUpdatePlugin", () => {
  // The config endpoint returns an empty schema while the plugin runtime is
  // unloaded (i.e. while disabled). Enabling the plugin loads the runtime and
  // the schema becomes available, so the cached PluginConfig must be
  // invalidated — otherwise the config form stays empty until manual reload.
  it("invalidates PluginConfig on success so the config form refetches after enable/disable", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    client.setQueryData([QueryKey.PluginConfig, "shisho", "test"], {
      schema: {},
      values: {},
      declaredFields: [],
      fieldSettings: {},
      confidence_threshold: null,
    });

    const { result } = renderHook(() => useUpdatePlugin(), {
      wrapper: makeWrapper(client),
    });

    await act(async () => {
      await result.current.mutateAsync({
        id: "test",
        payload: { enabled: true },
        scope: "shisho",
      });
    });

    await waitFor(() => {
      expect(
        client.getQueryState([QueryKey.PluginConfig, "shisho", "test"])
          ?.isInvalidated,
      ).toBe(true);
    });
  });

  // LoadPlugin (called when transitioning to enabled) registers the plugin's
  // identifier types and appends the plugin to each hook's order. The first
  // time a plugin is enabled the identifier dropdowns and the hook-order
  // pages must refetch to pick those up.
  it("invalidates PluginIdentifierTypes and plugin orders (global and library-scoped) on success", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    client.setQueryData([QueryKey.PluginIdentifierTypes], []);
    client.setQueryData([QueryKey.PluginOrder, "metadataEnricher"], []);
    client.setQueryData(
      [QueryKey.LibraryPluginOrder, "lib-1", "metadataEnricher"],
      { customized: false, plugins: [] },
    );
    // Sanity guard: an unrelated library-scoped query must NOT be swept up.
    client.setQueryData(["libraries", "lib-1", "books"], []);

    const { result } = renderHook(() => useUpdatePlugin(), {
      wrapper: makeWrapper(client),
    });

    await act(async () => {
      await result.current.mutateAsync({
        id: "test",
        payload: { enabled: true },
        scope: "shisho",
      });
    });

    await waitFor(() => {
      expect(
        client.getQueryState([QueryKey.PluginIdentifierTypes])?.isInvalidated,
      ).toBe(true);
    });
    expect(
      client.getQueryState([QueryKey.PluginOrder, "metadataEnricher"])
        ?.isInvalidated,
    ).toBe(true);
    expect(
      client.getQueryState([
        QueryKey.LibraryPluginOrder,
        "lib-1",
        "metadataEnricher",
      ])?.isInvalidated,
    ).toBe(true);
    expect(
      client.getQueryState(["libraries", "lib-1", "books"])?.isInvalidated,
    ).toBe(false);
  });

  // A failed enable still mutates server state (the plugin row gets
  // Malfunctioned + load_error persisted), so the detail page needs the
  // installed-plugins query refetched on error too — otherwise the error
  // alert doesn't appear until the user reloads.
  it("invalidates PluginsInstalled when the mutation fails", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    client.setQueryData([QueryKey.PluginsInstalled], []);

    vi.mocked(API.request).mockRejectedValueOnce(new Error("422"));

    const { result } = renderHook(() => useUpdatePlugin(), {
      wrapper: makeWrapper(client),
    });

    await act(async () => {
      await result.current
        .mutateAsync({
          id: "test",
          payload: { enabled: true },
          scope: "shisho",
        })
        .catch(() => undefined);
    });

    await waitFor(() => {
      expect(
        client.getQueryState([QueryKey.PluginsInstalled])?.isInvalidated,
      ).toBe(true);
    });
  });
});

// Updating a plugin or reloading it from disk loads another version, whose
// settings, identifier types, hook order, and manifest can all differ from
// the one the page has cached.
describe.each([
  ["useUpdatePluginVersion", useUpdatePluginVersion],
  ["useReloadPlugin", useReloadPlugin],
] as const)("%s", (_name, useLoadVersion) => {
  it("invalidates every query that reads the loaded version", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const keys = [
      [QueryKey.PluginsInstalled],
      [QueryKey.PluginConfig, "shisho", "test"],
      [QueryKey.PluginIdentifierTypes],
      [QueryKey.PluginOrder, "metadataEnricher"],
      [QueryKey.LibraryPluginOrder, "lib-1", "metadataEnricher"],
      [QueryKey.PluginManifest, "shisho", "test"],
    ];
    for (const key of keys) {
      client.setQueryData(key, {});
    }

    const { result } = renderHook(() => useLoadVersion(), {
      wrapper: makeWrapper(client),
    });
    await act(async () => {
      await result.current.mutateAsync({ scope: "shisho", id: "test" });
    });

    for (const key of keys) {
      expect(client.getQueryState(key)?.isInvalidated, String(key[0])).toBe(
        true,
      );
    }
  });
});

describe("useReloadPlugin", () => {
  // A reload that fails to load keeps the previous version running, so
  // only the stored error changes. Refetching the settings would reset a
  // settings form the admin is editing for nothing.
  it("refreshes only the installed list when the reload fails", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    client.setQueryData([QueryKey.PluginsInstalled], []);
    client.setQueryData([QueryKey.PluginConfig, "shisho", "test"], {});
    vi.mocked(API.request).mockRejectedValueOnce(new Error("422"));

    const { result } = renderHook(() => useReloadPlugin(), {
      wrapper: makeWrapper(client),
    });
    await act(async () => {
      await result.current
        .mutateAsync({ scope: "shisho", id: "test" })
        .catch(() => undefined);
    });

    await waitFor(() => {
      expect(
        client.getQueryState([QueryKey.PluginsInstalled])?.isInvalidated,
      ).toBe(true);
    });
    expect(
      client.getQueryState([QueryKey.PluginConfig, "shisho", "test"])
        ?.isInvalidated,
    ).toBe(false);
  });
});

describe("usePluginSearch", () => {
  beforeEach(() => {
    vi.mocked(API.request).mockClear();
    setAuth({ permissions: ["books:write"] });
  });

  // Search results name the library's entities, so renaming one, or adding
  // or removing an Alias, changes them. Those edits happen on another page,
  // so returning to the book and identifying with the same parameters must
  // search again rather than show the names from before the edit.
  it("searches again after the book page is left and reopened", async () => {
    vi.mocked(API.request).mockResolvedValue({
      results: [],
      total_plugins: 0,
    });
    // The app's defaults: results never go stale on their own.
    const client = new QueryClient({
      defaultOptions: {
        queries: {
          retry: false,
          staleTime: Infinity,
          refetchOnMount: "always",
        },
      },
    });
    const params: PluginSearchParams = { query: "Dune", bookId: 1 };

    const first = renderHook(
      ({ p }: { p: PluginSearchParams | null }) => usePluginSearch(p),
      { initialProps: { p: params }, wrapper: makeWrapper(client) },
    );
    await waitFor(() => expect(first.result.current.isSuccess).toBe(true));
    expect(API.request).toHaveBeenCalledTimes(1);
    first.unmount();
    // Time passes on the other page.
    await waitFor(() =>
      expect(
        client.getQueryState([PluginSearchQueryKey, params, 0]),
      ).toBeUndefined(),
    );

    // The Identify dialog mounts with no search and submits one on open.
    const second = renderHook(
      ({ p }: { p: PluginSearchParams | null }) => usePluginSearch(p),
      {
        initialProps: { p: null as PluginSearchParams | null },
        wrapper: makeWrapper(client),
      },
    );
    second.rerender({ p: { ...params } });

    await waitFor(() => expect(API.request).toHaveBeenCalledTimes(2));
  });
});

describe("useAllPluginOrders", () => {
  // A plugin's page shows its hook order to a Config Read role, which may
  // have no books:read.
  it.each<[Permission]>([["config:read"], ["books:read"]])(
    "loads the order with %s alone",
    async (permission) => {
      setAuth({ permissions: [permission] });
      vi.mocked(API.request).mockResolvedValue([]);
      const client = new QueryClient({
        defaultOptions: { queries: { retry: false } },
      });

      const { result } = renderHook(
        () => useAllPluginOrders(["inputConverter"]),
        { wrapper: makeWrapper(client) },
      );

      await waitFor(() => expect(result.current[0].isSuccess).toBe(true));
      expect(API.request).toHaveBeenCalledWith(
        "GET",
        "/plugins/order/inputConverter",
        null,
        null,
        expect.anything(),
      );
    },
  );

  it("doesn't ask without either", () => {
    setAuth({ permissions: ["users:read"] });
    vi.mocked(API.request).mockClear();
    const client = new QueryClient();

    renderHook(() => useAllPluginOrders(["inputConverter"]), {
      wrapper: makeWrapper(client),
    });

    expect(API.request).not.toHaveBeenCalled();
  });
});
