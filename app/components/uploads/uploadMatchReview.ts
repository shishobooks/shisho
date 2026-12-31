// What an Upload's matches would change, worked out in the browser as
// Identify's review works it out, from the preview of each Book and the
// result and review the user left for each File (ADR 0040).
import type { QueryClient } from "@tanstack/react-query";

import {
  currentValues,
  fieldScope,
  findFile,
  reviewPayload,
  type FieldKey,
  type IdentifyDraft,
} from "@/components/library/identify-review";
import { bestMatch } from "@/components/library/identify-utils";
import { humanizeField } from "@/components/pages/review-criteria-utils";
import { languageLabel } from "@/constants/languages";
import type { PluginSearchResult } from "@/hooks/queries/plugins";
import { fetchUploadBookPreview } from "@/hooks/queries/uploads";
import type {
  Book,
  File,
  PluginApplyPayload,
  SeriesNumberUnit,
  TakenMatch,
  UploadMatchResponse,
} from "@/types";
import { formatAuthorCredits } from "@/utils/authorRoles";
import {
  formatDate,
  formatIdentifierType,
  formatMetadataFieldLabel,
  METADATA_FIELD_LABELS,
} from "@/utils/format";
import { seriesNumberLabel } from "@/utils/seriesNumber";

/** The result a File's match uses: the one picked, else the best. */
export const resultOf = (
  match: UploadMatchResponse,
): PluginSearchResult | undefined =>
  match.picked ?? bestMatch(match.results?.results ?? []);

/** The review the user left for a match, for the result it uses. */
export const draftOf = (match: UploadMatchResponse) =>
  (match.draft ?? undefined) as IdentifyDraft | undefined;

// A value as JSON with its keys in order, so the same value reads the same
// however it was put together.
const stableJSON = (value: unknown): string =>
  JSON.stringify(value, (_key, v: unknown) =>
    v && typeof v === "object" && !Array.isArray(v)
      ? Object.fromEntries(
          Object.entries(v as Record<string, unknown>).sort(([a], [b]) =>
            a < b ? -1 : a > b ? 1 : 0,
          ),
        )
      : v,
  );

/**
 * Whether two results are the same one: two editions from one plugin can
 * share a title and a score, and differ in everything else.
 */
export const sameResult = (a: PluginSearchResult, b: PluginSearchResult) =>
  stableJSON(a) === stableJSON(b);

/** Whether a result scores under what a scan of its library takes. */
export const isWeak = (result: PluginSearchResult) =>
  result.confidence != null &&
  result.confidence_threshold != null &&
  result.confidence < result.confidence_threshold;

/** Whether a File keeps its own metadata: its match skipped, or every match. */
export const skips = (match: UploadMatchResponse, allSkipped: boolean) =>
  allSkipped || match.skipped;

/** Whether adding takes a File's match: not skipped, and with a result. */
export const takesMatch = (match: UploadMatchResponse, allSkipped = false) =>
  !skips(match, allSkipped) && match.status === "found" && !!resultOf(match);

/** What applying a match would send, or why it can't be applied. */
export const matchPayload = (
  book: Book,
  match: UploadMatchResponse,
  pageUrl: (file: File, page: number) => string,
) => {
  const result = resultOf(match);
  if (!result) return Promise.resolve(undefined);
  return reviewPayload({
    book,
    fileId: match.preview_file_id,
    result,
    draft: draftOf(match),
    bookFieldsOff: !match.sets_book,
    pageUrl,
  });
};

/**
 * The matches adding takes, worked out from each Book's preview, or the
 * first reason one can't be applied, named by its file. One that changes
 * nothing is taken too: it still identified its file.
 */
export const takenMatches = async (
  queryClient: QueryClient,
  matches: UploadMatchResponse[],
  pageUrl: (file: File, page: number) => string,
  nameOf: (match: UploadMatchResponse) => string,
  allSkipped = false,
): Promise<{ taken: TakenMatch[] } | { error: string }> => {
  const taken: TakenMatch[] = [];
  for (const match of matches.filter((m) => takesMatch(m, allSkipped))) {
    const preview = await fetchUploadBookPreview(
      queryClient,
      match.upload_book_id,
    );
    const out = await matchPayload(preview, match, pageUrl);
    if (!out) continue;
    if ("error" in out) return { error: `${nameOf(match)}: ${out.error}` };
    taken.push({
      file_id: match.upload_file_id,
      fields: out.payload.fields,
      file_name: out.payload.file_name,
      sources: out.payload.sources,
      plugin_scope: out.payload.plugin_scope,
      plugin_id: out.payload.plugin_id,
    });
  }
  return { taken };
};

