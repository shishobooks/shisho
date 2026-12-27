// What the user has done with an Upload's matches: each File's search and
// its results, the match picked, and the review left half done. Kept
// outside React so it lasts while the user moves around Shisho; a reload
// forgets it, and the Files still in the list are searched again.
import { useSyncExternalStore } from "react";

import type { IdentifyDraft } from "@/components/library/identify-review";
import { bestMatch } from "@/components/library/identify-utils";
import {
  searchPlugins,
  type PluginSearchParams,
  type PluginSearchResult,
} from "@/hooks/queries/plugins";
import { requestErrorMessage } from "@/libraries/api";
import type { PluginSearchResponse } from "@/types";

export interface MatchEntry {
  /** What was searched for, and what it found once done. */
  params: PluginSearchParams;
  response?: PluginSearchResponse;
  /** How certain the first match found was, which orders the list. */
  rank?: number;
  /** Why the search failed, when it did. */
  searchError?: string;
  /** The result the user picked, else the best is used. */
  picked?: PluginSearchResult;
  /** The review of the match as the user left it. */
  draft?: IdentifyDraft;
  applying?: boolean;
  /** Applied, though not yet recorded as accepted: accepting it again only
   *  records it. */
  applied?: boolean;
  /** Why applying the match failed. */
  error?: string;
}

export interface UploadMatchesState {
  entries: ReadonlyMap<number, MatchEntry>;
  /** The File whose match is open, whose list doesn't move meanwhile. */
  open: number | null;
  /** The order both lists had when a match was opened. */
  frozen: FrozenOrder | null;
}

export interface FrozenOrder {
  matched: number[];
  unmatched: number[];
}

const EMPTY: UploadMatchesState = {
  entries: new Map(),
  open: null,
  frozen: null,
};

let states = new Map<number, UploadMatchesState>();
const listeners = new Set<() => void>();

const update = (
  uploadId: number,
  fn: (state: UploadMatchesState) => UploadMatchesState,
) => {
  // Only one Upload is open at a time, so another's state is dropped.
  const next = fn(states.get(uploadId) ?? EMPTY);
  states = new Map([[uploadId, next]]);
  for (const l of listeners) l();
};

const updateEntry = (
  uploadId: number,
  fileId: number,
  fn: (entry: MatchEntry) => MatchEntry,
) => {
  const entry = states.get(uploadId)?.entries.get(fileId);
  // Gone with its Upload, as a search that answers after it ended.
  if (!entry) return;
  const next = fn(entry);
  if (next === entry) return;
  update(uploadId, (state) => {
    const entries = new Map(state.entries);
    entries.set(fileId, next);
    return { ...state, entries };
  });
};

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => listeners.delete(l);
};

export const useUploadMatches = (uploadId: number) =>
  useSyncExternalStore(subscribe, () => states.get(uploadId) ?? EMPTY);

// A few searches run at once, so a long Upload doesn't send every plugin a
// burst of them.
const SEARCHES_AT_ONCE = 3;
let running = 0;
const queue: Array<() => Promise<void>> = [];

const runNext = () => {
  while (running < SEARCHES_AT_ONCE && queue.length > 0) {
    const job = queue.shift()!;
    running++;
    void job().finally(() => {
      running--;
      runNext();
    });
  }
};

/** The rank an entry keeps: its first match's, once one is found. */
const rankOf = (entry: MatchEntry, response: PluginSearchResponse) => {
  if (entry.rank !== undefined) return entry.rank;
  const best = bestMatch(response.results);
  return best ? (best.confidence ?? 0) : undefined;
};

const runSearch = (uploadId: number, fileId: number) => async () => {
  const entry = states.get(uploadId)?.entries.get(fileId);
  if (!entry) return;
  const { params } = entry;
  try {
    const response = await searchPlugins(params);
    updateEntry(uploadId, fileId, (e) =>
      e.params === params
        ? { ...e, response, rank: rankOf(e, response), searchError: undefined }
        : e,
    );
  } catch (err) {
    updateEntry(uploadId, fileId, (e) =>
      e.params === params
        ? { ...e, searchError: requestErrorMessage(err, "Search failed") }
        : e,
    );
  }
};

export const uploadMatches = {
  get(uploadId: number, fileId: number): MatchEntry | undefined {
    return states.get(uploadId)?.entries.get(fileId);
  },

  /** Searches for a File's match, unless it has been already. */
  search(uploadId: number, fileId: number, params: PluginSearchParams) {
    if (states.get(uploadId)?.entries.has(fileId)) return;
    update(uploadId, (state) => {
      const entries = new Map(state.entries);
      entries.set(fileId, { params });
      return { ...state, entries };
    });
    queue.push(runSearch(uploadId, fileId));
    runNext();
  },

  /** Searches again for a File whose search failed. */
  retry(uploadId: number, fileId: number) {
    updateEntry(uploadId, fileId, (e) => ({
      params: { ...e.params },
    }));
    queue.push(runSearch(uploadId, fileId));
    runNext();
  },

  /** Keeps a search the user made, and what it found. */
  searched(
    uploadId: number,
    fileId: number,
    params: PluginSearchParams,
    response: PluginSearchResponse,
  ) {
    updateEntry(uploadId, fileId, (e) =>
      e.params === params && e.response === response
        ? e
        : { params, response, rank: rankOf(e, response), error: e.error },
    );
  },

  /** Picks a result, starting its review over. */
  pick(uploadId: number, fileId: number, result: PluginSearchResult) {
    updateEntry(uploadId, fileId, (e) =>
      e.picked === result
        ? e
        : { ...e, picked: result, draft: undefined, applied: false },
    );
  },

  /** Keeps the review as the user left it, or forgets it once it's back
   *  to its defaults. */
  draft(uploadId: number, fileId: number, draft: IdentifyDraft | undefined) {
    updateEntry(uploadId, fileId, (e) =>
      e.draft === draft ? e : { ...e, draft },
    );
  },

  applying(uploadId: number, fileId: number, applying: boolean, error = "") {
    updateEntry(uploadId, fileId, (e) => ({
      ...e,
      applying,
      error: error || undefined,
    }));
  },

  /** Notes that a File's match was applied. */
  applied(uploadId: number, fileId: number) {
    updateEntry(uploadId, fileId, (e) => ({ ...e, applied: true }));
  },

  /** Opens a File's match, keeping the lists in the order shown, which
   *  already follows the order kept while another was open. */
  open(uploadId: number, fileId: number | null, shown: FrozenOrder) {
    update(uploadId, (state) => ({
      ...state,
      open: fileId,
      frozen: fileId === null ? null : shown,
    }));
  },
};

/** For tests: forgets every Upload's matches. */
export const resetUploadMatches = () => {
  states = new Map();
  queue.length = 0;
  running = 0;
};
