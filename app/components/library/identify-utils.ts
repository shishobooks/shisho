import type {
  PluginSearchParams,
  PluginSearchResult,
} from "@/hooks/queries/plugins";
import {
  SourceIntentPlugin,
  SourceIntentUser,
  type Book,
  type File,
  type SourceIntent,
} from "@/types";
import { fileTypeLabel } from "@/utils/format";

export type FieldStatus = "unchanged" | "changed" | "new";

export interface IdentifierEntry {
  type: string;
  value: string;
}

/** Choose which file to identify when the dialog opens.
 *
 * Decision order, leveraging the existing `file.reviewed` flag computed by
 * `pkg/books/review` against per-library required fields:
 *
 * 1. If some main files are reviewed and others aren't, prefer a non-reviewed
 *    one (`reviewed !== true` covers both `false` and `undefined`).
 * 2. Otherwise the first main file.
 *
 * Main files go in the order Books load them, by file type and then oldest
 * first, whatever order `book.files` is in, so two files of one type don't
 * trade places. Returns `undefined` when there are no main files. */
export function pickInitialFile(book: Book): File | undefined {
  // Compares as the server sorts, by code unit rather than by locale.
  const compareBytes = (a = "", b = "") => (a < b ? -1 : a > b ? 1 : 0);
  const mains = (book.files ?? [])
    .filter((f) => f.file_role === "main")
    .sort((a, b) => compareBytes(a.file_type, b.file_type) || a.id - b.id);
  if (mains.length === 0) return undefined;
  const hasReviewed = mains.some((f) => f.reviewed === true);
  const hasNonReviewed = mains.some((f) => f.reviewed !== true);
  if (hasReviewed && hasNonReviewed) {
    const nonReviewed = mains.find((f) => f.reviewed !== true);
    if (nonReviewed) return nonReviewed;
  }
  return mains[0];
}

interface IdentifyEmptyStateInput {
  hasEnricherPlugins: boolean;
  totalPlugins: number;
  skippedCount: number;
  hasAuthor: boolean;
  hasIdentifiers: boolean;
  fileType: string | undefined;
}

export function computeIdentifyEmptyState(
  input: IdentifyEmptyStateInput,
): string {
  if (!input.hasEnricherPlugins) {
    return "No metadata enricher plugins are installed. Install one from the plugin settings to search for books.";
  }

  if (input.totalPlugins === 0) {
    return "No metadata enricher plugins are enabled for this library.";
  }

  if (input.skippedCount >= input.totalPlugins) {
    const label = input.fileType
      ? `${fileTypeLabel(input.fileType)} files`
      : "this file type";
    return `No metadata providers enabled for this library support ${label}.`;
  }

  if (input.hasAuthor && input.hasIdentifiers) {
    return "Try searching with just the title.";
  }
  if (input.hasIdentifiers) {
    return "Try removing the identifiers and searching by title.";
  }
  if (input.hasAuthor) {
    return "Try searching without the author.";
  }

  return "Check the spelling or try a different search term.";
}

/** Collapse duplicate types, last wins. The DB invariant is one identifier
 * per type per file, so a misbehaving plugin's duplicate-type proposal is
 * read the way the store would persist it. */
function dedupeIdentifiersByType(
  entries: IdentifierEntry[],
): IdentifierEntry[] {
  const deduped: IdentifierEntry[] = [];
  const indexByType = new Map<string, number>();
  for (const entry of entries) {
    const existingIdx = indexByType.get(entry.type);
    if (existingIdx === undefined) {
      indexByType.set(entry.type, deduped.length);
      deduped.push(entry);
    } else {
      deduped[existingIdx] = entry;
    }
  }
  return deduped;
}

const identifierKey = (id: IdentifierEntry) => `${id.type}|${id.value.trim()}`;

/** The proposed identifiers: the result's, plus the File's own of every type
 * the result lacks. Where both have a type, the result's value is proposed.
 * This is the set a Scan stores from a result, so Identify on that result
 * shows no change. */
export function resolveIdentifiers(
  current: IdentifierEntry[],
  incoming: IdentifierEntry[],
): { value: IdentifierEntry[]; status: FieldStatus } {
  const dedupedIncoming = dedupeIdentifiersByType(incoming);
  const incomingTypes = new Set(dedupedIncoming.map((id) => id.type));
  const proposed = [
    ...dedupedIncoming,
    ...current.filter((id) => !incomingTypes.has(id.type)),
  ];

  if (proposed.length === 0) {
    return { value: [], status: "unchanged" };
  }
  if (current.length === 0) {
    return { value: proposed, status: "new" };
  }
  return {
    value: proposed,
    status: identifierSetsEqual(current, proposed) ? "unchanged" : "changed",
  };
}

/** Set equality on (type, trimmed value), the same comparison Identify uses
 * for status and intent. */
