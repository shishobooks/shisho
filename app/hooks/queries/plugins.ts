import {
  keepPreviousData,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
  type QueryClient,
  type UseQueryOptions,
} from "@tanstack/react-query";

import { QueryKey as BooksQueryKey } from "@/hooks/queries/books";
import { invalidateFileTypeDetection } from "@/hooks/queries/filesystem";
import { QueryKey as GenresQueryKey } from "@/hooks/queries/genres";
import { QueryKey as PeopleQueryKey } from "@/hooks/queries/people";
import { QueryKey as PublishersQueryKey } from "@/hooks/queries/publishers";
import { QueryKey as SeriesQueryKey } from "@/hooks/queries/series";
import { QueryKey as TagsQueryKey } from "@/hooks/queries/tags";
import { useAuth } from "@/hooks/useAuth";
import { API, type ShishoAPIError } from "@/libraries/api";
import type {
  AddPluginRepositoryPayload,
  AvailablePlugin,
  DeletableOriginalsResponse,
  InstallPluginPayload,
  LibraryPluginOrderResponse,
  PluginApplyPayload,
  PluginApplyResponse,
  PluginConfigResponse,
  PluginHookConfig,
  PluginIdentifierType,
  PluginRepository,
  PluginResponse,
  PluginSearchPayload,
  PluginSearchResponse,
  ScanLocalPluginsResponse,
  SetLibraryPluginOrderPayload,
  SetPluginFieldSettingsPayload,
  SetPluginOrderPayload,
  SyncRepositoryResponse,
  UpdatePluginPayload,
} from "@/types";

import { invalidateGettingStarted } from "./gettingStarted";
import { anyOf, useRequires, type Requirement } from "./permissions";
import { PluginSearchQueryKey } from "./pluginSearch";
import { invalidateReadingRecords } from "./reading";
import { invalidateSkippedFiles } from "./skippedFiles";

// Re-export generated types so consumers can import from this module.
// PluginHookConfig is re-exported as PluginOrder for backward compatibility.
// The wire types (AvailablePlugin, PluginSearchResult, ...) are generated
// from Go via tygo and re-exported (aliased) from @/types. Never hand-define
// them here (ADR 0004).
export type {
  AvailablePlugin,
  ConfigField,
  ConfigSchema,
  InstallPluginPayload,
  LibraryPluginOrderPlugin,
  LibraryPluginOrderResponse,
  Plugin,
  PluginApplyPayload,
  PluginApplyResponse,
  PluginCapabilities,
  PluginConfigResponse,
  PluginHookConfig as PluginOrder,
  PluginHookType,
  PluginMode,
  PluginRepository,
  PluginResponse,
  PluginSearchError,
  PluginSearchProvider,
  PluginSearchResponse,
  PluginSearchResult,
  PluginStatus,
  PluginVersion,
  SyncRepositoryResponse,
  UpdatePluginPayload,
} from "@/types";
export {
  PluginStatusActive,
  PluginStatusDisabled,
  PluginStatusMalfunctioned,
  PluginStatusNotSupported,
} from "@/types";

// --- Query Keys ---

export enum QueryKey {
  PluginsInstalled = "PluginsInstalled",
  PluginsAvailable = "PluginsAvailable",
  PluginConfig = "PluginConfig",
  PluginOrder = "PluginOrder",
  PluginRepositories = "PluginRepositories",
  PluginIdentifierTypes = "PluginIdentifierTypes",
  PluginManifest = "PluginManifest",
  LibraryPluginOrder = "LibraryPluginOrder",
  PluginDeletableOriginals = "PluginDeletableOriginals",
}

// --- Queries ---

// The server registers no plugin route in Demo Mode, so every plugin query
// is off there as well as for a role without the route's permission.
function usePluginRouteEnabled<E = boolean>(
  requirement: Requirement,
  enabled: E | true = true,
): E | boolean {
  const { demoMode } = useAuth();
  const permitted = useRequires(requirement, enabled);
  return demoMode ? false : permitted;
}

