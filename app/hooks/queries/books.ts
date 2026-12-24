import {
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
  type UseQueryOptions,
} from "@tanstack/react-query";

import { API, ShishoAPIError } from "@/libraries/api";
import {
  FileRoleMain,
  type Book,
  type CombineFilesPayload,
  type DeleteBookResponse,
  type DeleteBooksPayload,
  type DeleteBooksResponse,
  type DeleteFileResponse,
  type File,
  type ListBooksQuery,
  type ListBooksResponse,
  type MergeBooksPayload,
  type MergeBooksResponse,
  type MoveFilesPayload,
  type MoveFilesResponse,
  type ReorderTracksPayload,
  type SidecarImpactKind,
  type SidecarImpactResponse,
  type UpdateBookPayload,
  type UpdateFileCoverFromURLPayload,
  type UpdateFileCoverPagePayload,
  type UpdateFilePayload,
} from "@/types";
import { fileCoverUploadUrl } from "@/utils/coverUrl";

import { QueryKey as BookmarksQueryKey } from "./bookmarks";
import { QueryKey as ChaptersQueryKey } from "./chapters";
import { invalidateCoverPreviewLists } from "./coverPreviews";
import { QueryKey as GenresQueryKey } from "./genres";
import { QueryKey as LibrariesQueryKey } from "./libraries";
import { QueryKey as PeopleQueryKey } from "./people";
import { useRequires, type Requirement } from "./permissions";
import { QueryKey as PublishersQueryKey } from "./publishers";
import {
  invalidateReadingRecords,
  QueryKey as ReadingQueryKey,
} from "./reading";
import { QueryKey as SearchQueryKey } from "./search";
import { QueryKey as SeriesQueryKey } from "./series";
import { QueryKey as TagsQueryKey } from "./tags";

export enum QueryKey {
  RetrieveBook = "RetrieveBook",
  ListBooks = "ListBooks",
  SidecarImpact = "SidecarImpact",
}

export const useBook = (
  id?: string,
  options: Omit<
    UseQueryOptions<Book, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<Book, ShishoAPIError>({
    ...options,
    enabled: useRequires("books:read", options.enabled ?? Boolean(id)),
    queryKey: [QueryKey.RetrieveBook, id],
    queryFn: ({ signal }) => {
      return API.request("GET", `/books/${id}`, null, null, signal);
    },
  });
};

// Several books at once, sharing the cache entries of useBook.
export const useBooksByIds = (ids: number[], enabled: boolean = true) => {
  const permitted = useRequires("books:read", enabled);
  return useQueries({
    queries: ids.map((id) => ({
      queryKey: [QueryKey.RetrieveBook, String(id)],
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        API.request<Book>("GET", `/books/${id}`, null, null, signal),
      enabled: permitted,
    })),
  });
};

export type ListBooksData = ListBooksResponse;

export const useBooks = (
  query: ListBooksQuery = {},
  options: Omit<
    UseQueryOptions<ListBooksData, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<ListBooksData, ShishoAPIError>({
    ...options,
    enabled: useRequires("books:read", options.enabled ?? true),
    queryKey: [QueryKey.ListBooks, query],
    queryFn: ({ signal }) => {
      return API.request("GET", "/books", null, query, signal);
    },
  });
};

interface UpdateBookMutationVariables {
  id: string;
  payload: UpdateBookPayload;
}

