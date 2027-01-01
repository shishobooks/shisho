// The pure parts of Identify's review: what it proposes for a Book's File
// from a search result, which rows start checked, and what applying sends.
// The review form uses them, and so does an Upload's Accept all, which
// applies what the form would without opening it.
import type {
  PluginApplyPayload,
  PluginSearchResult,
} from "@/hooks/queries/plugins";
import { isPageBasedFileType } from "@/libraries/utils";
import {
  DataSourceExistingCover,
  DataSourceManual,
  SourceIntentPlugin,
  SourceIntentUser,
  SourcesKeyFileName,
  type Book,
  type File,
  type SourceIntents,
} from "@/types";
import { fileCoverUrl } from "@/utils/coverUrl";
import {
  fieldGroupMembers,
  isFieldGroupEnabled,
} from "@/utils/pluginFieldGroups";

import { defaultDecision, type FieldScope } from "./identify-decisions";
import {
  booleanSourceIntent,
  identifierCollectionIntent,
  identifierEntryIntent,
  resolveIdentifiers,
  scalarSourceIntent,
  type FieldStatus,
  type IdentifierEntry,
} from "./identify-utils";

export interface AuthorEntry {
  name: string;
  role?: string;
}

export interface SeriesEntry {
  name: string;
  number: string;
  numberEnd: string;
  unit: "" | "volume" | "chapter";
}

export type BookFieldKey =
  | "title"
  | "subtitle"
  | "authors"
  | "series"
  | "genres"
  | "tags"
  | "description";
export type FileFieldKey =
  | "cover"
  | "name"
  | "narrators"
  | "publisher"
  | "language"
  | "release_date"
  | "url"
  | "identifiers"
  | "abridged";
export type FieldKey = BookFieldKey | FileFieldKey;

export const BOOK_FIELDS: BookFieldKey[] = [
  "title",
  "subtitle",
  "authors",
  "series",
  "genres",
  "tags",
  "description",
];
export const FILE_FIELDS: FileFieldKey[] = [
  "cover",
  "name",
  "narrators",
  "publisher",
  "language",
  "release_date",
  "url",
  "identifiers",
  "abridged",
];

// Some plugin disabled-field keys are camelCase (releaseDate); accept both.
export const PLUGIN_FIELD_ALIASES: Record<FieldKey, string[]> = {
  release_date: ["release_date", "releaseDate"],
  // No other aliases needed today; keep the lookup explicit for future fields.
  title: ["title"],
  subtitle: ["subtitle"],
  authors: ["authors"],
  series: fieldGroupMembers("series"),
  genres: ["genres"],
  tags: ["tags"],
  description: ["description"],
  cover: ["cover"],
  name: ["name"],
  narrators: ["narrators"],
  publisher: ["publisher"],
  language: ["language"],
  url: ["url"],
  identifiers: ["identifiers"],
  abridged: ["abridged"],
};

export function fieldScope(k: FieldKey): FieldScope {
  return (BOOK_FIELDS as string[]).includes(k) ? "book" : "file";
}

export function resolveScalar(
  current: string | undefined | null,
  incoming: string | undefined | null,
): { value: string; status: FieldStatus } {
  const cur = current?.trim() ?? "";
  const inc = incoming?.trim() ?? "";

  if (!cur && inc) return { value: inc, status: "new" };
  if (cur && !inc) return { value: cur, status: "unchanged" };
  if (cur === inc) return { value: cur, status: "unchanged" };
  return { value: inc, status: "changed" };
}

export function resolveAbridged(
  current: boolean | undefined | null,
  incoming: boolean | undefined | null,
): { value: boolean | null; status: FieldStatus } {
  const cur = current ?? null;
  const inc = incoming ?? null;

  if (cur === null && inc !== null) return { value: inc, status: "new" };
  if (cur !== null && inc === null) return { value: cur, status: "unchanged" };
  if (cur === inc) return { value: cur, status: "unchanged" };
  return { value: inc, status: "changed" };
}