export const usePluginsInstalled = () => {
  return useQuery<PluginResponse[], ShishoAPIError>({
    enabled: usePluginRouteEnabled("config:read"),
    queryKey: [QueryKey.PluginsInstalled],
    queryFn: ({ signal }) => {
      return API.request("GET", "/plugins/installed", null, null, signal);
    },
  });
};

const CACHED_INDEX_STALE_MS = 10 * 60 * 1000;

// `retry: false` suits a page that offers a way on without the repository,
// rather than keeping the admin waiting through retries. `cached: true`
// reuses an index fetched in the last few minutes instead of asking the
// repositories again on every mount, for a page that only glances at it.
// It isn't kept longer because the server leaves out a repository it can't
// reach, so an index from an outage would hide that repository's plugins.
// `enabled: false` holds the request until the page needs it.
export const usePluginsAvailable = ({
  retry,
  cached = false,
  enabled = true,
}: { retry?: boolean; cached?: boolean; enabled?: boolean } = {}) => {
  const routeEnabled = usePluginRouteEnabled("config:read");
  return useQuery<AvailablePlugin[], ShishoAPIError>({
    ...(retry === undefined ? {} : { retry }),
    ...(cached
      ? { refetchOnMount: true, staleTime: CACHED_INDEX_STALE_MS }
      : {}),
    enabled: routeEnabled && enabled,
    queryKey: [QueryKey.PluginsAvailable],
    queryFn: ({ signal }) => {
      return API.request("GET", "/plugins/available", null, null, signal);
    },
  });
};

// The hook order serves books:read, for the identify dialog, and
// config:read, for a plugin's page and the Order settings.
const PLUGIN_ORDER_LOOKUP = anyOf("books:read", "config:read");

const pluginOrderQuery = (hookType: string, enabled: boolean) => ({
  enabled,
  queryKey: [QueryKey.PluginOrder, hookType],
  queryFn: ({ signal }: { signal: AbortSignal }) => {
    return API.request<PluginHookConfig[]>(
      "GET",
      `/plugins/order/${hookType}`,
      null,
      null,
      signal,
    );
  },
});

export const usePluginOrder = (
  hookType: string,
  options: { enabled?: boolean } = {},
) => {
  const enabled = usePluginRouteEnabled(
    PLUGIN_ORDER_LOOKUP,
    options.enabled ?? true,
  );
  return useQuery<PluginHookConfig[], ShishoAPIError>(
    pluginOrderQuery(hookType, enabled),
  );
};

export const useAllPluginOrders = (hookTypes: string[]) => {
  const enabled = usePluginRouteEnabled(PLUGIN_ORDER_LOOKUP);
  return useQueries({
    queries: hookTypes.map((ht) => pluginOrderQuery(ht, enabled)),
  });
};

export const usePluginConfig = (scope?: string, id?: string) => {
  return useQuery<PluginConfigResponse, ShishoAPIError>({
    enabled: usePluginRouteEnabled("config:read", Boolean(scope && id)),
    queryKey: [QueryKey.PluginConfig, scope, id],
    queryFn: ({ signal }) => {
      return API.request(
        "GET",
        `/plugins/installed/${scope}/${id}/config`,
        null,
        null,
        signal,
      );
    },
  });
};

export const usePluginManifest = (
  scope: string | undefined,
  id: string | undefined,
  options: { enabled?: boolean } = {},
) => {
  return useQuery<unknown, ShishoAPIError>({
    queryKey: [QueryKey.PluginManifest, scope, id],
    enabled: usePluginRouteEnabled(
      "config:read",
      !!scope && !!id && options.enabled !== false,
    ),
    queryFn: ({ signal }) => {
      return API.request<unknown>(
        "GET",
        `/plugins/installed/${scope}/${id}/manifest`,
        null,
        null,
        signal,
      );
    },
  });
};

export const usePluginRepositories = () => {
  return useQuery<PluginRepository[], ShishoAPIError>({
    enabled: usePluginRouteEnabled("config:read"),
    queryKey: [QueryKey.PluginRepositories],
    queryFn: ({ signal }) => {
      return API.request("GET", "/plugins/repositories", null, null, signal);
    },
  });
};

