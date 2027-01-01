import {
  useMutation,
  useQuery,
  useQueryClient,
  type UseQueryOptions,
} from "@tanstack/react-query";

import { API, ShishoAPIError } from "@/libraries/api";
import type {
  AnnotationResponse,
  BookFileAnnotations,
  CreateAnnotationPayload,
  FileAnnotationsResponse,
  UpdateAnnotationPayload,
} from "@/types";

import { useRequires } from "./permissions";

export enum QueryKey {
  FileAnnotations = "FileAnnotations",
  BookAnnotations = "BookAnnotations",
}

// The signed-in user's Bookmarks and Highlights in a File, placed in the
// copy the web reader opens, and whether its readers offer Highlights.
// Another browser or device can change them, so they count as stale at
// once: each time they're shown again they're fetched anew.
export const useFileAnnotations = (
  fileId?: number,
  options: Omit<
    UseQueryOptions<FileAnnotationsResponse, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<FileAnnotationsResponse, ShishoAPIError>({
    staleTime: 0,
    ...options,
    enabled: useRequires("books:read", options.enabled ?? Boolean(fileId)),
    queryKey: [QueryKey.FileAnnotations, fileId],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        `/reading/files/${fileId}/annotations`,
        null,
        null,
        signal,
      ),
  });
};

// The signed-in user's Annotations in each of a Book's Files, audiobook
// Bookmarks included.
export const useBookAnnotations = (
  bookId?: number,
  options: Omit<
    UseQueryOptions<BookFileAnnotations[], ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<BookFileAnnotations[], ShishoAPIError>({
    staleTime: 0,
    ...options,
    enabled: useRequires("books:read", options.enabled ?? Boolean(bookId)),
    queryKey: [QueryKey.BookAnnotations, bookId],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        `/reading/books/${bookId}/annotations`,
        null,
        null,
        signal,
      ),
  });
};

// Everything showing a File's Annotations: its reader's list and the Book
// page's. An audiobook's Bookmarks are made in the player, whose hooks in
// ./bookmarks invalidate the Book page's list too.
export const invalidateAnnotations = (
  queryClient: ReturnType<typeof useQueryClient>,
  fileId?: number,
) =>
  Promise.all([
    queryClient.invalidateQueries({
      queryKey:
        fileId == null
          ? [QueryKey.FileAnnotations]
          : [QueryKey.FileAnnotations, fileId],
    }),
    queryClient.invalidateQueries({ queryKey: [QueryKey.BookAnnotations] }),
  ]);

// A new Bookmark or Highlight. The server answers 204 when the same
// client_id was deleted after this was made, so it resolves to undefined
// then.
export const useCreateAnnotation = (fileId: number) => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: CreateAnnotationPayload) =>
      API.request<AnnotationResponse | undefined>(
        "POST",
        `/reading/files/${fileId}/annotations`,
        payload,
      ),
    // Waiting for the refetch keeps the mutation pending until the list
    // shows the change, so a second click can't act on a stale row.
    onSuccess: () => invalidateAnnotations(queryClient, fileId),
  });
};

// An edit of one or more fields, made now. The server answers 204 for an
// Annotation deleted meanwhile, since a delete wins, so it resolves to
// undefined then.
export const useUpdateAnnotation = (fileId: number) => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      annotationId,
      payload,
    }: {
      annotationId: number;
      payload: UpdateAnnotationPayload;
    }) =>
      API.request<AnnotationResponse | undefined>(
        "PATCH",
        `/reading/annotations/${annotationId}`,
        { edited_at: new Date().toISOString(), ...payload },
      ),
    onSuccess: () => invalidateAnnotations(queryClient, fileId),
  });
};

export const useDeleteAnnotation = (fileId: number) => {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (annotationId: number) =>
      API.request<void>("DELETE", `/reading/annotations/${annotationId}`),
    onSuccess: () => invalidateAnnotations(queryClient, fileId),
  });
};