export function orderedNamesEqual(
  current: string[],
  incoming: string[],
): boolean {
  return (
    current.length === incoming.length &&
    current.every((name, i) => name.trim() === incoming[i].trim())
  );
}

export function authorsEqual(
  current: AuthorEntry[],
  incoming: AuthorEntry[],
): boolean {
  return (
    current.length === incoming.length &&
    current.every(
      (author, i) =>
        author.name.trim() === incoming[i].name.trim() &&
        (author.role?.trim() ?? "") === (incoming[i].role?.trim() ?? ""),
    )
  );
}

/** The plugin proposes at most one membership; the form edits an ordered list. */
export function proposedSeriesEntries(
  result: PluginSearchResult,
): SeriesEntry[] {
  if (!result.series) return [];
  return [
    {
      name: result.series,
      number: result.series_number?.toString() ?? "",
      numberEnd: result.series_number_end?.toString() ?? "",
      unit: (result.series_number_unit ?? "") as SeriesEntry["unit"],
    },
  ];
}

/** Memberships are ordered and their Series Number group is atomic, so the
 *  name, start, end, and unit of each position must all match. Numbers compare
 *  as values so "1" and "1.0" are the same position. */
export function seriesEntriesEqual(
  current: SeriesEntry[],
  incoming: SeriesEntry[],
): boolean {
  const numberKey = (value: string) => {
    const parsed = parseFloat(value);
    return Number.isFinite(parsed) ? String(parsed) : "";
  };
  const key = (s: SeriesEntry) =>
    `${s.name.trim()}|${numberKey(s.number)}|${numberKey(s.numberEnd)}|${s.unit}`;
  return (
    current.length === incoming.length &&
    current.every((entry, i) => key(entry) === key(incoming[i]))
  );
}

export function nameSetsEqual(current: string[], incoming: string[]): boolean {
  const currentSet = new Set(current.map((name) => name.trim()));
  const incomingSet = new Set(incoming.map((name) => name.trim()));
  return (
    currentSet.size === incomingSet.size &&
    [...currentSet].every((name) => incomingSet.has(name))
  );
}

export function resolveArray(
  current: string[],
  incoming: string[],
): { value: string[]; status: FieldStatus } {
  if (current.length === 0 && incoming.length > 0)
    return { value: incoming, status: "new" };
  if (current.length > 0 && incoming.length === 0)
    return { value: current, status: "unchanged" };
  const curSorted = [...current].sort();
  const incSorted = [...incoming].sort();
  if (
    curSorted.length === incSorted.length &&
    curSorted.every((v, i) => v === incSorted[i])
  ) {
    return { value: current, status: "unchanged" };
  }
  return { value: incoming, status: "changed" };
}

export function resolveNarrators(
  current: string[],
  incoming: string[],
): { value: string[]; status: FieldStatus } {
  if (current.length === 0 && incoming.length > 0)
    return { value: incoming, status: "new" };
  if (incoming.length === 0 || orderedNamesEqual(current, incoming))
    return { value: current, status: "unchanged" };
  return { value: incoming, status: "changed" };
}

export function resolveAuthors(
  current: AuthorEntry[],
  incoming: AuthorEntry[],
): { value: AuthorEntry[]; status: FieldStatus } {
  if (current.length === 0 && incoming.length > 0)
    return { value: incoming, status: "new" };
  if (current.length > 0 && incoming.length === 0)
    return { value: current, status: "unchanged" };
  if (authorsEqual(current, incoming)) {
    return { value: current, status: "unchanged" };
  }
  return { value: incoming, status: "changed" };
}

export interface SeriesValidationError {
  /** The entry the message is about. */
  index: number;
  /** The input in that entry that is marked invalid. */
  field: "start" | "end";
  message: string;
}