export const usePluginIdentifierTypes = (
  options: Omit<
    UseQueryOptions<PluginIdentifierType[], ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<PluginIdentifierType[], ShishoAPIError>({
    ...options,
    enabled: usePluginRouteEnabled("books:read", options.enabled ?? true),
    queryKey: [QueryKey.PluginIdentifierTypes],
    queryFn: ({ signal }) => {
      return API.request(
        "GET",
        "/plugins/identifier-types",
        null,
        null,
        signal,
      );
    },
  });
};

// --- Mutations ---

export const useInstallPlugin = () => {
  const queryClient = useQueryClient();

  // Resolves to the installed plugin, whose status says whether it loaded.
  return useMutation<PluginResponse, ShishoAPIError, InstallPluginPayload>({
    mutationFn: (payload) => {
      return API.request("POST", "/plugins/installed", payload);
    },
    // Sent even offline, to fail now: an install paused until the connection
    // returns would hold its dialog open, and the plugin, with any settings
    // saved after it, shouldn't arrive later unseen.
    networkMode: "always",
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginsInstalled],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginsAvailable],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginIdentifierTypes],
      });
      // Loading the plugin appends it to each of its hooks' orders, which
      // the plugin page reads to tell whether a metadata enricher is
      // installed.
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginOrder],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.LibraryPluginOrder],
      });
      invalidateFileTypeDetection(queryClient);
      invalidateGettingStarted(queryClient);
    },
  });
};

export const useUninstallPlugin = () => {
  const queryClient = useQueryClient();

  return useMutation<void, ShishoAPIError, { scope: string; id: string }>({
    mutationFn: ({ scope, id }) => {
      return API.request("DELETE", `/plugins/installed/${scope}/${id}`);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginsInstalled],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginsAvailable],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginIdentifierTypes],
      });
      // The backend removes the plugin from every hook's global order, so the
      // AdvancedOrderSection list must refetch; otherwise it keeps showing
      // the now-uninstalled plugin until the user navigates away.
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginOrder],
      });
      // Library-scoped orders (LibraryPluginsTab) change with it too.
      queryClient.invalidateQueries({
        queryKey: [QueryKey.LibraryPluginOrder],
      });
      invalidateFileTypeDetection(queryClient);
      invalidateGettingStarted(queryClient);
      invalidateSkippedFiles(queryClient);
    },
  });
};

// Asks the server now, never from the cache, how many originals the next
// Scans would delete if the plugin's "Delete originals after converting"
// setting were on, for the admin to confirm before turning it on. Callers
// sit behind Config Write, which covers the endpoint's Config Read.
export const fetchDeletableOriginals = (
  queryClient: QueryClient,
  scope: string,
  id: string,
) =>
  queryClient.fetchQuery<DeletableOriginalsResponse, ShishoAPIError>({
    queryKey: [QueryKey.PluginDeletableOriginals, scope, id],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        `/plugins/installed/${scope}/${id}/deletable-originals`,
        null,
        null,
        signal,
      ),
    staleTime: 0,
  });

export const useUpdatePlugin = () => {
  const queryClient = useQueryClient();

  return useMutation<
    void,
    ShishoAPIError,
    { scope: string; id: string; payload: UpdatePluginPayload }
  >({
    mutationFn: ({ scope, id, payload }) => {
      return API.request("PATCH", `/plugins/installed/${scope}/${id}`, payload);
    },
    // Sent even offline, to fail now: a save paused until the connection
    // returns would leave its confirmation stuck open, and a change such as
    // deleting originals shouldn't happen later unseen.
    networkMode: "always",
    // A failed enable still mutates server state (Malfunctioned status +
    // load_error get persisted), so the detail page needs PluginsInstalled
    // refetched on error too; otherwise the error alert doesn't appear
    // until manual reload.
    onError: () => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginsInstalled],
      });
    },
    // PluginConfig: the config endpoint returns an empty schema while the
    // runtime is unloaded, so toggling enabled (or saving config) must
    // reload the form's schema/values. The first time a plugin is enabled,
    // LoadPlugin also registers identifier types and appends the plugin to
    // each hook's order (global + per-library fallback), so those caches
    // need to refetch too. None of these change on a failed enable, so
    // they're scoped to onSuccess.
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginsInstalled],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginConfig],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginIdentifierTypes],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginOrder],
      });
      // Library-scoped orders (LibraryPluginsTab) change with it too.
      queryClient.invalidateQueries({
        queryKey: [QueryKey.LibraryPluginOrder],
      });
      invalidateFileTypeDetection(queryClient);
      // Enabling, disabling, or changing settings changes what is skipped.
      invalidateSkippedFiles(queryClient);
    },
  });
};

