import {
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";

import { API, isNotFoundError, ShishoAPIError } from "@/libraries/api";
import type {
  HistoryImport,
  HistoryImportResponse,
  HistoryImportUnlinked,
  UpdateHistoryImportRowPayload,
  UpdateHistoryImportRowsPayload,
  UserSettingsResponse,
} from "@/types";
import { todayDay } from "@/utils/readingStatus";

import { QueryKey as BooksQueryKey } from "./books";
import { invalidateGettingStarted } from "./gettingStarted";
import { useRequires } from "./permissions";
import {
  invalidateReadingRecords,
  QueryKey as ReadingQueryKey,
} from "./reading";
import { QueryKey as SettingsQueryKey } from "./settings";

export enum QueryKey {
  HistoryImportDraft = "HistoryImportDraft",
  HistoryImports = "HistoryImports",
  HistoryImportUnlinked = "HistoryImportUnlinked",
}

// The user's today, in the time zone from the settings the app loads at
// start. A Reference choice that ends a pass underway ends it on this day,
// so the plans the draft shows and applying it both need it.
const todayFor = (queryClient: QueryClient) =>
  todayDay(
    queryClient.getQueryData<UserSettingsResponse>([
      SettingsQueryKey.UserSettings,
    ])?.time_zone,
  );

// The user's draft History Import, or null when there is none. A user has
// at most one, so the import page shows it if it's there and the upload
// otherwise.
export const useHistoryImportDraft = () => {
  const queryClient = useQueryClient();
  return useQuery<HistoryImportResponse | null, ShishoAPIError>({
    enabled: useRequires("books:read", true),
    queryKey: [QueryKey.HistoryImportDraft],
    queryFn: async ({ signal }) => {
      try {
        return await API.request<HistoryImportResponse>(
          "GET",
          "/reading/imports/draft",
          null,
          { today: todayFor(queryClient) },
          signal,
        );
      } catch (error) {
        if (isNotFoundError(error)) {
          return null;
        }
        throw error;
      }
    },
  });
};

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
// again, which replaces the cached one.
const useDraftMutation = <TVariables>(
  request: (variables: TVariables, today: string) => Promise<unknown>,
) => {
  const queryClient = useQueryClient();
  return useMutation<HistoryImportResponse, ShishoAPIError, TVariables>({
    mutationFn: (variables) =>
      request(
        variables,
        todayFor(queryClient),
      ) as Promise<HistoryImportResponse>,
    onSuccess: (data) =>
      queryClient.setQueryData([QueryKey.HistoryImportDraft], data),
  });
};

// Uploads a Goodreads or StoryGraph export, which becomes the user's draft.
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

// Applying creates and changes Read-throughs and Ratings across every Book
// the draft names, so every reading record, every Book's record and card,
// and Getting Started's import step refetch, and the draft is gone.
export const useApplyHistoryImport = () => {
  const queryClient = useQueryClient();
  return useMutation<HistoryImport, ShishoAPIError, void>({
    mutationFn: () =>
      API.request(
        "POST",
        "/reading/imports/draft/apply",
        { today: todayFor(queryClient) },
        null,
      ),
    onSuccess: () => {
      queryClient.setQueryData([QueryKey.HistoryImportDraft], null);
      queryClient.invalidateQueries({ queryKey: [QueryKey.HistoryImports] });
      queryClient.invalidateQueries({
        queryKey: [QueryKey.HistoryImportUnlinked],
      });
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
      queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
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
    mutationFn: () =>
      API.request("DELETE", "/reading/imports/draft", null, null),
    onSuccess: () =>
      queryClient.setQueryData([QueryKey.HistoryImportDraft], null),
  });
};
