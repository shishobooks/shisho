import {
  useMutation,
  useQuery,
  useQueryClient,
  type UseQueryOptions,
} from "@tanstack/react-query";

import { API, ShishoAPIError } from "@/libraries/api";
import type {
  ListSeriesBooksQuery,
  ListSeriesBooksResponse,
  ListSeriesResponse,
  SeriesResponse,
} from "@/types";
import type {
  ListSeriesQuery,
  UpdateSeriesPayload,
} from "@/types/generated/series";

import { QueryKey as BooksQueryKey } from "./books";
import { useRequires } from "./permissions";
import { invalidatePluginSearch } from "./pluginSearch";
import { QueryKey as SearchQueryKey } from "./search";

export enum QueryKey {
  ListSeries = "ListSeries",
  RetrieveSeries = "RetrieveSeries",
  SeriesBooks = "SeriesBooks",
}

export type { ListSeriesQuery };

export type ListSeriesData = ListSeriesResponse;

export const useSeriesList = (
  query: ListSeriesQuery = {},
  options: Omit<
    UseQueryOptions<ListSeriesData, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<ListSeriesData, ShishoAPIError>({
    ...options,
    enabled: useRequires("series:read", options.enabled ?? true),
    queryKey: [QueryKey.ListSeries, query],
    queryFn: ({ signal }) => {
      return API.request("GET", "/series", null, query, signal);
    },
  });
};

export const useSeries = (
  seriesId?: number,
  options: Omit<
    UseQueryOptions<SeriesResponse, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<SeriesResponse, ShishoAPIError>({
    ...options,
    enabled: useRequires("series:read", options.enabled ?? Boolean(seriesId)),
    queryKey: [QueryKey.RetrieveSeries, seriesId],
    queryFn: ({ signal }) => {
      return API.request("GET", `/series/${seriesId}`, null, null, signal);
    },
  });
};

export const useSeriesBooks = (
  seriesId?: number,
  query: ListSeriesBooksQuery = {},
  options: Omit<
    UseQueryOptions<ListSeriesBooksResponse, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<ListSeriesBooksResponse, ShishoAPIError>({
    ...options,
    enabled: useRequires("series:read", options.enabled ?? Boolean(seriesId)),
    // Under the ListBooks prefix: the page can sort by any book field, so
    // every change that refreshes the book gallery refreshes it too.
    queryKey: [BooksQueryKey.ListBooks, QueryKey.SeriesBooks, seriesId, query],
    queryFn: ({ signal }) => {
      return API.request(
        "GET",
        `/series/${seriesId}/books`,
        null,
        query,
        signal,
      );
    },
  });
};

export const useUpdateSeries = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      seriesId,
      payload,
    }: {
      seriesId: number;
      payload: UpdateSeriesPayload;
    }) => {
      return API.request<SeriesResponse>(
        "PATCH",
        `/series/${seriesId}`,
        payload,
      );
    },
    onSuccess: async (data, variables) => {
      invalidatePluginSearch(queryClient);
      // Its edit dialog fills from the series when reopened, so it holds what
      // was saved at once rather than after the refetch below.
      // A fetch of it begun before the save would land over this one.
      await queryClient.cancelQueries({
        queryKey: [QueryKey.RetrieveSeries, data.id],
      });
      queryClient.setQueryData([QueryKey.RetrieveSeries, data.id], data);
      queryClient.invalidateQueries({
        queryKey: [QueryKey.RetrieveSeries, variables.seriesId],
      });
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListSeries] });
      // Invalidate book queries since they display series info
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.RetrieveBook] });
      // Series name shows up in search — invalidate global search results.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

export const useMergeSeries = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      targetId,
      sourceId,
    }: {
      targetId: number;
      sourceId: number;
    }) => {
      return API.request<void>("POST", `/series/${targetId}/merge`, {
        source_id: sourceId,
      });
    },
    onSuccess: (_data, variables) => {
      invalidatePluginSearch(queryClient);
      queryClient.invalidateQueries({
        queryKey: [QueryKey.RetrieveSeries, variables.targetId],
      });
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListSeries] });
      // Invalidate book queries, the series page's included, since books
      // moved from source to target and display series info
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.RetrieveBook] });
      // Series name shows up in search — invalidate global search results.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

export const useDeleteSeries = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ seriesId }: { seriesId: number }) => {
      return API.request<void>("DELETE", `/series/${seriesId}`);
    },
    onSuccess: () => {
      invalidatePluginSearch(queryClient);
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListSeries] });
      // Invalidate book queries since they display series info
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.RetrieveBook] });
      // Series name shows up in search — invalidate global search results.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};
