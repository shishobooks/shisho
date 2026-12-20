import {
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";

import { useAuth } from "@/hooks/useAuth";
import { API, type ShishoAPIError } from "@/libraries/api";
import type {
  ListSkippedFilesQuery,
  ListSkippedFilesResponse,
  SkippedFile,
} from "@/types";

import { useRequires } from "./permissions";

export type { SkippedFile } from "@/types";

export enum QueryKey {
  LibrarySkippedFiles = "LibrarySkippedFiles",
  PluginSkippedFiles = "PluginSkippedFiles",
}

/**
 * Refetches every list of skipped files. A scan, a plugin's settings, its
 * code, and whether it runs for a library all change what is skipped.
 */
export const invalidateSkippedFiles = (queryClient: QueryClient) => {
  for (const key of [
    QueryKey.LibrarySkippedFiles,
    QueryKey.PluginSkippedFiles,
  ]) {
    // A request already under way may have read the list before the change,
    // and its answer would mark the query fresh, so it's dropped first.
    void queryClient
      .cancelQueries({ queryKey: [key] })
      .then(() => queryClient.invalidateQueries({ queryKey: [key] }));
  }
};

// The files a library's input converters skip, for everyone who can see the
// library's books.
export const useLibrarySkippedFiles = (
  libraryId: number | undefined,
  query: ListSkippedFilesQuery = {},
  options: { enabled?: boolean } = {},
) => {
  return useQuery<ListSkippedFilesResponse, ShishoAPIError>({
    enabled: useRequires(
      "books:read",
      (options.enabled ?? true) && libraryId !== undefined,
    ),
    queryKey: [QueryKey.LibrarySkippedFiles, libraryId, query],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        `/libraries/${libraryId}/skipped-files`,
        null,
        query,
        signal,
      ),
  });
};

// The files one input converter skips, in the libraries the user can access.
// Plugin routes aren't registered in Demo Mode.
export const usePluginSkippedFiles = (
  scope: string,
  id: string,
  query: ListSkippedFilesQuery = {},
) => {
  const { demoMode } = useAuth();
  const permitted = useRequires("config:read");
  return useQuery<ListSkippedFilesResponse, ShishoAPIError>({
    enabled: permitted && !demoMode,
    queryKey: [QueryKey.PluginSkippedFiles, scope, id, query],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        `/plugins/installed/${scope}/${id}/skipped-files`,
        null,
        query,
        signal,
      ),
  });
};

// Has the next scan offer a skipped file to its plugin again.
export const useRetrySkippedFile = () => {
  const queryClient = useQueryClient();
  return useMutation<void, ShishoAPIError, SkippedFile>({
    mutationFn: (file) =>
      API.request(
        "POST",
        `/libraries/${file.library_id}/skipped-files/${file.id}/retry`,
      ),
    onSuccess: () => invalidateSkippedFiles(queryClient),
    // Not found means the file is no longer skipped, such as one replaced
    // since the list loaded, so the lists drop it.
    onError: (error) => {
      if (error.code === "not_found") {
        invalidateSkippedFiles(queryClient);
      }
    },
  });
};
