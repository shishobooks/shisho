import {
  keepPreviousData,
  QueryClient,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import { useAuth } from "@/hooks/useAuth";
import { API, ShishoAPIError } from "@/libraries/api";
import type {
  AudiobookAnswer,
  Book,
  ChangePayload,
  CreateUploadPayload,
  MatchSearch,
  MoveBookPayload,
  MovePayload,
  PluginSearchResponse,
  SaveMatchPayload,
  SetDestinationPayload,
  SkipMatchesPayload,
  TakenMatch,
  UploadBookAnswer,
  UploadCopyAnswer,
  UploadMatchResponse,
  UploadMetadataMode,
  UploadOptionsResponse,
  UploadResponse,
  UploadTrackSlot,
} from "@/types";

import { QueryKey as BooksQueryKey } from "./books";
import { invalidateGettingStarted } from "./gettingStarted";
import { QueryKey as LibrariesQueryKey } from "./libraries";
import { useRequires } from "./permissions";

export enum QueryKey {
  CurrentUpload = "CurrentUpload",
  UploadBookPreview = "UploadBookPreview",
  UploadMatches = "UploadMatches",
  UploadMatchSearch = "UploadMatchSearch",
  UploadOptions = "UploadOptions",
}

// Uploading doesn't exist in Demo Mode, so nothing about it is asked for.
const useUploadsOn = (enabled = true) => {
  const { demoMode } = useAuth();
  return useRequires("uploads:write", enabled && !demoMode);
};

// What only Identify shows: it needs what Identify needs as well.
const useIdentifyOn = (enabled = true) =>
  useRequires(["books:read", "books:write"], useUploadsOn(enabled));

/** For a caller that needs uploading only sometimes, as on a Share Link. */
type UploadQueryOptions = { enabled?: boolean };

// Whether uploading is on, and the Library paths the user can send Books
// to.
export const useUploadOptions = ({ enabled }: UploadQueryOptions = {}) =>
  useQuery<UploadOptionsResponse, ShishoAPIError>({
    enabled: useUploadsOn(enabled),
    queryKey: [QueryKey.UploadOptions],
    queryFn: ({ signal }) =>
      API.request("GET", "/uploads/options", null, null, signal),
  });

// The user's open Upload, or null when there is none. The server answers no
// content when there's none, so a 404 is a failure to load.
export const useCurrentUpload = ({ enabled }: UploadQueryOptions = {}) =>
  useQuery<UploadResponse | null, ShishoAPIError>({
    enabled: useUploadsOn(enabled),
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

/** Adding Books, which ends the review step, and which the review's
 *  choices wait for (`useIsMutating`). */
export const ADD_BOOKS = ["uploads", "add"];

/** Changing what a match takes, which Add waits for. */
export const MATCH_CHANGES = ["uploads", "matches"];

/** Drops the matches the review step showed, for it to load afresh. */
const forgetMatches = (queryClient: QueryClient) =>
  queryClient.removeQueries({ queryKey: [QueryKey.UploadMatches] });

/** Drops each Book's preview, which a change to the Upload makes stale. */
const forgetPreviews = (queryClient: QueryClient) =>
  queryClient.removeQueries({ queryKey: [QueryKey.UploadBookPreview] });

const cachedUpload = (queryClient: QueryClient) =>
  queryClient.getQueryData<UploadResponse | null>([QueryKey.CurrentUpload]);

// While Books are being added, their previews can't be worked out, and
// their matches are applied as they are, so neither is asked for again.
const adding = (queryClient: QueryClient, upload: UploadResponse) =>
  queryClient.isMutating({ mutationKey: ADD_BOOKS }) > 0 ||
  upload.books.some((b) => b.status === "queued" || b.status === "adding");

// What a Book's preview is worked out from: its Books, Files, and the Books
// they join, and a File it joins being filled in. Each change counts a
// revision, going back to the files and on to the review too, so the
// revision alone would drop previews nothing changed.
const previewInputs = (upload: UploadResponse) =>
  JSON.stringify([
    upload.id,
    upload.books,
    upload.files,
    upload.audiobooks,
    upload.library_books,
    upload.outcomes,
  ]);

const sameForPreviews = (before: UploadResponse, after: UploadResponse) =>
  previewInputs(before) === previewInputs(after);

/**
 * Has what the review shows follow the Upload, now in the cache, from what
 * it was before: the matches too when asked, as for a change's answer, so
 * Add queued after it works them out afresh. A search finding something or
 * a match kept doesn't change a Book's preview, which parses every file of
 * its Book, so previews are asked for again only when the Upload changed.
 */
const reviewFollows = async (
  queryClient: QueryClient,
  before: UploadResponse | null | undefined,
  { matches }: { matches: boolean },
) => {
  const after = cachedUpload(queryClient);
  if (!after) return;
  const previewsKept = !!before && sameForPreviews(before, after);
  if (!after.reviewing) {
    // Dropped while arranging, so going back to the review never shows
    // ones from before a change. Previews nothing changed are kept, as
    // working them out parses every file of each Book.
    forgetMatches(queryClient);
    if (!previewsKept) forgetPreviews(queryClient);
    return;
  }
  const refetchType = adding(queryClient, after) ? "none" : "active";
  if (!previewsKept) {
    void queryClient.invalidateQueries({
      queryKey: [QueryKey.UploadBookPreview],
      refetchType,
    });
  }
  if (matches) {
    await queryClient.invalidateQueries({
      queryKey: [QueryKey.UploadMatches],
      refetchType,
    });
  }
};

/** Refetches the Upload, as when the server says it changed. */
export const invalidateCurrentUpload = async (queryClient: QueryClient) => {
  changesHeard++;
  // A change can find, drop, or start over a match. Matches are only on
  // screen on the review step: while arranging, they're dropped. Waited
  // for with the Upload, so a change settles only once both are current.
  const before = cachedUpload(queryClient);
  let matches: Promise<void> | undefined;
  if (before && !before.reviewing) {
    forgetMatches(queryClient);
  } else {
    matches = queryClient.invalidateQueries({
      queryKey: [QueryKey.UploadMatches],
      refetchType: before && adding(queryClient, before) ? "none" : "active",
    });
  }
  await Promise.all([
    queryClient.invalidateQueries({ queryKey: [QueryKey.CurrentUpload] }),
    matches,
  ]);
  await reviewFollows(queryClient, before, { matches: false });
};

// The server says the Upload changed as each file arrives and is checked,
// and an Upload can hold thousands, so it's asked for again at most once a
// second.
const REFRESH_MS = 1000;
let lastRefresh = 0;
let refreshTimer: ReturnType<typeof setTimeout> | undefined;

/** Refetches the Upload soon, as when the server says it changed. */
export const refreshCurrentUpload = (queryClient: QueryClient) => {
  changesHeard++;
  if (refreshTimer) return;
  const wait = Math.max(0, lastRefresh + REFRESH_MS - Date.now());
  refreshTimer = setTimeout(() => {
    refreshTimer = undefined;
    lastRefresh = Date.now();
    void invalidateCurrentUpload(queryClient);
  }, wait);
};

/**
 * Refetches what adding Books changes: the Books of every library, each
 * Book's page, since files can join a Book there already, the libraries'
 * summaries, and Getting Started, whose first step is having a Book.
 */
export const invalidateAddedBooks = (queryClient: QueryClient) => {
  void queryClient.invalidateQueries({ queryKey: [BooksQueryKey.ListBooks] });
  void queryClient.invalidateQueries({
    queryKey: [BooksQueryKey.RetrieveBook],
  });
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
  const before = cachedUpload(queryClient);
  queryClient.setQueryData([QueryKey.CurrentUpload], upload);
  await reviewFollows(queryClient, before, { matches: true });
  if (changesHeard !== heard) await invalidateCurrentUpload(queryClient);
};

// The Upload a change is made against, as this page last had it.
const changeOf = (queryClient: QueryClient): ChangePayload => {
  const upload = queryClient.getQueryData<UploadResponse | null>([
    QueryKey.CurrentUpload,
  ]);
  return { upload_id: upload?.id ?? 0, revision: upload?.revision ?? 0 };
};

// A change answers with the Upload as it now is. One refused, as against an
// outdated copy, has the page show the Upload as the server has it.
const useUploadChange = <TVariables, TData = UploadResponse>(
  request: (variables: TVariables, at: ChangePayload) => Promise<TData>,
  answer: (data: TData) => UploadResponse | null = (data) =>
    data as UploadResponse,
  mutationKey?: string[],
) => {
  const queryClient = useQueryClient();
  return useMutation<TData, ShishoAPIError, TVariables, number>({
    mutationKey,
    scope: UPLOAD_SCOPE,
    onMutate: () => changesHeard,
    mutationFn: (variables) => request(variables, changeOf(queryClient)),
    onSuccess: (data, _variables, heard) =>
      setUpload(queryClient, answer(data), heard),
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

type Destination = Omit<SetDestinationPayload, keyof ChangePayload>;

export const useSetUploadDestination = () =>
  useUploadChange<Destination>((payload, at) =>
    API.request("POST", "/uploads/current/destination", { ...payload, ...at }),
  );

export const useSetUploadBookDestination = () =>
  useUploadChange<{ bookId: number; payload: Destination }>(
    ({ bookId, payload }, at) =>
      API.request("PATCH", `/uploads/current/books/${bookId}`, {
        ...payload,
        ...at,
      }),
  );

export const useRemoveUploadBook = () =>
  useUploadChange<number>((bookId, at) =>
    API.request("POST", `/uploads/current/books/${bookId}/remove`, at),
  );

export const useRemoveUploadFile = () =>
  useUploadChange<number>((fileId, at) =>
    API.request("POST", `/uploads/current/files/${fileId}/remove`, at),
  );

export const useRestoreUploadFile = () =>
  useUploadChange<number>((fileId, at) =>
    API.request("POST", `/uploads/current/files/${fileId}/restore`, at),
  );

/** Answers whether a Book is the one Shisho found in a library. */
export const useAnswerUploadBook = () =>
  useUploadChange<{
    bookId: number;
    answer: UploadBookAnswer;
    matchBookId: number;
    /** Another library Book to add the files to than the one asked about. */
    otherBookId?: number;
  }>(({ bookId, answer, matchBookId, otherBookId }, at) =>
    API.request("POST", `/uploads/current/books/${bookId}/answer`, {
      ...at,
      answer,
      match_book_id: matchBookId,
      ...(otherBookId === undefined ? {} : { book_id: otherBookId }),
    }),
  );

/** Answers whether an exact copy of a library's file is added. */
export const useAnswerUploadCopy = () =>
  useUploadChange<{ fileId: number; answer: UploadCopyAnswer }>(
    ({ fileId, answer }, at) =>
      API.request("POST", `/uploads/current/files/${fileId}/copy`, {
        ...at,
        answer,
      }),
  );

/**
 * Moves a file to another of the Upload's Books, a Book in a library, or a
 * Book of its own.
 */
export const useMoveUploadFile = () =>
  useUploadChange<{
    fileId: number;
    to: Omit<MovePayload, keyof ChangePayload>;
  }>(({ fileId, to }, at) =>
    API.request("POST", `/uploads/current/files/${fileId}/move`, {
      ...to,
      ...at,
    }),
  );

/**
 * Moves every file of a Book in the review into another Book, which takes
 * the first Book out.
 */
export const useMoveUploadBook = () =>
  useUploadChange<{
    bookId: number;
    to: Omit<MoveBookPayload, keyof ChangePayload>;
  }>(({ bookId, to }, at) =>
    API.request("POST", `/uploads/current/books/${bookId}/move`, {
      ...to,
      ...at,
    }),
  );

/**
 * Makes a file a supplement of its Book, or a main file, which changes
 * whether it has a match.
 */
export const useSetUploadFileRole = () =>
  useUploadChange<{ fileId: number; supplement: boolean }>(
    ({ fileId, supplement }, at) =>
      API.request("POST", `/uploads/current/files/${fileId}/role`, {
        ...at,
        supplement,
      }),
    undefined,
    MATCH_CHANGES,
  );

/** Makes each Track of an audiobook a File of its own. */
export const useSplitUploadAudiobook = () =>
  useUploadChange<number>((audiobookId, at) =>
    API.request("POST", `/uploads/current/audiobooks/${audiobookId}/split`, at),
  );

/**
 * Makes other audiobooks of the same Book and file type Tracks of one,
 * after its own.
 */
export const useCombineUploadAudiobooks = () =>
  useUploadChange<{ audiobookId: number; others: number[] }>(
    ({ audiobookId, others }, at) =>
      API.request(
        "POST",
        `/uploads/current/audiobooks/${audiobookId}/combine`,
        { ...at, audiobook_ids: others },
      ),
  );

/**
 * Puts an audiobook's Tracks in the order given, which also confirms an
 * order Shisho asked the user to check.
 */
export const useOrderUploadAudiobook = () =>
  useUploadChange<{ audiobookId: number; fileIds: number[] }>(
    ({ audiobookId, fileIds }, at) =>
      API.request("POST", `/uploads/current/audiobooks/${audiobookId}/order`, {
        ...at,
        file_ids: fileIds,
      }),
  );

/**
 * Answers whether an audiobook's Tracks join the library File Shisho
 * found, go beside it as another recording, or make a new Book.
 */
export const useAnswerUploadAudiobook = () =>
  useUploadChange<{
    audiobookId: number;
    answer: AudiobookAnswer;
    joinFileId: number;
    /** Where its Tracks go among the File's, with the answer "tracks". */
    order?: UploadTrackSlot[];
  }>(({ audiobookId, answer, joinFileId, order }, at) =>
    API.request("POST", `/uploads/current/audiobooks/${audiobookId}/answer`, {
      ...at,
      answer,
      join_file_id: joinFileId,
      ...(order === undefined ? {} : { order }),
    }),
  );

export const useRemoveUploadAudiobook = () =>
  useUploadChange<number>((audiobookId, at) =>
    API.request(
      "POST",
      `/uploads/current/audiobooks/${audiobookId}/remove`,
      at,
    ),
  );

/** Chooses Identify or Automatic for every Book of the Upload. */
export const useSetUploadMetadata = () =>
  useUploadChange<UploadMetadataMode>((metadata, at) =>
    API.request("POST", "/uploads/current/metadata", { ...at, metadata }),
  );

/** Chooses Identify or Automatic for one Book, and its files. */
export const useSetUploadBookMetadata = () =>
  useUploadChange<{ bookId: number; metadata: UploadMetadataMode }>(
    ({ bookId, metadata }, at) =>
      API.request("POST", `/uploads/current/books/${bookId}/metadata`, {
        ...at,
        metadata,
      }),
  );

/** Chooses Identify or Automatic for one file, or with null, its Book's. */
export const useSetUploadFileMetadata = () =>
  useUploadChange<{ fileId: number; metadata: UploadMetadataMode | null }>(
    ({ fileId, metadata }, at) =>
      API.request("POST", `/uploads/current/files/${fileId}/metadata`, {
        ...at,
        metadata,
      }),
  );

/** Goes to the review step, where the user goes through the matches. */
export const useStartUploadReview = () =>
  useUploadChange<void>((_, at) =>
    API.request("POST", "/uploads/current/review", at),
  );

/** Goes back to arranging the Upload, keeping the matches. */
export const useEndUploadReview = () =>
  useUploadChange<void>((_, at) =>
    API.request("POST", "/uploads/current/arrange", at),
  );

/**
 * The Upload's matches, which the server searches for once the user goes
 * to the review step, and keeps with what the user chose.
 */
export const useUploadMatches = ({ enabled }: UploadQueryOptions = {}) => {
  const queryClient = useQueryClient();
  return useQuery<UploadMatchResponse[], ShishoAPIError>({
    enabled: useIdentifyOn(enabled),
    queryKey: [QueryKey.UploadMatches],
    queryFn: async ({ signal }) => {
      const heard = changesHeard;
      const matches = await API.request<UploadMatchResponse[]>(
        "GET",
        "/uploads/current/matches",
        null,
        null,
        signal,
      );
      // Told they changed while this was on its way, which a first load
      // takes as this answer, so it may be older than they are: asked for
      // again once it's kept.
      if (changesHeard !== heard) {
        setTimeout(
          () =>
            void queryClient.invalidateQueries({
              queryKey: [QueryKey.UploadMatches],
            }),
        );
      }
      return matches;
    },
  });
};

/** The Book adding one of the Upload's Books would make. */
export const uploadBookPreviewQuery = (bookId: number) =>
  queryOptions<Book, ShishoAPIError>({
    queryKey: [QueryKey.UploadBookPreview, bookId],
    queryFn: ({ signal }) =>
      API.request(
        "GET",
        `/uploads/current/books/${bookId}/preview`,
        null,
        null,
        signal,
      ),
  });

/** The preview of a Book, from the cache when it's there. */
export const fetchUploadBookPreview = (
  queryClient: QueryClient,
  bookId: number,
) => queryClient.fetchQuery(uploadBookPreviewQuery(bookId));

export const useUploadBookPreview = (
  bookId: number,
  { enabled }: UploadQueryOptions = {},
) =>
  useQuery({
    ...uploadBookPreviewQuery(bookId),
    enabled: useIdentifyOn(enabled),
  });

/**
 * A File's match's results as Identify's search shows them: what the
 * server found, then what each search the user runs (run 1 on) finds. A
 * search keeps nothing on the server until one of its results is applied.
 */
export const useUploadMatchResults = (
  match: UploadMatchResponse | undefined,
  search: MatchSearch | null,
  run: number,
) => {
  const queryClient = useQueryClient();
  const fileId = match?.upload_file_id;
  return useQuery<PluginSearchResponse, ShishoAPIError>({
    // What the server found is keyed on when the match last changed, and
    // each search on what it asks, where, and its run, so keeping its
    // answer doesn't search again. Its run alone isn't enough: Identify
    // counts its runs from the start each time it opens.
    queryKey:
      run === 0
        ? [QueryKey.UploadMatchSearch, fileId, "found", match?.updated_at]
        : [
            QueryKey.UploadMatchSearch,
            fileId,
            "run",
            run,
            match?.library_id,
            search,
          ],
    enabled:
      useIdentifyOn() &&
      match !== undefined &&
      (run === 0 ? match.results !== null : search !== null),
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }) => {
      if (run === 0 || !search || !match) {
        return match?.results ?? { results: [], total_plugins: 0 };
      }
      // The match keeps what it had until one of these is applied.
      return API.request<PluginSearchResponse>(
        "POST",
        `/uploads/current/matches/${match.upload_file_id}/search`,
        { ...search, upload_id: uploadIdOf(queryClient) },
        null,
        signal,
      );
    },
  });
};

// A match's choices are kept one File at a time, and many at once by Accept
// all, so these carry no revision and run outside the queue of changes.
// Each shows its answer in the list of matches.
const setMatch = (queryClient: QueryClient, match: UploadMatchResponse) =>
  queryClient.setQueryData<UploadMatchResponse[]>(
    [QueryKey.UploadMatches],
    (list) =>
      list?.map((m) => (m.upload_file_id === match.upload_file_id ? match : m)),
  );

const uploadIdOf = (queryClient: QueryClient) =>
  changeOf(queryClient).upload_id;

/** Keeps what the user chose for a File's match. */
export const useSaveUploadMatch = () => {
  const queryClient = useQueryClient();
  return useMutation<
    UploadMatchResponse,
    ShishoAPIError,
    { fileId: number } & Omit<SaveMatchPayload, "upload_id">
  >({
    mutationKey: MATCH_CHANGES,
    mutationFn: ({ fileId, ...choice }) =>
      API.request("PUT", `/uploads/current/matches/${fileId}`, {
        ...choice,
        upload_id: uploadIdOf(queryClient),
      } satisfies SaveMatchPayload),
    onSuccess: (match, { skipped }) => {
      const upload = queryClient.getQueryData<UploadResponse | null>([
        QueryKey.CurrentUpload,
      ]);
      // Taking one match while every match is skipped skips the others on
      // their own, which the Upload and its matches say.
      if (upload?.matches_skipped && !skipped) {
        return invalidateCurrentUpload(queryClient);
      }
      setMatch(queryClient, match);
    },
    onError: () =>
      queryClient.invalidateQueries({ queryKey: [QueryKey.UploadMatches] }),
  });
};

/**
 * Skips every match, so each File keeps its metadata, or takes them again,
 * each as the user left it.
 */
export const useSkipUploadMatches = () =>
  useUploadChange<boolean>(
    (skipped, at) =>
      API.request("POST", "/uploads/current/matches/skip", {
        ...at,
        skipped,
      } satisfies SkipMatchesPayload),
    undefined,
    MATCH_CHANGES,
  );

/**
 * Adds every Book of the Upload, applying the matches taken once each is
 * added: the ones given, or those a function works out once the changes
 * before it are made, so they and the revision sent are of one moment.
 */
export const useAddUploadBooks = () =>
  useUploadChange<TakenMatch[] | (() => Promise<TakenMatch[]>)>(
    async (taken, at) =>
      API.request("POST", "/uploads/current/add", {
        ...at,
        matches: typeof taken === "function" ? await taken() : taken,
      }),
    undefined,
    ADD_BOOKS,
  );

/**
 * The matches, and whether every one is skipped, as the page has them, or
 * undefined once the review has ended.
 */
export const uploadMatchesNow = (queryClient: QueryClient) => {
  const upload = cachedUpload(queryClient);
  const list = queryClient.getQueryData<UploadMatchResponse[]>([
    QueryKey.UploadMatches,
  ]);
  if (!upload?.reviewing || !list) return undefined;
  return { matches: list, skipped: upload.matches_skipped };
};

// Finishing ends an Upload with nothing left to add; discarding drops what's
// still in the review. Both keep the Books added. Each is sent for the
// Upload the user saw when they asked, so a newer one is never ended.
const useEndUpload = (method: "POST" | "DELETE", path: string) =>
  useUploadChange<number, void>(
    (uploadId, at) => API.request(method, path, { ...at, upload_id: uploadId }),
    () => null,
  );

export const useFinishUpload = () =>
  useEndUpload("POST", "/uploads/current/finish");

export const useDiscardUpload = () =>
  useEndUpload("DELETE", "/uploads/current");

/**
 * Chooses the file whose match sets a Book's details, an audiobook by its
 * first Track, or leaves it to Shisho with null.
 */
export const useSetUploadDetailsFile = () =>
  useUploadChange<{ bookId: number; fileId: number | null }>(
    ({ bookId, fileId }, at) =>
      API.request("POST", `/uploads/current/books/${bookId}/details-file`, {
        ...at,
        file_id: fileId,
      }),
    undefined,
    MATCH_CHANGES,
  );
