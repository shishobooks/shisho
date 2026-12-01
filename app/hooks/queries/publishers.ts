import {
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
  type UseQueryOptions,
} from "@tanstack/react-query";

import { API, ShishoAPIError } from "@/libraries/api";
import type {
  ListPublisherFilesResponse,
  ListPublishersResponse,
  PublisherResponse,
} from "@/types";
import type {
  ListPublishersQuery,
  SubResourceQuery,
  UpdatePublisherPayload,
} from "@/types/generated/publishers";

import { QueryKey as BooksQueryKey } from "./books";
import { useRequires } from "./permissions";
import { invalidatePluginSearch } from "./pluginSearch";

export type ListPublishersData = ListPublishersResponse;

export enum QueryKey {
  ListPublishers = "ListPublishers",
  RetrievePublisher = "RetrievePublisher",
  PublisherFiles = "PublisherFiles",
}

// Reparenting a publisher changes descendant-inclusive data on both sides of
// the move and for every cached ancestor, so it invalidates both families
// whole rather than the moved publisher's entries.
const invalidatePublisherHierarchyQueries = (queryClient: QueryClient) => {
  queryClient.invalidateQueries({ queryKey: [QueryKey.RetrievePublisher] });
  queryClient.invalidateQueries({ queryKey: [QueryKey.PublisherFiles] });
};

export const usePublishersList = (
  query: ListPublishersQuery = {},
  options: Omit<
    UseQueryOptions<ListPublishersData, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<ListPublishersData, ShishoAPIError>({
    ...options,
    enabled: useRequires("books:read", options.enabled ?? true),
    queryKey: [QueryKey.ListPublishers, query],
    queryFn: ({ signal }) => {
      return API.request("GET", "/publishers", null, query, signal);
    },
  });
};

export const usePublisher = (
  publisherId?: number,
  options: Omit<
    UseQueryOptions<PublisherResponse, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<PublisherResponse, ShishoAPIError>({
    ...options,
    enabled: useRequires("books:read", options.enabled ?? Boolean(publisherId)),
    queryKey: [QueryKey.RetrievePublisher, publisherId],
    queryFn: ({ signal }) => {
      return API.request(
        "GET",
        `/publishers/${publisherId}`,
        null,
        null,
        signal,
      );
    },
  });
};

// Alias of the generated query type; imported directly from the generated
// module because every sub-resource package emits a `SubResourceQuery` and
// the barrel cannot re-export them all under one name.
export type PublisherFilesQuery = SubResourceQuery;

export const usePublisherFiles = (
  publisherId?: number,
  query: PublisherFilesQuery = {},
  options: Omit<
    UseQueryOptions<ListPublisherFilesResponse, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<ListPublisherFilesResponse, ShishoAPIError>({
    ...options,
    enabled: useRequires("books:read", options.enabled ?? Boolean(publisherId)),
    queryKey: [QueryKey.PublisherFiles, publisherId, query],
    queryFn: ({ signal }) => {
      return API.request(
        "GET",
        `/publishers/${publisherId}/files`,
        null,
        query,
        signal,
      );
    },
  });
};

export const useUpdatePublisher = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      publisherId,
      payload,
    }: {
      publisherId: number;
      payload: UpdatePublisherPayload;
    }) => {
      return API.request<PublisherResponse>(
        "PATCH",
        `/publishers/${publisherId}`,
        payload,
      );
    },
    onSuccess: async (data, variables) => {
      invalidatePluginSearch(queryClient);
      // Its edit dialog fills from the publisher when reopened, so it holds what
      // was saved at once rather than after the refetch below. A rename can
      // merge into another, which the response is, so it's keyed by its id.
      // A fetch of it begun before the save would land over this one.
      await queryClient.cancelQueries({
        queryKey: [QueryKey.RetrievePublisher, data.id],
      });
      queryClient.setQueryData([QueryKey.RetrievePublisher, data.id], data);
      // A merge moves the source's children to the publisher it merged into.
      if (
        data.id !== variables.publisherId ||
        variables.payload.parent_id !== undefined ||
        variables.payload.parent_name !== undefined
      ) {
        invalidatePublisherHierarchyQueries(queryClient);
      } else {
        queryClient.invalidateQueries({
          queryKey: [QueryKey.RetrievePublisher, variables.publisherId],
        });
      }
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListPublishers] });
      // Invalidate book queries since they display publisher info on files
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.RetrieveBook] });
    },
  });
};

export const useDeletePublisher = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ publisherId }: { publisherId: number }) => {
      return API.request<void>("DELETE", `/publishers/${publisherId}`);
    },
    onSuccess: () => {
      invalidatePluginSearch(queryClient);
      invalidatePublisherHierarchyQueries(queryClient);
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListPublishers] });
      // Invalidate book queries since they display publisher info on files
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.RetrieveBook] });
    },
  });
};

export const useMergePublisher = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      targetId,
      sourceId,
    }: {
      targetId: number;
      sourceId: number;
    }) => {
      return API.request<void>("POST", `/publishers/${targetId}/merge`, {
        source_id: sourceId,
      });
    },
    onSuccess: () => {
      invalidatePluginSearch(queryClient);
      invalidatePublisherHierarchyQueries(queryClient);
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListPublishers] });
      // Invalidate book queries since they display publisher info on files
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.RetrieveBook] });
    },
  });
};

export const useSetChildPublisher = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      parentId,
      childId,
    }: {
      parentId: number;
      childId: number;
    }) => {
      return API.request<void>("POST", `/publishers/${parentId}/set-child`, {
        child_id: childId,
      });
    },
    onSuccess: () => {
      invalidatePublisherHierarchyQueries(queryClient);
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListPublishers] });
    },
  });
};
