import {
  QueryClient,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import { API, ShishoAPIError } from "@/libraries/api";
import type {
  HistoryImport,
  HistoryImportResponse,
  HistoryImportRowSession,
  HistoryImportUnlinked,
  UpdateHistoryImportRowPayload,
  UpdateHistoryImportRowsPayload,
  UpdateHistoryImportShelfPayload,
} from "@/types";

import { QueryKey as BooksQueryKey } from "./books";
import { invalidateGettingStarted } from "./gettingStarted";
import { QueryKey as ListsQueryKey } from "./lists";
import { useRequires } from "./permissions";
import {
  invalidateReadingRecords,
  QueryKey as ReadingQueryKey,
  todayFor,
} from "./reading";

export enum QueryKey {
  HistoryImportDraft = "HistoryImportDraft",
  HistoryImports = "HistoryImports",
  HistoryImportUnlinked = "HistoryImportUnlinked",
  HistoryImportRowSessions = "HistoryImportRowSessions",
}

// The user's draft History Import, or null when there is none. A user has
// at most one, so the import page shows it if it's there and the upload
// otherwise. The server answers no content when there's no draft, so any
// 404, such as one from a proxy in front of it, is a failure to load.
export const useHistoryImportDraft = () => {
  const queryClient = useQueryClient();
  return useQuery<HistoryImportResponse | null, ShishoAPIError>({
    enabled: useRequires("books:read", true),
    queryKey: [QueryKey.HistoryImportDraft],
    queryFn: async ({ signal }) =>
      (await API.request<HistoryImportResponse | undefined>(
        "GET",
        "/reading/imports/draft",
        null,
        { today: todayFor(queryClient) },
        signal,
      )) ?? null,
  });
};

// The stretches of listening of a row of the draft, each a session
// applying brings, fetched only when the review opens them.
export const useHistoryImportRowSessions = (rowId: number, enabled: boolean) =>
  useQuery<HistoryImportRowSession[], ShishoAPIError>({
    enabled: useRequires("books:read", enabled),
    queryKey: [QueryKey.HistoryImportRowSessions, rowId],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        `/reading/imports/draft/rows/${rowId}/sessions`,
        null,
        null,
        signal,
      ),
  });

// The user's applied History Imports, latest first, for Reading History.
export const useHistoryImports = () =>
  useQuery<HistoryImport[], ShishoAPIError>({
    enabled: useRequires("books:read", true),
    queryKey: [QueryKey.HistoryImports],
    queryFn: ({ signal }) =>
      API.request("GET", "/reading/imports", null, null, signal),
  });

// The user's Unlinked Read-throughs, by identity, that a row can join.
export const useHistoryImportUnlinked = (search: string, enabled: boolean) =>
  useQuery<HistoryImportUnlinked[], ShishoAPIError>({
    enabled: useRequires("books:read", enabled),
    queryKey: [QueryKey.HistoryImportUnlinked, search],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        "/reading/imports/unlinked",
        null,
        search ? { search } : null,
        signal,
      ),
  });

// Every change to the draft answers with the whole draft, plans worked out
// again, which replaces the cached one. The changes run one at a time, in
// the order made, so a slower answer to an earlier change can't overwrite
// a later one, and none can bring back a draft discarded after it.
const DRAFT_SCOPE = { id: "history-import-draft" };

// Every change to the draft carries this key, so the review can wait for
// them all before applying.
export const DRAFT_MUTATION_KEY = ["HistoryImportDraftChange"];

// A draft refetch already in flight, as from a window refocus, would
// otherwise land after a mutation and put back the draft it replaced.
const setDraft = async (
  queryClient: QueryClient,
  draft: HistoryImportResponse | null,
) => {
  await queryClient.cancelQueries({
    queryKey: [QueryKey.HistoryImportDraft],
  });
  queryClient.setQueryData([QueryKey.HistoryImportDraft], draft);
  // A row's sessions say which pass each is on, which a change such as
  // making listening after a finish a Read-through of its own moves.
  void queryClient.invalidateQueries({
    queryKey: [QueryKey.HistoryImportRowSessions],
  });
};

// A refused change may be one to a draft another tab discarded, replaced,
// or applied, so the page shows the draft as it now is.
const refetchDraft = (queryClient: QueryClient) =>
  queryClient.invalidateQueries({ queryKey: [QueryKey.HistoryImportDraft] });