// Refreshes everything read from the version of a plugin that is loaded,
// after an update or a reload swaps in another one: its row and
// capabilities, its settings schema, the identifier types and hook order it
// registers, its manifest, the file types it can read, and the files it
// skips.
const invalidateLoadedVersion = (queryClient: QueryClient) => {
  for (const key of [
    QueryKey.PluginsInstalled,
    QueryKey.PluginConfig,
    QueryKey.PluginIdentifierTypes,
    QueryKey.PluginOrder,
    QueryKey.LibraryPluginOrder,
    QueryKey.PluginManifest,
  ]) {
    queryClient.invalidateQueries({ queryKey: [key] });
  }
  invalidateFileTypeDetection(queryClient);
  invalidateSkippedFiles(queryClient);
};

export const useUpdatePluginVersion = () => {
  const queryClient = useQueryClient();

  return useMutation<
    PluginResponse,
    ShishoAPIError,
    { scope: string; id: string }
  >({
    mutationFn: ({ scope, id }) => {
      return API.request<PluginResponse>(
        "POST",
        `/plugins/installed/${scope}/${id}/update`,
      );
    },
    onSuccess: () => invalidateLoadedVersion(queryClient),
  });
};

export const useReloadPlugin = () => {
  const queryClient = useQueryClient();

  return useMutation<
    PluginResponse,
    ShishoAPIError,
    { scope: string; id: string }
  >({
    mutationFn: ({ scope, id }) => {
      return API.request<PluginResponse>(
        "POST",
        `/plugins/installed/${scope}/${id}/reload`,
      );
    },
    onSuccess: () => invalidateLoadedVersion(queryClient),
    // A reload that fails to load is a 422 that stores the error on the
    // plugin and keeps the previous version running, so only the installed
    // list changes.
    onError: () => {
      queryClient.invalidateQueries({ queryKey: [QueryKey.PluginsInstalled] });
    },
  });
};

export const useSetPluginOrder = () => {
  const queryClient = useQueryClient();

  return useMutation<
    void,
    ShishoAPIError,
    { hookType: string; order: SetPluginOrderPayload["order"] }
  >({
    mutationFn: ({ hookType, order }) => {
      const payload: SetPluginOrderPayload = { order };
      return API.request("PUT", `/plugins/order/${hookType}`, payload);
    },
    onSuccess: (_data, variables) => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginOrder, variables.hookType],
      });
      // A Library no longer lists what a converter turned off for it skips.
      invalidateSkippedFiles(queryClient);
    },
  });
};

export const useAddRepository = () => {
  const queryClient = useQueryClient();

  return useMutation<void, ShishoAPIError, AddPluginRepositoryPayload>({
    mutationFn: (payload) => {
      return API.request("POST", "/plugins/repositories", payload);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginRepositories],
      });
    },
  });
};

export const useRemoveRepository = () => {
  const queryClient = useQueryClient();

  return useMutation<void, ShishoAPIError, { scope: string }>({
    mutationFn: ({ scope }) => {
      return API.request("DELETE", `/plugins/repositories/${scope}`);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginRepositories],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginsAvailable],
      });
    },
  });
};

