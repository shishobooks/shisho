import {
  QueryClient,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import { API, ShishoAPIError } from "@/libraries/api";
import type {
  CreateUploadPayload,
  SetDestinationPayload,
  UploadOptionsResponse,
  UploadResponse,
} from "@/types";

import { QueryKey as BooksQueryKey } from "./books";
import { invalidateGettingStarted } from "./gettingStarted";
import { QueryKey as LibrariesQueryKey } from "./libraries";
import { useRequires } from "./permissions";

export enum QueryKey {
  CurrentUpload = "CurrentUpload",
  UploadOptions = "UploadOptions",
}

// Whether uploading is on, and the Library paths the user can send Books
// to.
export const useUploadOptions = (enabled = true) =>
  useQuery<UploadOptionsResponse, ShishoAPIError>({
    enabled: useRequires("uploads:write", enabled),
    queryKey: [QueryKey.UploadOptions],
    queryFn: ({ signal }) =>
      API.request("GET", "/uploads/options", null, null, signal),
  });

// The user's open Upload, or null when there is none. The server answers no
// content when there's none, so a 404 is a failure to load.
export const useCurrentUpload = (enabled = true) =>
  useQuery<UploadResponse | null, ShishoAPIError>({
    enabled: useRequires("uploads:write", enabled),
    queryKey: [QueryKey.CurrentUpload],
    queryFn: async ({ signal }) =>
      (await API.request<UploadResponse | undefined>(
        "GET",
        "/uploads/current",
        null,
        null,
        signal,
      )) ?? null,
  });

// How many times the page has heard the Upload changed. Books are added in
// the background, so the server can say one was added before the answer to
// the Add that queued it arrives.
let changesHeard = 0;

/** Refetches the Upload, as when the server says it changed. */
export const invalidateCurrentUpload = (queryClient: QueryClient) => {
  changesHeard++;
  return queryClient.invalidateQueries({ queryKey: [QueryKey.CurrentUpload] });
};

/**
 * Refetches what adding Books changes: the Books of every library, the
 * libraries' summaries, and Getting Started, whose first step is having a
 * Book.
 */
export const invalidateAddedBooks = (queryClient: QueryClient) => {
  void queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
  void queryClient.invalidateQueries({
    queryKey: [LibrariesQueryKey.UserLibraries],
  });
  void invalidateGettingStarted(queryClient);
};

// Changes to the Upload run one at a time, in the order made, each against
// the revision the last one answered with, so a slower answer can't undo a
// later change.
const UPLOAD_SCOPE = { id: "upload" };

// Shows a change's answer. Settling it cancels a refetch the change made
// outdated, so when the server said the Upload changed while the change was
// on its way (`heard` is the count when it was sent), the answer may be
// older than the Upload is now: it's refetched after.
const setUpload = async (
  queryClient: QueryClient,
  upload: UploadResponse | null,
  heard: number,
) => {
  await queryClient.cancelQueries({ queryKey: [QueryKey.CurrentUpload] });
  queryClient.setQueryData([QueryKey.CurrentUpload], upload);
  if (changesHeard !== heard) await invalidateCurrentUpload(queryClient);
};

const revisionOf = (queryClient: QueryClient) =>
  queryClient.getQueryData<UploadResponse | null>([QueryKey.CurrentUpload])
    ?.revision ?? 0;

// A change answers with the Upload as it now is. One refused, as against an
// outdated copy, has the page show the Upload as the server has it.
const useUploadChange = <TVariables>(
  request: (variables: TVariables, revision: number) => Promise<UploadResponse>,
) => {
  const queryClient = useQueryClient();
  return useMutation<UploadResponse, ShishoAPIError, TVariables, number>({
    scope: UPLOAD_SCOPE,
    onMutate: () => changesHeard,
    mutationFn: (variables) => request(variables, revisionOf(queryClient)),
    onSuccess: (data, _variables, heard) => setUpload(queryClient, data, heard),
    onError: () => invalidateCurrentUpload(queryClient),
  });
};

export const useCreateUpload = () => {
  const queryClient = useQueryClient();
  return useMutation<
    UploadResponse,
    ShishoAPIError,
    CreateUploadPayload,
    number
  >({
    scope: UPLOAD_SCOPE,
    onMutate: () => changesHeard,
    mutationFn: (payload) => API.request("POST", "/uploads", payload),
    onSuccess: (data, _payload, heard) => setUpload(queryClient, data, heard),
    onError: () => invalidateCurrentUpload(queryClient),
  });
};

export const useSetUploadDestination = () =>
  useUploadChange<Omit<SetDestinationPayload, "revision">>(
    (payload, revision) =>
      API.request("POST", "/uploads/current/destination", {
        ...payload,
        revision,
      }),
  );

export const useSetUploadBookDestination = () =>
  useUploadChange<{
    bookId: number;
    payload: Omit<SetDestinationPayload, "revision">;
  }>(({ bookId, payload }, revision) =>
    API.request("PATCH", `/uploads/current/books/${bookId}`, {
      ...payload,
      revision,
    }),
  );

export const useRemoveUploadBook = () =>
  useUploadChange<number>((bookId, revision) =>
    API.request("POST", `/uploads/current/books/${bookId}/remove`, {
      revision,
    }),
  );

export const useRemoveUploadFile = () =>
  useUploadChange<number>((fileId, revision) =>
    API.request("POST", `/uploads/current/files/${fileId}/remove`, {
      revision,
    }),
  );

export const useAddUploadBooks = () =>
  useUploadChange<void>((_, revision) =>
    API.request("POST", "/uploads/current/add", { revision }),
  );

// Finishing ends an Upload with nothing left to add; discarding drops what's
// still in the review. Both keep the Books added.
const useEndUpload = (method: "POST" | "DELETE", path: string) => {
  const queryClient = useQueryClient();
  return useMutation<void, ShishoAPIError, void, number>({
    scope: UPLOAD_SCOPE,
    onMutate: () => changesHeard,
    mutationFn: () => API.request(method, path),
    onSuccess: (_data, _variables, heard) =>
      setUpload(queryClient, null, heard),
    onError: () => invalidateCurrentUpload(queryClient),
  });
};

export const useFinishUpload = () =>
  useEndUpload("POST", "/uploads/current/finish");

export const useDiscardUpload = () =>
  useEndUpload("DELETE", "/uploads/current");