export function validateSeriesEntries(
  entries: SeriesEntry[],
): SeriesValidationError | undefined {
  for (const [index, entry] of entries.entries()) {
    if (!entry.name.trim()) continue;
    const hasStart = entry.number !== "";
    const hasEnd = entry.numberEnd !== "";
    const error = (field: "start" | "end", message: string) => ({
      index,
      field,
      message,
    });
    if (hasEnd && !hasStart) {
      return error("start", "Series range end requires a start.");
    }
    if (entry.unit !== "" && !hasStart) {
      return error("start", "Series number unit requires a start.");
    }
    if (hasStart && !Number.isFinite(Number(entry.number))) {
      return error("start", "Series numbers must be finite.");
    }
    if (hasEnd && !Number.isFinite(Number(entry.numberEnd))) {
      return error("end", "Series numbers must be finite.");
    }
    if (hasEnd && Number(entry.numberEnd) <= Number(entry.number)) {
      return error("end", "Series range end must be greater than its start.");
    }
  }
  return undefined;
}

export function resolveSeries(
  current: SeriesEntry[],
  incoming: SeriesEntry[],
): { value: SeriesEntry[]; status: FieldStatus } {
  if (current.length === 0 && incoming.length > 0)
    return { value: incoming, status: "new" };
  if (current.length > 0 && incoming.length === 0)
    return { value: current, status: "unchanged" };
  if (seriesEntriesEqual(current, incoming)) {
    return { value: current, status: "unchanged" };
  }
  return { value: incoming, status: "changed" };
}

export function findFile(book: Book, fileId?: number): File | undefined {
  if (fileId) return book.files?.find((f) => f.id === fileId);
  // Fall back to the first MAIN file rather than the first file overall, so
  // a book whose first file is a supplement doesn't surface supplement
  // metadata (Name, narrators, identifiers) into the identify dialog.
  return book.files?.find((f) => f.file_role === "main") ?? book.files?.[0];
}

// ---------------------------------------------------------------------------
// What the review proposes, and what applying it sends
// ---------------------------------------------------------------------------

/** Whether the plugin that found result has field turned off. */
export function fieldDisabledFor(result: PluginSearchResult) {
  // The plugin's field settings as the search result reports them: each
  // listed field is off and the rest are on.
  const raw = Object.fromEntries(
    (result.disabled_fields ?? []).map((field) => [field, false]),
  );
  return (field: FieldKey) =>
    !isFieldGroupEnabled(PLUGIN_FIELD_ALIASES[field], raw);
}

/** Each book-level field's current data source on the Book. */
export function bookFieldSources(
  book: Book,
): Record<BookFieldKey, string | undefined> {
  return {
    title: book.title_source || undefined,
    subtitle: book.subtitle_source ?? undefined,
    authors: book.author_source || undefined,
    series: book.series_source ?? undefined,
    genres: book.genre_source ?? undefined,
    tags: book.tag_source ?? undefined,
    description: book.description_source ?? undefined,
  };
}

/** The values the Book and the File hold now, as the review edits them. */
export function currentValues(book: Book, file: File | undefined) {
  return {
    authors: (book.authors ?? []).map((a): AuthorEntry => ({
      name: a.person?.name ?? "",
      role: a.role,
    })),
    narrators: (file?.narrators ?? []).map((n) => n.person?.name ?? ""),
    series: (book.book_series ?? []).map((bs): SeriesEntry => ({
      name: bs.series?.name ?? "",
      number: bs.series_number?.toString() ?? "",
      numberEnd: bs.series_number_end?.toString() ?? "",
      unit: (bs.series_number_unit ?? "") as SeriesEntry["unit"],
    })),
    genres: (book.book_genres ?? []).map((bg) => bg.genre?.name ?? ""),
    tags: (book.book_tags ?? []).map((bt) => bt.tag?.name ?? ""),
    identifiers: (file?.identifiers ?? []).map((id): IdentifierEntry => ({
      type: id.type,
      value: id.value,
    })),
  };
}

