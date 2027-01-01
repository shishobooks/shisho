import {
  ThumbnailRenderKey,
  ThumbnailSize128,
  ThumbnailSize256,
  ThumbnailSize512,
  ThumbnailSize1024,
  ThumbnailSize2048,
  type Book,
  type File,
  type Series,
  type ThumbnailAspect,
  type ThumbnailSize,
} from "@/types";

// Cover endpoints are served `private, max-age=31536000, immutable`, so the
// browser never revalidates a cover URL it has seen. Every cover URL carries a
// `?v=` cache key that changes when the cover does, and every one is built
// here so no call site can leave the key off. See "Image URLs" in
// app/AGENTS.md.

/** The fields of a book a cover URL depends on. */
export type CoverSourceBook = Pick<Book, "id" | "cover_cache_key">;

/** The fields of a series a cover URL depends on. */
export type CoverSourceSeries = Pick<Series, "id" | "cover_cache_key">;

/** The fields of a file a cover or page URL depends on. */
export type CoverSourceFile = Pick<File, "id" | "updated_at">;

/**
 * The cache key for anything served from a file: its `updated_at` in epoch
 * milliseconds. File covers and page images share it.
 *
 * Every rescan that re-reads a changed file bumps `updated_at`, and the same
 * scan drops the server's cached pages. Unrelated metadata edits also bump
 * it, which only costs a refetch. A size-plus-mtime key would churn less but
 * would not change on a forced refresh, the manual fix after a replacement
 * that kept size and mtime.
 */
export const fileCacheKey = (file: Pick<File, "updated_at">): number =>
  new Date(file.updated_at).getTime();

/**
 * Whether a book or series has a cover to fetch. The server sends an empty
 * `cover_cache_key` when none of its files has one, and the cover URL then
 * only 404s, so show a placeholder without asking.
 */
export const hasCover = (
  source: Pick<CoverSourceBook | CoverSourceSeries, "cover_cache_key">,
): boolean => !!source.cover_cache_key;

/**
 * The book cover URL, keyed on the backend-computed `cover_cache_key`, which
 * changes only when the file the cover is chosen from changes.
 */
export const bookCoverUrl = (book: CoverSourceBook): string =>
  `/api/books/${book.id}/cover?v=${book.cover_cache_key}`;

/** The series cover URL, keyed like a book cover. */
export const seriesCoverUrl = (series: CoverSourceSeries): string =>
  `/api/series/${series.id}/cover?v=${series.cover_cache_key}`;

/**
 * The upload file a File in the preview of an Upload's Book is made of, by
 * the negative id the preview gives it, or undefined for a library's File.
 */
export const previewUploadFileId = (file: Pick<File, "id">) =>
  file.id < 0 ? -file.id : undefined;

/**
 * The file cover URL, keyed on the file's `updated_at`. A File in the
 * preview of an Upload's Book shows the cover of the file held for it.
 */
export const fileCoverUrl = (file: CoverSourceFile): string => {
  const held = previewUploadFileId(file);
  return held !== undefined
    ? `/api/uploads/current/files/${held}/cover?v=${fileCacheKey(file)}`
    : `/api/books/files/${file.id}/cover?v=${fileCacheKey(file)}`;
};

/**
 * The endpoint a new file cover is POSTed to. It carries no cache key, so
 * never render it: show the cover through `fileCoverUrl`.
 */
export const fileCoverUploadUrl = (fileId: number): string =>
  `/api/books/files/${fileId}/cover`;

const shareBase = (token: string) => `/api/share/${encodeURIComponent(token)}`;

/** The book cover a Share Link serves, keyed like `bookCoverUrl`. */
export const shareBookCoverUrl = (
  token: string,
  book: CoverSourceBook,
): string => `${shareBase(token)}/cover?v=${book.cover_cache_key}`;

/** A file cover a Share Link serves, keyed like `fileCoverUrl`. */
export const shareFileCoverUrl = (
  token: string,
  file: CoverSourceFile,
): string =>
  `${shareBase(token)}/files/${file.id}/cover?v=${fileCacheKey(file)}`;

// Go owns the allowed tiers and render version. Declaring a tier does not
// generate it on the server; only the selected one is requested.
export const COVER_THUMBNAIL_SIZES = [
  ThumbnailSize128,
  ThumbnailSize256,
  ThumbnailSize512,
  ThumbnailSize1024,
  ThumbnailSize2048,
] as const;

/**
 * The smallest tier that fills `cssPixels` on this screen, or undefined
 * above the largest, where the original is the better image.
 */
export const thumbnailSizeFor = (
  cssPixels: number,
): ThumbnailSize | undefined => {
  const pixels = Math.ceil(cssPixels * (window.devicePixelRatio || 1));
  return COVER_THUMBNAIL_SIZES.find((size) => size >= pixels);
};

/** Adds a thumbnail size while retaining the original cover's cache key. */
export const coverThumbnailUrl = (
  url: string,
  size: ThumbnailSize,
  aspect?: ThumbnailAspect,
): string => {
  const [path, query] = url.split("?");
  const params = new URLSearchParams(query);
  params.set("size", String(size));
  if (aspect) params.set("aspect", aspect);
  params.set("r", ThumbnailRenderKey);
  return `${path}?${params.toString()}`;
};