export const useSavePluginConfig = () => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      scope,
      id,
      config,
      confidence_threshold,
      clear_confidence_threshold,
    }: { scope: string; id: string } & Pick<
      UpdatePluginPayload,
      "config" | "confidence_threshold" | "clear_confidence_threshold"
    >) => {
      const payload: UpdatePluginPayload = {
        config,
        confidence_threshold,
        clear_confidence_threshold,
      };
      return API.request<PluginResponse>(
        "PATCH",
        `/plugins/installed/${scope}/${id}`,
        payload,
      );
    },
    onSuccess: (_data, variables) => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginConfig, variables.scope, variables.id],
      });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginsInstalled],
      });
      // New settings offer skipped files again.
      invalidateSkippedFiles(queryClient);
    },
  });
};

export const useSavePluginFieldSettings = () => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      scope,
      id,
      fields,
    }: {
      scope: string;
      id: string;
      fields: SetPluginFieldSettingsPayload["fields"];
    }) => {
      const payload: SetPluginFieldSettingsPayload = { fields };
      return API.request(
        "PUT",
        `/plugins/installed/${scope}/${id}/fields`,
        payload,
      );
    },
    onSuccess: (_data, variables) => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PluginConfig, variables.scope, variables.id],
      });
    },
  });
};

export const useScanPlugins = () => {
  const queryClient = useQueryClient();
  return useMutation<ScanLocalPluginsResponse, ShishoAPIError>({
    mutationFn: () => {
      return API.request<ScanLocalPluginsResponse>("POST", "/plugins/scan");
    },
    // A scan that fails partway may already have added some plugins.
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: [QueryKey.PluginsInstalled] });
    },
  });
};

export const useSyncRepository = () => {
  const queryClient = useQueryClient();

  return useMutation<SyncRepositoryResponse, ShishoAPIError, { scope: string }>(
    {
      mutationFn: ({ scope }) => {
        return API.request<SyncRepositoryResponse>(
          "POST",
          `/plugins/repositories/${scope}/sync`,
        );
      },
      onSuccess: () => {
        queryClient.invalidateQueries({
          queryKey: [QueryKey.PluginRepositories],
        });
        queryClient.invalidateQueries({
          queryKey: [QueryKey.PluginsAvailable],
        });
        queryClient.invalidateQueries({
          queryKey: [QueryKey.PluginsInstalled],
        });
      },
    },
  );
};

// --- Per-Library Plugin Order ---

export const useLibraryPluginOrder = (
  libraryId: string | undefined,
  hookType: string,
) => {
  return useQuery<LibraryPluginOrderResponse, ShishoAPIError>({
    queryKey: [QueryKey.LibraryPluginOrder, libraryId, hookType],
    queryFn: ({ signal }) => {
      return API.request(
        "GET",
        `/libraries/${libraryId}/plugins/order/${hookType}`,
        null,
        null,
        signal,
      );
    },
    enabled: usePluginRouteEnabled("libraries:read", !!libraryId),
  });
};

export const useSetLibraryPluginOrder = () => {
  const queryClient = useQueryClient();
  return useMutation<
    void,
    ShishoAPIError,
    {
      libraryId: string;
      hookType: string;
      plugins: SetLibraryPluginOrderPayload["plugins"];
    }
  >({
    mutationFn: ({ libraryId, hookType, plugins }) => {
      const payload: SetLibraryPluginOrderPayload = { plugins };
      return API.request(
        "PUT",
        `/libraries/${libraryId}/plugins/order/${hookType}`,
        payload,
      );
    },
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.LibraryPluginOrder, variables.libraryId],
      });
      invalidateSkippedFiles(queryClient);
    },
  });
};

export const useResetLibraryPluginOrder = () => {
  const queryClient = useQueryClient();
  return useMutation<
    void,
    ShishoAPIError,
    {
      libraryId: string;
      hookType: string;
    }
  >({
    mutationFn: ({ libraryId, hookType }) => {
      return API.request(
        "DELETE",
        `/libraries/${libraryId}/plugins/order/${hookType}`,
      );
    },
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({
        queryKey: [QueryKey.LibraryPluginOrder, variables.libraryId],
      });
      invalidateSkippedFiles(queryClient);
    },
  });
};

// --- Metadata Search & Apply ---