export type CurrentValues = ReturnType<typeof currentValues>;

/** The smart merge of what the Book and File hold with what result proposes. */
export function identifyDefaults(
  book: Book,
  file: File | undefined,
  result: PluginSearchResult,
  current: CurrentValues,
) {
  const incomingAuthors: AuthorEntry[] = (result.authors ?? []).map((a) => ({
    name: a.name,
    role: a.role,
  }));
  const incomingIdentifiers: IdentifierEntry[] = (result.identifiers ?? []).map(
    (id) => ({ type: id.type, value: id.value }),
  );
  return {
    title: resolveScalar(book.title, result.title),
    subtitle: resolveScalar(book.subtitle, result.subtitle),
    description: resolveScalar(book.description, result.description),
    authors: resolveAuthors(current.authors, incomingAuthors),
    narrators: resolveNarrators(current.narrators, result.narrators ?? []),
    series: resolveSeries(current.series, proposedSeriesEntries(result)),
    genres: resolveArray(current.genres, result.genres ?? []),
    tags: resolveArray(current.tags, result.tags ?? []),
    publisher: resolveScalar(file?.publisher?.name, result.publisher),
    releaseDate: resolveScalar(
      file?.release_date ? file.release_date.split("T")[0] : undefined,
      result.release_date ? result.release_date.split("T")[0] : undefined,
    ),
    url: resolveScalar(file?.url, result.url),
    language: resolveScalar(file?.language, result.language),
    abridged: resolveAbridged(file?.abridged, result.abridged),
    identifiers: resolveIdentifiers(current.identifiers, incomingIdentifiers),
    // The proposal for the File's Name is the plugin's title (plugins don't
    // model file.Name separately), and a result without a title keeps the
    // File's Name, as a Scan does.
    name: resolveScalar(file?.name, result.title),
  };
}

export type IdentifyDefaults = ReturnType<typeof identifyDefaults>;

/** Where a proposed cover comes from: a URL, or a page of a page-based File. */
/**
 * The page a file's cover is drawn from, when it's drawn from one: not an
 * image the user gave it or one found beside the file, which keep the
 * page they replaced.
 */
export const coverPageOf = (
  file: Pick<File, "cover_page" | "cover_source"> | undefined,
): number | undefined =>
  file?.cover_page != null &&
  file.cover_source !== DataSourceManual &&
  file.cover_source !== DataSourceExistingCover
    ? file.cover_page
    : undefined;

export function coverSources(
  file: File | undefined,
  result: PluginSearchResult,
  pageUrl: (file: File, page: number) => string,
) {
  const isFilePageBased = isPageBasedFileType(file?.file_type);
  const newCoverUrl = !isFilePageBased ? result.cover_url : undefined;
  const newCoverPage =
    isFilePageBased &&
    result.cover_page != null &&
    result.cover_page >= 0 &&
    (file?.page_count == null || result.cover_page < file.page_count)
      ? result.cover_page
      : undefined;
  const newCoverPreviewUrl =
    newCoverUrl ??
    (file && newCoverPage != null ? pageUrl(file, newCoverPage) : undefined);
  const currentCoverUrl = file?.cover_image_filename
    ? fileCoverUrl(file)
    : undefined;
  return {
    newCoverUrl,
    newCoverPage,
    newCoverPreviewUrl,
    currentCoverUrl,
    currentCoverPage: file?.cover_page ?? null,
    isPageBasedCoverChoice: isFilePageBased && newCoverPage != null,
  };
}

export type CoverSources = ReturnType<typeof coverSources>;

interface ImageState {
  dims: { w: number; h: number } | null;
  settled: boolean;
}

/** Whether the proposed cover is offered and picked, once the images the
 *  choice depends on have loaded (or failed to). */
