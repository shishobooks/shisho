import { useQuery, type UseQueryOptions } from "@tanstack/react-query";

import { API, ShishoAPIError } from "@/libraries/api";
import { STALE_AFTER_ANY_EDIT } from "@/libraries/query-client";
import type { GlobalSearchQuery, GlobalSearchResponse } from "@/types";

import { useRequires } from "./permissions";

export enum QueryKey {
  GlobalSearch = "GlobalSearch",
}

export const useGlobalSearch = (
  query: GlobalSearchQuery,
  options: Omit<
    UseQueryOptions<GlobalSearchResponse, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<GlobalSearchResponse, ShishoAPIError>({
    ...options,
    enabled: useRequires(
      "books:read",
      options.enabled ?? Boolean(query.q && query.library_id),
    ),
    queryKey: [QueryKey.GlobalSearch, query],
    // Its results and their counts come from books, series, people, genres,
    // tags, and publishers, which many edits change.
    meta: STALE_AFTER_ANY_EDIT,
    queryFn: ({ signal }) => {
      return API.request("GET", "/search", null, query, signal);
    },
  });
};