export function identifierSetsEqual(
  a: IdentifierEntry[],
  b: IdentifierEntry[],
): boolean {
  const aSet = new Set(a.map(identifierKey));
  const bSet = new Set(b.map(identifierKey));
  return aSet.size === bSet.size && [...aSet].every((k) => bSet.has(k));
}

/**
 * Per-entry Identify source intent for one identifier (ADR 0006): "plugin"
 * when an entry of the same type and trimmed value is in the Plugin
 * Proposal, "user" otherwise. The server keeps a retained entry's stored
 * source regardless, so this only decides new or replaced entries.
 */
export function identifierEntryIntent(
  entry: IdentifierEntry,
  proposal: IdentifierEntry[],
): SourceIntent {
  const proposed = new Set(
    dedupeIdentifiersByType(proposal).map(identifierKey),
  );
  return proposed.has(identifierKey(entry))
    ? SourceIntentPlugin
    : SourceIntentUser;
}

/**
 * Field-level Identify source intent for the identifier collection: "plugin"
 * only when the final collection equals the proposed set as a set of
 * (type, trimmed value). The proposed set is the result's identifiers plus
 * the File's own of other types (resolveIdentifiers), so accepting it
 * untouched is a Proposal Acceptance (ADR 0006). Any other nonempty
 * composition, and a clear, is "user"; a clear leaves a protected empty
 * slot either way (ADR 0027).
 */
export function identifierCollectionIntent(
  finalValue: IdentifierEntry[],
  proposal: IdentifierEntry[],
): SourceIntent {
  if (finalValue.length === 0) return SourceIntentUser;
  return identifierSetsEqual(finalValue, dedupeIdentifiersByType(proposal))
    ? SourceIntentPlugin
    : SourceIntentUser;
}

/**
 * Identify source intent for a scalar (ADR 0006): "plugin" when the final
 * value equals the Plugin Proposal, "user" otherwise. Equality is a trimmed
 * raw comparison, so editing and then restoring the proposal is "plugin".
 * Whether the value is a no-op against stored metadata is decided by the
 * server, which holds the canonical stored state.
 */
export function scalarSourceIntent(
  finalValue: string,
  proposal: string | undefined | null,
): SourceIntent {
  return finalValue.trim() === (proposal ?? "").trim()
    ? SourceIntentPlugin
    : SourceIntentUser;
}

/**
 * scalarSourceIntent for a nullable boolean, where `null` is an Explicit
 * Clear and `undefined` means the plugin proposed nothing. Neither can match
 * a proposal, which keeps `false` distinct from absence.
 */
export function booleanSourceIntent(
  finalValue: boolean | null,
  proposal: boolean | undefined | null,
): SourceIntent {
  return finalValue !== null && finalValue === proposal
    ? SourceIntentPlugin
    : SourceIntentUser;
}

/**
 * The search Identify starts with for one of a Book's Files: its Name, else
 * the Book's title, by the Book's first author, with the File's
 * identifiers. Without a File, the one Identify picks. The search names
 * the File only when the Book has more than one main File, unless asked
 * to, so the server uses a single-file Book's first File.
 */
export function initialIdentifySearch(
  book: Book,
  file?: File,
  nameFile = false,
) {
  const mainFiles = book.files?.filter((f) => f.file_role === "main") ?? [];
  const searched = file ?? pickInitialFile(book);
  const query = searched?.name?.trim() || book.title;
  const author = book.authors?.[0]?.person?.name ?? "";
  const fileId = nameFile || mainFiles.length > 1 ? searched?.id : undefined;
  const identifiers = (searched?.identifiers ?? []).map((id) => ({
    type: id.type,
    value: id.value,
  }));
  const params: PluginSearchParams | null = query
    ? {
        query,
        bookId: book.id,
        fileId,
        author: author || undefined,
        identifiers: identifiers.length > 0 ? identifiers : undefined,
      }
    : null;
  return { file: searched, query, author, identifiers, fileId, params };
}

/** The highest-scoring result, else the first: what Identify suggests. */
export function bestMatch(
  results: PluginSearchResult[],
): PluginSearchResult | undefined {
  let best: PluginSearchResult | undefined;
  for (const r of results) {
    if (!best || (r.confidence ?? -1) > (best.confidence ?? -1)) best = r;
  }
  return best;
}

/**
 * Why a plugin's search failed, as a person reads it: without the hook it
 * was in, the "Error:" of a thrown error, or the stack of the plugin code
 * it was thrown in.
 */
export function pluginFailureReason(message: string): string {
  const reason = message
    .replace(/\s+at (?:\S+ )?\(?<eval>[\s\S]*$/, "")
    .replace(
      /(^|: )(?:metadataEnricher|fileParser|inputConverter)\.\w+ failed: /g,
      "$1",
    )
    .replace(/(^|: )Error: /g, "$1")
    .trim();
  return reason || message;
}