export function coverChoice(
  sources: CoverSources,
  currentCover: ImageState,
  newCover: ImageState,
  coverDisabled: boolean,
) {
  const hasCoverChoice = sources.isPageBasedCoverChoice
    ? !!sources.newCoverPreviewUrl
    : !!newCover.dims && currentCover.settled;
  const preferCurrentCover = sources.isPageBasedCoverChoice
    ? !!sources.currentCoverUrl &&
      sources.currentCoverPage !== null &&
      sources.currentCoverPage === sources.newCoverPage
    : !!currentCover.dims &&
      !!newCover.dims &&
      currentCover.dims.w * currentCover.dims.h >=
        newCover.dims.w * newCover.dims.h;
  const defaultCoverSelection: "current" | "new" =
    hasCoverChoice && !coverDisabled && !preferCurrentCover ? "new" : "current";
  const coverStatus: FieldStatus =
    hasCoverChoice && !preferCurrentCover
      ? sources.currentCoverUrl
        ? "changed"
        : "new"
      : "unchanged";
  return {
    hasCoverChoice,
    preferCurrentCover,
    defaultCoverSelection,
    coverStatus,
  };
}

/** Loads an image's natural size: null when it fails to load. */
export function loadImageDimensions(
  src: string,
): Promise<{ w: number; h: number } | null> {
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => resolve({ w: img.naturalWidth, h: img.naturalHeight });
    img.onerror = () => resolve(null);
    img.src = src;
  });
}

/** Each field's status as the review opens: the plugin's value against the
 *  saved one. */
export function initialFieldStatuses(
  defaults: IdentifyDefaults,
  coverStatus: FieldStatus,
): Record<FieldKey, FieldStatus> {
  return {
    title: defaults.title.status,
    subtitle: defaults.subtitle.status,
    authors: defaults.authors.status,
    series: defaults.series.status,
    genres: defaults.genres.status,
    tags: defaults.tags.status,
    description: defaults.description.status,
    cover: coverStatus,
    name: defaults.name.status,
    narrators: defaults.narrators.status,
    publisher: defaults.publisher.status,
    language: defaults.language.status,
    release_date: defaults.releaseDate.status,
    url: defaults.url.status,
    identifiers: defaults.identifiers.status,
    abridged: defaults.abridged.status,
  };
}

/** Which rows start checked. With bookFieldsOff, as for a File that isn't
 *  the first of its Book, every Book field starts unchecked. */
export function initialDecisionsFor({
  statuses,
  bookFieldSource,
  isDisabled,
  bookFieldsOff,
}: {
  statuses: Record<FieldKey, FieldStatus>;
  bookFieldSource: Record<BookFieldKey, string | undefined>;
  isDisabled: (k: FieldKey) => boolean;
  bookFieldsOff?: boolean;
}): Record<FieldKey, boolean> {
  const out = {} as Record<FieldKey, boolean>;
  for (const k of [...BOOK_FIELDS, ...FILE_FIELDS] as FieldKey[]) {
    const scope = fieldScope(k);
    if (isDisabled(k) || (bookFieldsOff && scope === "book")) {
      out[k] = false;
      continue;
    }
    out[k] = defaultDecision({
      scope,
      status: statuses[k],
      fieldSource:
        scope === "book" ? bookFieldSource[k as BookFieldKey] : undefined,
    });
  }
  return out;
}

/** The review's values and checked rows, as the user has left them. */
export interface IdentifyDraft {
  title: string;
  subtitle: string;
  description: string;
  authors: AuthorEntry[];
  narrators: string[];
  seriesEntries: SeriesEntry[];
  genres: string[];
  tags: string[];
  publisher: string;
  releaseDate: string;
  url: string;
  language: string;
  abridged: boolean | null;
  identifiers: IdentifierEntry[];
  name: string;
  decisions: Record<FieldKey, boolean>;
  /** The cover the user picked, or null for the default. */
  coverSelection: "current" | "new" | null;
}

