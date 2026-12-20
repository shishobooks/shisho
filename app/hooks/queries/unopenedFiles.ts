import {
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";

import { useAuth } from "@/hooks/useAuth";
import { API, type ShishoAPIError } from "@/libraries/api";
import type { UnopenedFileCount } from "@/types";

import { useRequires } from "./permissions";

export enum QueryKey {
  LibraryUnopenedFiles = "LibraryUnopenedFiles",
}

/** Refetches the counts of files Shisho can't open, which a scan replaces. */
export const invalidateUnopenedFiles = (queryClient: QueryClient) =>
  queryClient.invalidateQueries({ queryKey: [QueryKey.LibraryUnopenedFiles] });

// How many of a library's files Shisho can't open, by extension, without
// those the user dismissed. The route is for users who can install plugins,
// and the server leaves it out in Demo Mode.
export const useLibraryUnopenedFiles = (libraryId: number | undefined) => {
  const { demoMode } = useAuth();
  const permitted = useRequires("config:write", libraryId !== undefined);
  return useQuery<UnopenedFileCount[], ShishoAPIError>({
    enabled: permitted && !demoMode,
    queryKey: [QueryKey.LibraryUnopenedFiles, libraryId],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        `/libraries/${libraryId}/unopened-files`,
        null,
        null,
        signal,
      ),
  });
};

// Hides the library page's notice for one extension from this user.
export const useDismissUnopenedFiles = () => {
  const queryClient = useQueryClient();
  return useMutation<
    void,
    ShishoAPIError,
    { libraryId: number; extensions: string[] }
  >({
    mutationFn: async ({ libraryId, extensions }) => {
      for (const extension of extensions) {
        await API.request(
          "POST",
          `/libraries/${libraryId}/unopened-files/${encodeURIComponent(extension)}/dismiss`,
        );
      }
    },
    onSuccess: (_, { libraryId, extensions }) => {
      queryClient.setQueryData<UnopenedFileCount[]>(
        [QueryKey.LibraryUnopenedFiles, libraryId],
        (counts) => counts?.filter((c) => !extensions.includes(c.extension)),
      );
      void invalidateUnopenedFiles(queryClient);
    },
  });
};