// PluginSearchParams is the immutable snapshot of a submitted Identify search.
// The dialog holds one of these (distinct from the live input fields) and the
// query is keyed on it, so submitting a new search supersedes any in-flight
// one: TanStack Query aborts the previous query's request (via its signal) and
// the displayed results are always those of the most recently submitted key.
export interface PluginSearchParams {
  query: string;
  bookId: number;
  fileId?: number;
  author?: string;
  identifiers?: Array<{ type: string; value: string }>;
}

// usePluginSearch models the Identify search as a query (not a mutation): the
// backend POST /plugins/search performs no writes to Shisho state (it only
// fans out to plugins), so it's semantically a read. As a query it gets request
// sequencing and an AbortSignal for free (a mutation's mutationFn gets neither
// in TanStack Query v5). The POST method and request payload shape are
// unchanged. `params` is null until a search has been submitted; the query is
// disabled until there's a non-empty query string.
//
// `placeholderData: keepPreviousData` keeps the previous key's results mounted
// while a new search loads, avoiding a dialog resize. Loading/dimming is driven
// off `isFetching` by the caller, not `isPlaceholderData`. `isFetching` is
// true across new-key loads, Retry, and background refetches after an
// invalidation, whereas `isPlaceholderData` misses the latter two.
//
// `run` is part of the key so a caller can make a search with the same
// parameters a new query rather than a refetch of the old one.
/** Searches every metadata plugin Identify would, as Identify does. */
export const searchPlugins = (
  params: PluginSearchParams,
  signal?: AbortSignal,
) => {
  const payload: PluginSearchPayload = {
    query: params.query,
    book_id: params.bookId,
    file_id: params.fileId,
    author: params.author || undefined,
    identifiers: params.identifiers?.length ? params.identifiers : undefined,
  };
  return API.request<PluginSearchResponse>(
    "POST",
    "/plugins/search",
    payload,
    null,
    signal,
  );
};

export const usePluginSearch = (params: PluginSearchParams | null, run = 0) => {
  return useQuery<PluginSearchResponse, ShishoAPIError>({
    enabled: usePluginRouteEnabled(
      "books:write",
      Boolean(params && params.query),
    ),
    queryKey: [PluginSearchQueryKey, params, run],
    // params is non-null here because the query is disabled otherwise.
    queryFn: ({ signal }) =>
      searchPlugins(params as PluginSearchParams, signal),
    placeholderData: keepPreviousData,
    // Results name the library's entities as they were when searched, so a
    // rename or Alias edit makes them stale. The entity mutations invalidate
    // them (invalidatePluginSearch); edits from another tab or user can't,
    // so also drop the results once the dialog unmounts. Reopening the
    // dialog without leaving the page still reuses them.
    gcTime: 0,
  });
};

export const usePluginApply = () => {
  const queryClient = useQueryClient();

  return useMutation<PluginApplyResponse, ShishoAPIError, PluginApplyPayload>({
    mutationFn: (payload) => {
      return API.request<PluginApplyResponse>(
        "POST",
        "/plugins/apply",
        payload,
      );
    },
    onSuccess: async () => {
      // Applied metadata can change the genres, tags, and authors Reading
      // Stats counts finished books by.
      invalidateReadingRecords(queryClient);
      // Apply accepts entity name strings; the server creates new persons,
      // series, publishers, genres, or tags as needed. Invalidate
      // those caches so newly-created entities show up in admin pages and
      // combobox results.
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: [BooksQueryKey.ListBooks],
        }),
        queryClient.invalidateQueries({
          queryKey: [BooksQueryKey.RetrieveBook],
        }),
        queryClient.invalidateQueries({
          queryKey: [PeopleQueryKey.ListPeople],
        }),
        queryClient.invalidateQueries({
          queryKey: [SeriesQueryKey.ListSeries],
        }),
        queryClient.invalidateQueries({
          queryKey: [PublishersQueryKey.ListPublishers],
        }),
        queryClient.invalidateQueries({
          queryKey: [GenresQueryKey.ListGenres],
        }),
        queryClient.invalidateQueries({
          queryKey: [TagsQueryKey.ListTags],
        }),
      ]);
    },
  });
};