/**
 * A change a match makes that the list of matches names, as text, and for
 * a field the site shows as pills, as each pill's text.
 */
export type MatchChange =
  | { key: "cover"; label: string; to: string }
  | {
      key: string;
      label: string;
      from?: string;
      to: string;
      fromItems?: string[];
      toItems?: string[];
    };

// A field's name as Identify's review labels it.
const fieldLabel = (key: string) => {
  if (key === "file_name") return "Name";
  if (key === "cover") return formatMetadataFieldLabel("cover");
  const camel = key.replace(/_(\w)/g, (_m, c: string) => c.toUpperCase());
  return Object.prototype.hasOwnProperty.call(METADATA_FIELD_LABELS, camel)
    ? METADATA_FIELD_LABELS[camel]
    : humanizeField(key);
};

// Authors as the book page credits them, each role beside the name.
const credits = (list: unknown) =>
  Array.isArray(list)
    ? formatAuthorCredits(
        list.map((v: string | { name?: string; role?: string | null }) =>
          typeof v === "string"
            ? { name: v }
            : { name: String(v.name), role: v.role },
        ),
      )
    : "";

/** Names an identifier's type, as "ASIN", plugin types by their own name. */
export type IdentifierTypeName = (type: string) => string;

// Identifiers with their types, as "ASIN: B003TFE0C2".
const identifierItems = (list: unknown, typeName: IdentifierTypeName) =>
  Array.isArray(list)
    ? list.map(
        (v: { type: string; value: string }) =>
          `${typeName(v.type)}: ${v.value}`,
      )
    : [];

// Each name of a list of genres or tags.
const nameItems = (list: unknown): string[] =>
  Array.isArray(list)
    ? list.map((v) =>
        typeof v === "string" ? v : String((v as { name?: string }).name),
      )
    : [];

// As the book page shows a series: its number, a range, or a comic's
// volume or chapter.
const seriesText = (list: unknown, fileType?: string) =>
  Array.isArray(list)
    ? list
        .map(
          (s: {
            name: string;
            number?: number;
            series_number_end?: number;
            series_number_unit?: SeriesNumberUnit;
          }) => {
            const number = seriesNumberLabel(
              s.number,
              s.series_number_end,
              s.series_number_unit,
              fileType,
            );
            return number ? `${s.name} ${number}` : s.name;
          },
        )
        .join(", ")
    : "";

// A field's value as the book page shows it: a date in words, a language
// by its name.
const shownValue = (key: string, value: unknown): string => {
  const text = listText(value);
  if (!text) return text;
  if (key === "release_date") return formatDate(text);
  if (key === "language") return languageLabel(text);
  return text;
};

// A value as text, a list's items joined.
const listText = (value: unknown): string => {
  if (Array.isArray(value)) {
    return value
      .map((v) =>
        typeof v === "string"
          ? v
          : String(
              (v as { name?: string; value?: string }).name ??
                (v as { value?: string }).value,
            ),
      )
      .join(", ");
  }
  return `${value ?? ""}`;
};

// What a File holds now for a field outside the headline ones.
const restFrom = (
  key: string,
  book: Book,
  file: File | undefined,
  current: ReturnType<typeof currentValues>,
): string | undefined => {
  switch (key) {
    case "description":
      return book.description || undefined;
    case "narrators":
      return current.narrators.join(", ") || undefined;
    case "publisher":
      return file?.publisher?.name || undefined;
    case "release_date":
      return file?.release_date || undefined;
    case "url":
      return file?.url || undefined;
    case "language":
      return file?.language || undefined;
    case "abridged":
      return file?.abridged == null ? undefined : yesNo(file.abridged);
  }
  return undefined;
};

const yesNo = (value: unknown) => (value ? "Yes" : "No");

// The fields shown by name in a Book's list; the rest are counted.
const HEADLINE = new Set(["title", "subtitle", "authors", "series", "cover"]);

/**
 * Every change one File's match makes, in the order the payload lists
 * them, each with what the File or its Book holds now. The cover is one
 * change whether it comes from a URL or a page.
 */
