// What an Upload's matches would change, worked out in the browser as
// Identify's review works it out, from the preview of each Book and the
// result and review the user left for each File (ADR 0040).
import type { QueryClient } from "@tanstack/react-query";

import {
  currentValues,
  findFile,
  reviewPayload,
  type IdentifyDraft,
} from "@/components/library/identify-review";
import { bestMatch } from "@/components/library/identify-utils";
import type { PluginSearchResult } from "@/hooks/queries/plugins";
import { fetchUploadBookPreview } from "@/hooks/queries/uploads";
import type {
  Book,
  File,
  PluginApplyPayload,
  TakenMatch,
  UploadMatchResponse,
} from "@/types";
import { formatSeriesNumber } from "@/utils/seriesNumber";

/** The result a File's match uses: the one picked, else the best. */
export const resultOf = (
  match: UploadMatchResponse,
): PluginSearchResult | undefined =>
  match.picked ?? bestMatch(match.results?.results ?? []);

/** The review the user left for a match, for the result it uses. */
export const draftOf = (match: UploadMatchResponse) =>
  (match.draft ?? undefined) as IdentifyDraft | undefined;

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

/** Whether a payload changes anything. */
const changesSomething = (payload: PluginApplyPayload) =>
  Object.keys(payload.fields).length > 0 || payload.file_name !== undefined;

/**
 * The matches adding takes, worked out from each Book's preview, or the
 * first reason one can't be applied, named by its file.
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
    const out = await matchPayload(preview.book, match, pageUrl);
    if (!out) continue;
    if ("error" in out) return { error: `${nameOf(match)}: ${out.error}` };
    if (!changesSomething(out.payload)) continue;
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

/** A change a match makes that the list of matches names. */
export type MatchChange =
  | { key: "cover"; label: string; to: string }
  | { key: string; label: string; from?: string; to: string };

const names = (list: unknown) =>
  Array.isArray(list)
    ? list
        .map((v) =>
          typeof v === "string" ? v : String((v as { name?: string }).name),
        )
        .join(", ")
    : "";

const seriesText = (list: unknown) =>
  Array.isArray(list)
    ? list
        .map((s: { name: string; number?: number }) =>
          s.number != null
            ? `${s.name} #${formatSeriesNumber(s.number, null, null, null)}`
            : s.name,
        )
        .join(", ")
    : "";

// The other fields a match can change, named when a Book has none of the
// ones that matter most, as one joining a library's Book changes only its
// file's.
const OTHER_LABELS: Record<string, string> = {
  description: "Description",
  publisher: "Publisher",
  imprint: "Imprint",
  identifiers: "Identifiers",
  genres: "Genres",
  tags: "Tags",
  narrators: "Narrators",
  release_date: "Release date",
  language: "Language",
  url: "URL",
};

// A short form of what a field becomes, for a line of the list.
const shortValue = (value: unknown): string => {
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
  const text = `${value ?? ""}`;
  return text.length > 60 ? `${text.slice(0, 59)}…` : text;
};

/** A field's name, as a label: "page_count" is "Page count". */
const labelOf = (key: string) => {
  const words = key.replace(/_/g, " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
};

/**
 * What a Book's matches change that matters most, in the order shown: its
 * title, subtitle, authors, series, and cover, the rest only counted, or
 * the first two of the rest when it has none of those. A colon in a title
 * is part of it, never a subtitle.
 */
export const summarizeChanges = (
  book: Book,
  payloads: { match: UploadMatchResponse; payload: PluginApplyPayload }[],
  coverUrl: (match: UploadMatchResponse, payload: PluginApplyPayload) => string,
) => {
  const shown: MatchChange[] = [];
  const rest: MatchChange[] = [];
  const seen = new Set<string>();
  let more = 0;
  // The File that sets the Book's details first, so its value is the one
  // shown for a field two Files change.
  const ordered = [...payloads].sort(
    (a, b) => Number(b.match.sets_book) - Number(a.match.sets_book),
  );
  for (const { match, payload } of ordered) {
    const file = findFile(book, match.preview_file_id);
    const current = currentValues(book, file);
    const fields = payload.fields as Record<string, unknown>;
    for (const key of Object.keys(fields)) {
      if (seen.has(key)) continue;
      seen.add(key);
      const value = fields[key];
      switch (key) {
        case "title":
          shown.push({ key, label: "Title", from: book.title, to: `${value}` });
          break;
        case "subtitle":
          shown.push({
            key,
            label: "Subtitle",
            from: book.subtitle || undefined,
            to: `${value}`,
          });
          break;
        case "authors":
          shown.push({
            key,
            label: "Authors",
            from: names(current.authors) || undefined,
            to: names(value),
          });
          break;
        case "series":
          shown.push({
            key,
            label: "Series",
            from:
              seriesText(
                current.series.map((s) => ({
                  name: s.name,
                  number: s.number === "" ? undefined : Number(s.number),
                })),
              ) || undefined,
            to: seriesText(value),
          });
          break;
        case "cover_url":
        case "cover_page":
          shown.push({
            key: "cover",
            label: "Cover",
            to: coverUrl(match, payload),
          });
          break;
        default:
          rest.push({
            key,
            label: OTHER_LABELS[key] ?? labelOf(key),
            to: shortValue(value),
          });
      }
    }
    if (payload.file_name !== undefined) more++;
  }
  const named = shown.length === 0 ? rest.slice(0, 2) : [];
  return {
    shown: [...shown, ...named],
    more: more + rest.length - named.length,
  };
};