/** The draft a review starts with. */
export function defaultDraft(
  defaults: IdentifyDefaults,
  decisions: Record<FieldKey, boolean>,
): IdentifyDraft {
  return {
    title: defaults.title.value,
    subtitle: defaults.subtitle.value,
    description: defaults.description.value,
    authors: defaults.authors.value,
    narrators: defaults.narrators.value,
    seriesEntries: defaults.series.value.map((entry) => ({ ...entry })),
    genres: defaults.genres.value,
    tags: defaults.tags.value,
    publisher: defaults.publisher.value,
    releaseDate: defaults.releaseDate.value,
    url: defaults.url.value,
    language: defaults.language.value,
    abridged: defaults.abridged.value,
    identifiers: defaults.identifiers.value,
    name: defaults.name.value,
    decisions,
    coverSelection: null,
  };
}

/** Why the draft can't be applied, if it can't. */
export function draftError(draft: IdentifyDraft): string | undefined {
  if (draft.decisions.title && !draft.title.trim()) {
    return "Title cannot be blank";
  }
  return draft.decisions.series
    ? validateSeriesEntries(draft.seriesEntries)?.message
    : undefined;
}

/** What applying the draft sends. */
export function identifyApplyPayload({
  book,
  fileId,
  result,
  draft,
  coverSelection,
  defaultIdentifiers,
  cover,
}: {
  book: Book;
  fileId?: number;
  result: PluginSearchResult;
  draft: IdentifyDraft;
  /** The cover picked, the draft's or the default. */
  coverSelection: "current" | "new";
  /** The identifiers the review proposed. */
  defaultIdentifiers: IdentifierEntry[];
  cover: Pick<CoverSources, "newCoverUrl" | "newCoverPage">;
}): PluginApplyPayload {
  const { decisions } = draft;
  const fields: Record<string, unknown> = {};
  // Intent compares the final value to the raw Plugin Proposal (ADR 0006);
  // for identifiers, the proposal also holds the File's kept entries. The
  // server decides whether it is a no-op against stored metadata.
  const sources: SourceIntents = {};
  if (decisions.title) {
    fields.title = draft.title;
    sources.title = scalarSourceIntent(draft.title, result.title);
  }
  if (decisions.subtitle) {
    fields.subtitle = draft.subtitle;
    sources.subtitle = scalarSourceIntent(draft.subtitle, result.subtitle);
  }
  if (decisions.description) {
    fields.description = draft.description;
    sources.description = scalarSourceIntent(
      draft.description,
      result.description,
    );
  }
  if (decisions.authors) {
    fields.authors = draft.authors.map((a) => ({ name: a.name, role: a.role }));
    sources.authors = authorsEqual(draft.authors, result.authors ?? [])
      ? SourceIntentPlugin
      : SourceIntentUser;
  }
  if (decisions.narrators) {
    fields.narrators = draft.narrators;
    sources.narrators = orderedNamesEqual(
      draft.narrators,
      result.narrators ?? [],
    )
      ? SourceIntentPlugin
      : SourceIntentUser;
  }
  if (decisions.series) {
    const finalSeries = draft.seriesEntries.filter((s) => s.name.trim());
    fields.series = finalSeries.map((s) => ({
      name: s.name,
      number: s.number !== "" ? parseFloat(s.number) : undefined,
      series_number_end:
        s.numberEnd !== "" ? parseFloat(s.numberEnd) : undefined,
      series_number_unit: s.unit !== "" ? s.unit : undefined,
    }));
    sources.series = seriesEntriesEqual(
      finalSeries,
      proposedSeriesEntries(result),
    )
      ? SourceIntentPlugin
      : SourceIntentUser;
  }
  if (decisions.genres) {
    fields.genres = draft.genres;
    sources.genres = nameSetsEqual(draft.genres, result.genres ?? [])
      ? SourceIntentPlugin
      : SourceIntentUser;
  }
  if (decisions.tags) {
    fields.tags = draft.tags;
    sources.tags = nameSetsEqual(draft.tags, result.tags ?? [])
      ? SourceIntentPlugin
      : SourceIntentUser;
  }
  if (decisions.publisher) {
    fields.publisher = draft.publisher;
    sources.publisher = scalarSourceIntent(draft.publisher, result.publisher);
  }
  if (decisions.release_date) {
    fields.release_date = draft.releaseDate;
    sources.release_date = scalarSourceIntent(
      draft.releaseDate,
      result.release_date?.split("T")[0],
    );
  }
  if (decisions.url) {
    fields.url = draft.url;
    sources.url = scalarSourceIntent(draft.url, result.url);
  }
  if (decisions.language) {
    fields.language = draft.language;
    sources.language = scalarSourceIntent(draft.language, result.language);
  }
  if (decisions.abridged) {
    fields.abridged = draft.abridged;
    sources.abridged = booleanSourceIntent(draft.abridged, result.abridged);
  }
  if (decisions.identifiers) {
    const proposedIdentifiers = result.identifiers ?? [];
    fields.identifiers = draft.identifiers.map((id) => ({
      type: id.type,
      value: id.value,
      source: identifierEntryIntent(id, proposedIdentifiers),
    }));
    sources.identifiers = identifierCollectionIntent(
      draft.identifiers,
      defaultIdentifiers,
    );
  }
  if (decisions.cover && coverSelection === "new") {
    if (cover.newCoverUrl) {
      fields.cover_url = cover.newCoverUrl;
    } else if (cover.newCoverPage != null) {
      fields.cover_page = cover.newCoverPage;
    }
  }

  const payload: PluginApplyPayload = {
    book_id: book.id,
    file_id: fileId,
    fields,
    sources,
    plugin_scope: result.plugin_scope,
    plugin_id: result.plugin_id,
  };
  if (decisions.name) {
    payload.file_name = draft.name;
    sources[SourcesKeyFileName] = scalarSourceIntent(draft.name, result.title);
  }
  return payload;
}