const useDraftMutation = <TVariables>(
  request: (
    variables: TVariables,
    today: string,
  ) => Promise<HistoryImportResponse>,
) => {
  const queryClient = useQueryClient();
  return useMutation<HistoryImportResponse, ShishoAPIError, TVariables>({
    mutationKey: DRAFT_MUTATION_KEY,
    scope: DRAFT_SCOPE,
    mutationFn: (variables) => request(variables, todayFor(queryClient)),
    onSuccess: (data) => setDraft(queryClient, data),
    onError: () => refetchDraft(queryClient),
  });
};

// Uploads a Goodreads or StoryGraph export or an Audible zip, which becomes
// the user's draft.
// The server doesn't keep the file.
export const useUploadHistoryImport = () =>
  useDraftMutation<globalThis.File>(async (file, today) => {
    const formData = new FormData();
    formData.append("file", file);
    formData.append("today", today);
    // Raw fetch because API.request JSON-encodes the body; checkStatus still
    // maps error responses (including a proxy's HTML 413) to ShishoAPIError.
    const response = await fetch("/api/reading/imports", {
      method: "POST",
      body: formData,
    });
    return API.checkStatus<HistoryImportResponse>(response);
  });

interface UpdateRowVariables {
  rowId: number;
  payload: Omit<UpdateHistoryImportRowPayload, "today">;
}

// Saves one decision on one row as it's made, so the review can be left
// and resumed.
export const useUpdateHistoryImportRow = () =>
  useDraftMutation<UpdateRowVariables>(({ rowId, payload }, today) =>
    API.request(
      "PATCH",
      `/reading/imports/draft/rows/${rowId}`,
      { ...payload, today },
      null,
    ),
  );

// Confirms every ready row of a group, or sets whose days every conflict
// keeps.
export const useUpdateHistoryImportRows = () =>
  useDraftMutation<Omit<UpdateHistoryImportRowsPayload, "today">>(
    (payload, today) =>
      API.request(
        "POST",
        "/reading/imports/draft/rows/bulk",
        { ...payload, today },
        null,
      ),
  );

// Ticks or unticks one of the draft's shelves, which decides whether
// applying brings it in as a List.
export const useUpdateHistoryImportShelf = () =>
  useDraftMutation<Omit<UpdateHistoryImportShelfPayload, "today">>(
    (payload, today) =>
      API.request(
        "PATCH",
        "/reading/imports/draft/shelves",
        { ...payload, today },
        null,
      ),
  );

// Applying creates and changes Read-throughs, Ratings, To Read, and Lists
// across every Book the draft names, so every reading record, every Book's
// record and card, the user's Lists, and Getting Started's import step
// refetch, and the draft is gone.
export const useApplyHistoryImport = () => {
  const queryClient = useQueryClient();
  return useMutation<HistoryImport, ShishoAPIError, number>({
    scope: DRAFT_SCOPE,
    // The draft the page shows, so a draft discarded and replaced in
    // another tab isn't applied unseen.
    mutationFn: (id) =>
      API.request(
        "POST",
        "/reading/imports/draft/apply",
        { id, today: todayFor(queryClient) },
        null,
      ),
    onError: () => refetchDraft(queryClient),
    onSuccess: async () => {
      await setDraft(queryClient, null);
      queryClient.invalidateQueries({ queryKey: [QueryKey.HistoryImports] });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.HistoryImportUnlinked],
      });
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
      for (const key of [
        ListsQueryKey.ListLists,
        ListsQueryKey.RetrieveList,
        ListsQueryKey.ListBooks,
        ListsQueryKey.BookLists,
        ListsQueryKey.ListTemplates,
      ]) {
        queryClient.invalidateQueries({ queryKey: [key] });
      }
      queryClient.invalidateQueries({
        queryKey: [BooksQueryKey.RetrieveBook],
      });
      invalidateReadingRecords(queryClient);
      invalidateGettingStarted(queryClient);
    },
  });
};

// Throws the draft away; nothing it held was applied.
export const useDiscardHistoryImport = () => {
  const queryClient = useQueryClient();
  return useMutation<void, ShishoAPIError, void>({
    scope: DRAFT_SCOPE,
    mutationFn: () =>
      API.request("DELETE", "/reading/imports/draft", null, null),
    onSuccess: () => setDraft(queryClient, null),
    onError: () => refetchDraft(queryClient),
  });
};
