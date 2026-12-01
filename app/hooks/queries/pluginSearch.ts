import type { QueryClient } from "@tanstack/react-query";

// Identify's search results name the library's people, series, genres, tags,
// and publishers as they were when searched (the server resolves a plugin's
// names through their Aliases). This lives apart from plugins.ts, which
// imports those entities' query modules, so they can invalidate the results
// without an import cycle.
export const PluginSearchQueryKey = "PluginSearch";

/** Call after renaming, merging, or deleting one of those entities, or
 *  changing its Aliases, so Identify searches again. */
export const invalidatePluginSearch = (queryClient: QueryClient) =>
  queryClient.invalidateQueries({ queryKey: [PluginSearchQueryKey] });