export const useUpdateBook = () => {
  const queryClient = useQueryClient();

  return useMutation<Book, ShishoAPIError, UpdateBookMutationVariables>({
    mutationFn: ({ id, payload }) => {
      return API.request("POST", `/books/${id}`, payload, null);
    },
    onSuccess: (data: Book) => {
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.setQueryData([QueryKey.RetrieveBook, String(data.id)], data);
      // Book updates accept entity names; the server creates new persons,
      // series, genres, or tags as needed. Invalidate those caches so the
      // newly-created entities show up in admin pages and combobox results.
      queryClient.invalidateQueries({ queryKey: [PeopleQueryKey.ListPeople] });
      queryClient.invalidateQueries({ queryKey: [SeriesQueryKey.ListSeries] });
      queryClient.invalidateQueries({ queryKey: [GenresQueryKey.ListGenres] });
      queryClient.invalidateQueries({ queryKey: [TagsQueryKey.ListTags] });
      // Reading Stats counts finished books by their genres, tags, and
      // authors, and lists their titles.
      invalidateReadingRecords(queryClient);
      // Title, subtitle, authors, and series_names all feed books_fts —
      // invalidate global search results.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

interface UpdateFileMutationVariables {
  id: number;
  payload: UpdateFilePayload;
}

export const useUpdateFile = () => {
  const queryClient = useQueryClient();

  return useMutation<File, ShishoAPIError, UpdateFileMutationVariables>({
    mutationFn: ({ id, payload }) => {
      return API.request("POST", `/books/files/${id}`, payload, null);
    },
    onSuccess: (_file, { payload }) => {
      // Invalidate book queries to refresh file data
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
      // Making a file a main file scans it, which can add series, genres,
      // and tags from its metadata.
      if (payload.file_role === FileRoleMain) {
        queryClient.invalidateQueries({
          queryKey: [SeriesQueryKey.ListSeries],
        });
        queryClient.invalidateQueries({
          queryKey: [GenresQueryKey.ListGenres],
        });
        queryClient.invalidateQueries({ queryKey: [TagsQueryKey.ListTags] });
      }
      // Invalidate library languages in case a new language was set
      queryClient.invalidateQueries({
        queryKey: [LibrariesQueryKey.LibraryLanguages],
      });
      // File updates accept entity names; the server creates new narrators
      // (persons) or publishers as needed. Invalidate those caches
      // so the newly-created entities show up in admin pages and combobox results.
      queryClient.invalidateQueries({ queryKey: [PeopleQueryKey.ListPeople] });
      queryClient.invalidateQueries({
        queryKey: [PublishersQueryKey.ListPublishers],
      });
      // Filenames and narrators both feed books_fts — invalidate search.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
      // A File's identifiers decide which Books Reading History suggests.
      invalidateReadingRecords(queryClient);
      // Its length, which a change of role can set or clear, decides the pace
      // of its sessions, on the book page too.
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
    },
  });
};

interface UploadFileCoverVariables {
  id: number;
  file: globalThis.File;
}

export const useUploadFileCover = () => {
  const queryClient = useQueryClient();

  return useMutation<File, ShishoAPIError, UploadFileCoverVariables>({
    mutationFn: async ({ id, file }) => {
      const formData = new FormData();
      formData.append("cover", file);
      // Raw fetch because API.request JSON-encodes the body; checkStatus still
      // maps error responses (including a proxy's HTML 413) to ShishoAPIError.
      const response = await fetch(fileCoverUploadUrl(id), {
        method: "POST",
        body: formData,
      });
      return API.checkStatus<File>(response);
    },
    onSuccess: () => {
      // Invalidate book queries to refresh file/cover data
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
      invalidateCoverPreviewLists(queryClient);
    },
  });
};

interface SetFileCoverFromURLVariables {
  id: number;
  url: string;
}

// Has the server download a cover link the browser couldn't read (see
// fetchCoverInBrowser). The server refuses private and local addresses.
export const useSetFileCoverFromURL = () => {
  const queryClient = useQueryClient();

  return useMutation<File, ShishoAPIError, SetFileCoverFromURLVariables>({
    mutationFn: ({ id, url }) => {
      const payload: UpdateFileCoverFromURLPayload = { url };
      return API.request("POST", `/books/files/${id}/cover-url`, payload, null);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
      invalidateCoverPreviewLists(queryClient);
    },
  });
};

interface SetFileCoverPageVariables {
  id: number;
  page: number;
}

export const useSetFileCoverPage = () => {
  const queryClient = useQueryClient();

  return useMutation<File, ShishoAPIError, SetFileCoverPageVariables>({
    mutationFn: ({ id, page }) => {
      const payload: UpdateFileCoverPagePayload = { page };
      return API.request("PUT", `/books/files/${id}/cover-page`, payload, null);
    },
    onSuccess: () => {
      // Invalidate book queries to refresh file/cover data
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
      invalidateCoverPreviewLists(queryClient);
    },
  });
};

interface MoveFilesMutationVariables {
  bookId: number;
  payload: MoveFilesPayload;
}

export const useMoveFiles = () => {
  const queryClient = useQueryClient();

  return useMutation<
    MoveFilesResponse,
    ShishoAPIError,
    MoveFilesMutationVariables
  >({
    mutationFn: ({ bookId, payload }) => {
      return API.request("POST", `/books/${bookId}/move-files`, payload, null);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
      // A merge that empties the source moves its reading data to the target.
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
      invalidateReadingRecords(queryClient);
      // Filenames and narrators on both source and target books shift —
      // books_fts changes for both.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

// A Split, Combine, or Reorder of Tracks changes a Book's audiobook Files
// and moves their Bookmarks, positions, Reading Sessions and chapters.
const invalidateRegroupedFiles = (
  queryClient: ReturnType<typeof useQueryClient>,
) => {
  queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
  queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
  queryClient.invalidateQueries({ queryKey: [ReadingQueryKey.BookReading] });
  queryClient.invalidateQueries({ queryKey: [ReadingQueryKey.FilePosition] });
  queryClient.invalidateQueries({
    queryKey: [BookmarksQueryKey.FileBookmarks],
  });
  queryClient.invalidateQueries({
    queryKey: [ChaptersQueryKey.FileChapters],
  });
  invalidateReadingRecords(queryClient);
  queryClient.invalidateQueries({ queryKey: [SearchQueryKey.GlobalSearch] });
};

interface SplitFileMutationVariables {
  fileId: number;
}

// Splits an audiobook File of several Tracks into one File per Track.
export const useSplitFile = () => {
  const queryClient = useQueryClient();

  return useMutation<void, ShishoAPIError, SplitFileMutationVariables>({
    mutationFn: ({ fileId }) => {
      return API.request("POST", `/books/files/${fileId}/split`, null, null);
    },
    // Sent even offline, to fail now: its dialog can't be closed while it
    // saves, so a save paused until the connection returns would hold it.
    networkMode: "always",
    onSuccess: () => invalidateRegroupedFiles(queryClient),
  });
};

interface CombineFilesMutationVariables {
  bookId: number;
  payload: CombineFilesPayload;
}

// Combines a Book's audiobook Files into one, whose Tracks are theirs in
// the order given.
export const useCombineFiles = () => {
  const queryClient = useQueryClient();

  return useMutation<void, ShishoAPIError, CombineFilesMutationVariables>({
    mutationFn: ({ bookId, payload }) => {
      return API.request(
        "POST",
        `/books/${bookId}/combine-files`,
        payload,
        null,
      );
    },
    // Sent even offline, to fail now: its dialog can't be closed while it
    // saves, so a save paused until the connection returns would hold it.
    networkMode: "always",
    onSuccess: () => invalidateRegroupedFiles(queryClient),
  });
};

interface ReorderTracksMutationVariables {
  fileId: number;
  payload: ReorderTracksPayload;
}

// Plays an audiobook File's Tracks in the order given. A refusal because
// the File changed since its Tracks were listed reloads what changed with
// it, for the list and the page to show it as it is.
export const useReorderTracks = () => {
  const queryClient = useQueryClient();

  return useMutation<void, ShishoAPIError, ReorderTracksMutationVariables>({
    mutationFn: ({ fileId, payload }) => {
      return API.request(
        "POST",
        `/books/files/${fileId}/reorder-tracks`,
        payload,
        null,
      );
    },
    // Sent even offline, to fail now: its dialog can't be closed while it
    // saves, so a save paused until the connection returns would hold it.
    networkMode: "always",
    onSuccess: () => invalidateRegroupedFiles(queryClient),
    onError: (error) => {
      // Stale (409), gone (404), or no longer reorderable, as after another
      // user's Split (422): someone else regrouped the File, so everything
      // a regroup changes is reloaded, for the dialog to start over or
      // close and the page's chapters and Bookmarks to match.
      if ([404, 409, 422].includes(error.status)) {
        invalidateRegroupedFiles(queryClient);
      }
    },
  });
};

interface MergeBooksMutationVariables {
  payload: MergeBooksPayload;
}

export const useMergeBooks = () => {
  const queryClient = useQueryClient();

  return useMutation<
    MergeBooksResponse,
    ShishoAPIError,
    MergeBooksMutationVariables
  >({
    mutationFn: ({ payload }) => {
      return API.request("POST", "/books/merge", payload, null);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
      // The sources' reading data moves to the target.
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
      invalidateReadingRecords(queryClient);
      // Source book disappears, target book absorbs files — books_fts changes.
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

// Delete book mutation
export const useDeleteBook = () => {
  const queryClient = useQueryClient();

  return useMutation<DeleteBookResponse, ShishoAPIError, number>({
    mutationFn: (bookId) => {
      return API.request("DELETE", `/books/${bookId}`, null, null);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
      // Deleting a queued Book moves every Book after it up To Read, and
      // its Read-throughs stay on Reading History without it.
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
      invalidateReadingRecords(queryClient);
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

// Delete file mutation
export const useDeleteFile = () => {
  const queryClient = useQueryClient();

  return useMutation<DeleteFileResponse, ShishoAPIError, number>({
    mutationFn: (fileId) => {
      return API.request("DELETE", `/books/files/${fileId}`, null, null);
    },
    onSuccess: () => {
      // A File's type is the kind Reading Stats counts a finished book as,
      // and its length is what its sessions' pace comes from, on the book page
      // too.
      invalidateReadingRecords(queryClient);
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

// Bulk delete books mutation
export const useDeleteBooks = () => {
  const queryClient = useQueryClient();

  return useMutation<DeleteBooksResponse, ShishoAPIError, DeleteBooksPayload>({
    mutationFn: (payload) => {
      return API.request("POST", "/books/delete", payload, null);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [QueryKey.ListBooks] });
      queryClient.invalidateQueries({ queryKey: [QueryKey.RetrieveBook] });
      // Deleting a queued Book moves every Book after it up To Read, and
      // its Read-throughs stay on Reading History without it.
      queryClient.invalidateQueries({
        queryKey: [ReadingQueryKey.BookReading],
      });
      invalidateReadingRecords(queryClient);
      queryClient.invalidateQueries({
        queryKey: [SearchQueryKey.GlobalSearch],
      });
    },
  });
};

export * from "./resync";

// GET /books/sidecar-impact sits in the Books Read group and also needs the
// write permission the kind's rename and merge routes need.
const SIDECAR_IMPACT_REQUIREMENT: Record<SidecarImpactKind, Requirement> = {
  person: ["books:read", "people:write"],
  series: ["books:read", "series:write"],
  genre: ["books:read", "books:write"],
  tag: ["books:read", "books:write"],
  publisher: ["books:read", "books:write"],
};

/**
 * How many distinct Books' sidecars renaming the resource, or merging it into
 * another, would rewrite in the background (ADR 0027). The count changes with
 * every scan and edit, so it is fetched afresh each time a dialog asks.
 */
export const useSidecarImpact = (
  kind: SidecarImpactKind,
  id: number,
  options: Omit<
    UseQueryOptions<SidecarImpactResponse, ShishoAPIError>,
    "queryKey" | "queryFn"
  > = {},
) => {
  return useQuery<SidecarImpactResponse, ShishoAPIError>({
    staleTime: 0,
    gcTime: 0,
    ...options,
    enabled: useRequires(
      SIDECAR_IMPACT_REQUIREMENT[kind],
      options.enabled ?? true,
    ),
    queryKey: [QueryKey.SidecarImpact, kind, id],
    queryFn: ({ signal }) => {
      return API.request(
        "GET",
        "/books/sidecar-impact",
        null,
        { kind, id },
        signal,
      );
    },
  });
};