export const fileChanges = (
  book: Book,
  match: UploadMatchResponse,
  payload: PluginApplyPayload,
  coverUrl: (match: UploadMatchResponse, payload: PluginApplyPayload) => string,
  typeName: IdentifierTypeName = (type) => formatIdentifierType(type),
): MatchChange[] => {
  const file = findFile(book, match.preview_file_id);
  const current = currentValues(book, file);
  const fields = payload.fields as Record<string, unknown>;
  const out: MatchChange[] = [];
  let cover = false;
  for (const key of Object.keys(fields)) {
    const value = fields[key];
    switch (key) {
      case "title":
        out.push({
          key,
          label: fieldLabel("title"),
          from: book.title,
          to: `${value}`,
        });
        break;
      case "subtitle":
        out.push({
          key,
          label: fieldLabel("subtitle"),
          from: book.subtitle || undefined,
          to: `${value}`,
        });
        break;
      case "authors":
        out.push({
          key,
          label: fieldLabel("authors"),
          from: credits(current.authors) || undefined,
          to: credits(value),
        });
        break;
      case "series":
        out.push({
          key,
          label: fieldLabel("series"),
          from:
            seriesText(
              current.series.map((s) => ({
                name: s.name,
                number: s.number === "" ? undefined : Number(s.number),
                series_number_end:
                  s.numberEnd === "" ? undefined : Number(s.numberEnd),
                series_number_unit: s.unit === "" ? undefined : s.unit,
              })),
              file?.file_type,
            ) || undefined,
          to: seriesText(value, file?.file_type),
        });
        break;
      case "identifiers":
      case "genres":
      case "tags": {
        const items = (list: unknown) =>
          key === "identifiers"
            ? identifierItems(list, typeName)
            : nameItems(list);
        const fromItems = items(current[key]);
        const toItems = items(value);
        out.push({
          key,
          label: fieldLabel(key),
          from: fromItems.join(", ") || undefined,
          to: toItems.join(", "),
          fromItems,
          toItems,
        });
        break;
      }
      case "cover_url":
      case "cover_page":
        if (cover) break;
        cover = true;
        out.push({
          key: "cover",
          label: fieldLabel("cover"),
          to: coverUrl(match, payload),
        });
        break;
      default: {
        const from = restFrom(key, book, file, current);
        out.push({
          key,
          label: fieldLabel(key),
          from: from === undefined ? undefined : shownValue(key, from),
          to: key === "abridged" ? yesNo(value) : shownValue(key, value),
        });
      }
    }
  }
  if (payload.file_name !== undefined) {
    out.push({
      key: "file_name",
      label: fieldLabel("file_name"),
      from: file?.name || undefined,
      to: payload.file_name,
    });
  }
  return out;
};

/**
 * What a Book's matches change that matters most, in the order shown: its
 * title, subtitle, authors, series, and cover, the rest only counted, or
 * the first two of the rest when it has none of those but the cover. A
 * colon in a title is part of it, never a subtitle.
 */
export const summarizeChanges = (
  book: Book,
  payloads: { match: UploadMatchResponse; payload: PluginApplyPayload }[],
  coverUrl: (match: UploadMatchResponse, payload: PluginApplyPayload) => string,
  typeName?: IdentifierTypeName,
) => {
  const shown: MatchChange[] = [];
  const rest: MatchChange[] = [];
  let more = 0;
  // In the order Add applies them: the File that sets the Book's details
  // first, so a later File whose Book fields are ticked has the Book's
  // last word on them. A field of the File's own shows the first File's.
  const ordered = [...payloads].sort(
    (a, b) => Number(b.match.sets_book) - Number(a.match.sets_book),
  );
  for (const { match, payload } of ordered) {
    for (const change of fileChanges(
      book,
      match,
      payload,
      coverUrl,
      typeName,
    )) {
      // Each File's new name counts, as each File gets its own.
      if (change.key === "file_name") {
        more++;
        continue;
      }
      const list = HEADLINE.has(change.key) ? shown : rest;
      const at = list.findIndex((c) => c.key === change.key);
      if (at < 0) list.push(change);
      else if (fieldScope(change.key as FieldKey) === "book") list[at] = change;
    }
  }
  const named = shown.every((c) => c.key === "cover") ? rest.slice(0, 2) : [];
  return {
    shown: [...shown, ...named],
    more: more + rest.length - named.length,
  };
};

/** How far a Book's matches have been gone through. */
export type ReviewStatus = "none" | "todo" | "partly" | "reviewed";

/**
 * How far a Book's matches have been gone through: those it takes, each
 * accepted or not. A Book whose every File keeps its own metadata has none.
 */
export const reviewStatus = (
  matches: UploadMatchResponse[],
  allSkipped: boolean,
): { status: ReviewStatus; reviewed: number; total: number } => {
  const open = matches.filter(
    (m) => !skips(m, allSkipped) && m.status !== "searching",
  );
  const total = open.length;
  const reviewed = open.filter((m) => m.reviewed).length;
  const status: ReviewStatus =
    total === 0
      ? "none"
      : reviewed === total
        ? "reviewed"
        : reviewed > 0
          ? "partly"
          : "todo";
  return { status, reviewed, total };
};