/**
 * What the review of result would apply to the Book's File: the draft the
 * user left, or, without one, what it starts with, once the covers it
 * compares have loaded. An error when the review couldn't be applied as
 * it stands, such as with a blank title.
 */
export async function reviewPayload({
  book,
  fileId,
  result,
  draft,
  bookFieldsOff,
  pageUrl,
}: {
  book: Book;
  fileId?: number;
  result: PluginSearchResult;
  draft?: IdentifyDraft;
  bookFieldsOff?: boolean;
  pageUrl: (file: File, page: number) => string;
}): Promise<{ payload: PluginApplyPayload } | { error: string }> {
  const file = findFile(book, fileId);
  const isDisabled = fieldDisabledFor(result);
  const defaults = identifyDefaults(
    book,
    file,
    result,
    currentValues(book, file),
  );
  const cover = coverSources(file, result, pageUrl);
  const load = async (src: string | undefined): Promise<ImageState> =>
    src && !cover.isPageBasedCoverChoice
      ? { dims: await loadImageDimensions(src), settled: true }
      : { dims: null, settled: true };
  const [currentCover, newCover] = await Promise.all([
    load(cover.currentCoverUrl),
    load(cover.newCoverPreviewUrl),
  ]);
  const choice = coverChoice(
    cover,
    currentCover,
    newCover,
    isDisabled("cover"),
  );
  const used =
    draft ??
    defaultDraft(
      defaults,
      initialDecisionsFor({
        statuses: initialFieldStatuses(defaults, choice.coverStatus),
        bookFieldSource: bookFieldSources(book),
        isDisabled,
        bookFieldsOff,
      }),
    );
  const error = draftError(used);
  if (error) return { error };
  return {
    payload: identifyApplyPayload({
      book,
      fileId,
      result,
      draft: used,
      coverSelection: used.coverSelection ?? choice.defaultCoverSelection,
      defaultIdentifiers: defaults.identifiers.value,
      cover,
    }),
  };
}
