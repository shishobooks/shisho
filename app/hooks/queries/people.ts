import {
  useMutation,
  useQuery,
  useQueryClient,
  type UseQueryOptions,
} from "@tanstack/react-query";

import { API, ShishoAPIError } from "@/libraries/api";
import type {
  ListNarratedFilesResponse,
  ListPeopleResponse,
  PersonResponse,
} from "@/types";
import type {
  ListPeopleQuery,
  SubResourceQuery,
  UpdatePersonPayload,
} from "@/types/generated/people";

import { QueryKey as BooksQueryKey } from "./books";
import { useRequires } from "./permissions";
import { invalidatePluginSearch } from "./pluginSearch";
import { invalidateReadingRecords } from "./reading";
import { QueryKey as SearchQueryKey } from "./search";

export enum QueryKey {
  ListPeople = "ListPeople",
  RetrievePerson = "RetrievePerson",
  PersonNarratedFiles = "PersonNarratedFiles",
}

export type ListPeopleData = ListPeopleResponse;

export const usePeopleList = (
  query: ListPeopleQuery = {},
  options: Omit<
    UseQueryOptions<ListPeopleData, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<ListPeopleData, ShishoAPIError>({
    ...options,
    enabled: useRequires("people:read", options.enabled ?? true),
    queryKey: [QueryKey.ListPeople, query],
    queryFn: ({ signal }) => {
      return API.request("GET", "/people", null, query, signal);
    },
  });
};

export const usePerson = (
  personId?: number,
  options: Omit<
    UseQueryOptions<PersonResponse, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<PersonResponse, ShishoAPIError>({
    ...options,
    enabled: useRequires("people:read", options.enabled ?? Boolean(personId)),
    queryKey: [QueryKey.RetrievePerson, personId],
    queryFn: ({ signal }) => {
      return API.request("GET", `/people/${personId}`, null, null, signal);
    },
  });
};

// Alias of the generated query type; imported directly from the generated
// module because every sub-resource package emits a `SubResourceQuery` and
// the barrel cannot re-export them all under one name.
export type PersonSubResourceQuery = SubResourceQuery;

export const usePersonNarratedFiles = (
  personId?: number,
  query: PersonSubResourceQuery = {},
  options: Omit<
    UseQueryOptions<ListNarratedFilesResponse, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<ListNarratedFilesResponse, ShishoAPIError>({
    ...options,
    enabled: useRequires("people:read", options.enabled ?? Boolean(personId)),
    queryKey: [QueryKey.PersonNarratedFiles, personId, query],
    queryFn: ({ signal }) => {
      return API.request(
        "GET",
        `/people/${personId}/narrated-files`,
        null,
        query,
        signal,
      );
    },
  });
};

export const useUpdatePerson = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      personId,
      payload,
    }: {
      personId: number;
      payload: UpdatePersonPayload;
    }) => {
      return API.request<PersonResponse>(
        "PATCH",
        `/people/${personId}`,
        payload,
      );
    },
    onSuccess: async (data, variables) => {
      invalidatePluginSearch(queryClient);
      // Its edit dialog fills from the person when reopened, so it holds what
      // was saved at once rather than after the refetch below.
      // A fetch of it begun before the save would land over this one.
      await queryClient.cancelQueries({
        queryKey: [QueryKey.RetrievePerson, data.id],
      });
      queryClient.setQueryData([QueryKey.RetrievePerson, data.id], data);
      queryClient.invalidateQueries({
        queryKey: [QueryKey.RetrievePerson, variables.personId],
      });
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListPeople] });
      // Invalidate book queries since they display author/narrator info
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      // Reading Stats counts finished books by these names and filters by them.
      invalidateReadingRecords(queryClient);
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.RetrieveBook] });
      // Person name shows up in search — invalidate global search results.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

export const useMergePerson = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      targetId,
      sourceId,
    }: {
      targetId: number;
      sourceId: number;
    }) => {
      return API.request<void>("POST", `/people/${targetId}/merge`, {
        source_id: sourceId,
      });
    },
    onSuccess: (_data, variables) => {
      invalidatePluginSearch(queryClient);
      queryClient.invalidateQueries({
        queryKey: [QueryKey.RetrievePerson, variables.targetId],
      });
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListPeople] });
      // Invalidate the detail-page file list since files moved from source to target
      queryClient.invalidateQueries({
        queryKey: [QueryKey.PersonNarratedFiles, variables.targetId],
      });
      // Invalidate book queries since they display author/narrator info
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      // Reading Stats counts finished books by these names and filters by them.
      invalidateReadingRecords(queryClient);
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.RetrieveBook] });
      // Person name shows up in search — invalidate global search results.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

export const useDeletePerson = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ personId }: { personId: number }) => {
      return API.request<void>("DELETE", `/people/${personId}`);
    },
    onSuccess: () => {
      invalidatePluginSearch(queryClient);
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListPeople] });
      // Invalidate book queries since they display author/narrator info
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      // Reading Stats counts finished books by these names and filters by them.
      invalidateReadingRecords(queryClient);
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.RetrieveBook] });
      // Person name shows up in search — invalidate global search results.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};
