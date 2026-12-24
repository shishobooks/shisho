import { differenceInCalendarDays, formatDistance, startOfDay } from "date-fns";

// Shared formatting utilities

import {
  FileTypeKePub,
  ReadingDirectionRTL,
  type ReadingDirection,
} from "@/types";

/**
 * Formats bytes into a human-readable size in 1024-byte units, rounded to two
 * decimals. Values past the largest unit stay in terabytes.
 * @example formatFileSize(1024) // "1 KB"
 * @example formatFileSize(2 * 1024 ** 4) // "2 TB"
 */
export const formatFileSize = (bytes: number): string => {
  const sizes = ["B", "KB", "MB", "GB", "TB"];
  if (bytes <= 0) return "0 B";
  const i = Math.min(
    sizes.length - 1,
    Math.max(0, Math.floor(Math.log(bytes) / Math.log(1024))),
  );
  return `${Math.round((bytes / 1024 ** i) * 100) / 100} ${sizes[i]}`;
};

/**
 * The label for a file: the server-resolved display_name (a supplement's is
 * its filename), or the file type when the file has neither a name nor a
 * path, which happens only in the Share Link payload.
 * @example fileLabel({ display_name: "", file_type: "epub" }) // "EPUB"
 */
export const fileLabel = (file: {
  display_name: string;
  file_type: string;
}): string => file.display_name || fileTypeLabel(file.file_type);

/**
 * The title a reader sees for one file: its name when set, otherwise the
 * book's title, even when the book has only one file. Matches the server's
 * File.ResolveTitle, so a whitespace-only name does not count. Unlike
 * fileLabel it never falls back to the filename.
 * @example fileTitle({ name: "Special Edition" }, "Book") // "Special Edition"
 * @example fileTitle({ name: "" }, "Book") // "Book"
 */
export const fileTitle = (file: { name?: string }, bookTitle = ""): string =>
  file.name?.trim() ? file.name : bookTitle;

/**
 * How a File Type is written for people: KePub in Kobo's casing, every other
 * in capitals.
 * @example fileTypeLabel("kepub") // "KePub"
 * @example fileTypeLabel("cbz") // "CBZ"
 */
export const fileTypeLabel = (fileType: string): string =>
  fileType === FileTypeKePub ? "KePub" : fileType.toUpperCase();

/**
 * Names a Page-based File's Reading Direction. A File with none runs left to
 * right.
 */
export const readingDirectionLabel = (
  direction: ReadingDirection | null | undefined,
): string =>
  direction === ReadingDirectionRTL ? "Right to left" : "Left to right";

/**
 * Formats a page count with the right plural.
 * @example formatPageCount(1) // "1 page"
 * @example formatPageCount(1200) // "1,200 pages"
 */
export const formatPageCount = (count: number): string =>
  formatCount(count, "page");

const compactNumber = new Intl.NumberFormat(undefined, { notation: "compact" });

/**
 * Formats a reflowable ebook's word count in the ballpark: exact under a
 * thousand, then rounded to thousands, millions, or billions. The count
 * takes in front and back matter, so the exact figure means little; show it
 * on hover with formatExactWordCount.
 * @example formatWordCount(850) // "850 words"
 * @example formatWordCount(29327) // "29K words"
 * @example formatWordCount(1234567) // "1.2M words"
 */
export const formatWordCount = (count: number): string =>
  count < 1000
    ? formatCount(count, "word")
    : `${formatCompactNumber(count)} words`;

/**
 * Formats a number in the ballpark: as it is under a thousand, then rounded
 * to thousands, millions, or billions.
 * @example formatCompactNumber(850) // "850"
 * @example formatCompactNumber(2104332) // "2.1M"
 */
export const formatCompactNumber = (count: number): string =>
  count < 1000 ? count.toLocaleString() : compactNumber.format(count);

/**
 * Formats a word count exactly, for where formatWordCount's rounding hides it.
 * @example formatExactWordCount(29327) // "29,327 words"
 */
export const formatExactWordCount = (count: number): string =>
  formatCount(count, "word");

/**
 * Formats a count with its noun, thousands grouped.
 * @example formatCount(18307, "book") // "18,307 books"
 * @example formatCount(1, "person", "people") // "1 person"
 */
export const formatCount = (
  count: number,
  singular: string,
  plural = `${singular}s`,
): string => `${count.toLocaleString()} ${count === 1 ? singular : plural}`;

/**
 * Joins items into an English list with a serial comma.
 * @example formatList(["a", "b", "c"]) // "a, b, and c"
 */
export const formatList = (items: string[]): string => {
  if (items.length <= 1) return items.join("");
  if (items.length === 2) return `${items[0]} and ${items[1]}`;
  return `${items.slice(0, -1).join(", ")}, and ${items[items.length - 1]}`;
};

/**
 * Formats what a person is credited with, leaving out a credit they have none
 * of. A merge moves both, so neither can be dropped when it is nonzero.
 * @example formatPersonCredits(3, 40) // "3 books authored and 40 files narrated"
 * @example formatPersonCredits(0, 40) // "40 files narrated"
 */
export const formatPersonCredits = (
  authoredBooks: number,
  narratedFiles: number,
): string => {
  const authored = formatCount(
    authoredBooks,
    "book authored",
    "books authored",
  );
  const narrated = formatCount(
    narratedFiles,
    "file narrated",
    "files narrated",
  );
  if (narratedFiles === 0) return authored;
  if (authoredBooks === 0) return narrated;
  return `${authored} and ${narrated}`;
};

/**
 * Formats the "Showing" line above a paginated list, with thousands grouped
 * and the noun matching the total, as formatCount does. Returns null for a
 * page past the end, which shows nothing until the pagination footer moves
 * to the last page.
 * @example formatShowingRange(0, 15, 18307, "book", "books") // "Showing 1-15 of 18,307 books"
 * @example formatShowingRange(0, 15, 1, "book", "books") // "Showing 1-1 of 1 book"
 */
export const formatShowingRange = (
  offset: number,
  limit: number,
  total: number,
  singular: string,
  plural: string,
): string | null => {
  if (offset >= total) return null;
  const first = (offset + 1).toLocaleString();
  const last = Math.min(offset + limit, total).toLocaleString();
  return `Showing ${first}-${last} of ${formatCount(total, singular, plural)}`;
};

/**
 * Formats seconds into a human-readable duration string.
 * @example formatDuration(3661) // "1h 1m"
 * @example formatDuration(30) // "<1m"
 */
export const formatDuration = (seconds: number): string => {
  // Some time, but under a minute, would otherwise read as none.
  if (seconds > 0 && seconds < 60) return "<1m";
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (hours > 0) {
    return `${hours}h ${minutes}m`;
  }
  return `${minutes}m`;
};

/**
 * Formats a headline total of time spent, like a year's reading time, in
 * days once it reaches one. A day here is 24 hours of time spent, not a day
 * on the calendar, so show `formatTotalHours` beside it. Smaller figures in
 * breakdowns, and lengths like an audiobook's, stay in `formatDuration`.
 * @example formatTotalDuration(526800) // "6d 2h 20m"
 * @example formatTotalDuration(3661) // "1h 1m"
 */
export const formatTotalDuration = (seconds: number): string => {
  if (seconds < 86400) return formatDuration(seconds);
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  return `${days}d ${hours}h ${minutes}m`;
};

/**
 * The hours to show beside a `formatTotalDuration` that went to days, or
 * undefined when it didn't.
 * @example formatTotalHours(526800) // "146h 20m"
 */
export const formatTotalHours = (seconds: number): string | undefined =>
  seconds >= 86400 ? formatDuration(seconds) : undefined;

/**
 * Formats the time between two ISO timestamps, or from `start` until now when
 * `end` is omitted, as milliseconds, seconds, or minutes and seconds.
 * @example formatElapsed("2024-01-01T00:00:00Z", "2024-01-01T00:03:05Z") // "3m 5s"
 */
export const formatElapsed = (start: string, end?: string | null): string => {
  const endMs = end ? new Date(end).getTime() : Date.now();
  const durationMs = endMs - new Date(start).getTime();
  if (durationMs < 1000) {
    return `${durationMs}ms`;
  }
  const seconds = Math.floor(durationMs / 1000);
  if (seconds < 60) {
    return `${seconds}s`;
  }
  return `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
};

/**
 * Formats a number of seconds into a clock-style media player timestamp.
 * Uses M:SS for durations under an hour and H:MM:SS for longer ones, with
 * seconds truncated (not rounded). Non-finite, NaN, and negative inputs clamp
 * to "0:00" so the player never shows garbage while metadata is loading.
 * @example formatPlayerTime(185) // "3:05"
 * @example formatPlayerTime(3661) // "1:01:01"
 */
export const formatPlayerTime = (seconds: number): string => {
  const total =
    Number.isFinite(seconds) && seconds > 0 ? Math.floor(seconds) : 0;
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const secs = total % 60;

  const ss = String(secs).padStart(2, "0");
  if (hours > 0) {
    const mm = String(minutes).padStart(2, "0");
    return `${hours}:${mm}:${ss}`;
  }
  return `${minutes}:${ss}`;
};

/**
 * A book's title with its subtitle after a colon, for a line with room for
 * one. A book's page shows the subtitle under the title instead.
 * @example titleWithSubtitle("Mistborn", "The Final Empire") // "Mistborn: The Final Empire"
 */
export const titleWithSubtitle = (
  title: string,
  subtitle: string | null | undefined,
): string => (subtitle ? `${title}: ${subtitle}` : title);

/**
 * Formats an ISO date string into a localized date string.
 * @example formatDate("2024-01-15T12:00:00Z") // "Jan 15, 2024" (locale-dependent)
 */
export const formatDate = (dateString: string): string => {
  return new Date(dateString).toLocaleDateString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
};

/**
 * A date's local calendar day as YYYY-MM-DD, the form the API takes days in.
 * @example localDay(new Date(2026, 9, 28, 23, 30)) // "2026-10-28"
 */
export const localDay = (date: Date): string => {
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
};

/**
 * An instant as a calendar day relative to now, in the browser's time zone.
 * A clock running ahead of the browser's reads as today.
 * @example formatDaysAgo("2026-11-01T12:00:00Z") // "yesterday"
 * @example formatDaysAgo("2026-10-28T12:00:00Z") // "5 days ago"
 */
export const formatDaysAgo = (
  instant: string | Date,
  now = new Date(),
): string => {
  const days = differenceInCalendarDays(now, new Date(instant));
  if (days <= 0) return "today";
  if (days === 1) return "yesterday";
  return formatDistance(startOfDay(new Date(instant)), startOfDay(now), {
    addSuffix: true,
  });
};

/**
 * How far an instant is from now, for something due later such as an
 * expiry, and how long ago once it has passed.
 * @example formatTimeUntil(inAWeek) // "in 7 days"
 * @example formatTimeUntil(yesterday) // "1 day ago"
 */
export const formatTimeUntil = (instant: string, now = new Date()): string =>
  formatDistance(new Date(instant), now, { addSuffix: true });

/**
 * A Rating as a number of stars.
 * @example formatRating(4.25) // "4.25"
 * @example formatRating(4) // "4"
 */
export const formatRating = (stars: number): string =>
  stars.toLocaleString(undefined, { maximumFractionDigits: 2 });

/**
 * A calendar month by name, short or in full, optionally with its year.
 * @example formatMonthName(2026, 3) // "Mar"
 * @example formatMonthName(2026, 3, { long: true, withYear: true }) // "March 2026"
 */
export const formatMonthName = (
  year: number,
  month: number,
  {
    long = false,
    withYear = false,
  }: { long?: boolean; withYear?: boolean } = {},
): string =>
  new Date(Date.UTC(year, month - 1, 1)).toLocaleDateString(undefined, {
    month: long ? "long" : "short",
    ...(withYear ? { year: "numeric" } : {}),
    timeZone: "UTC",
  });

/**
 * A calendar day (YYYY-MM-DD) in full, the same in any browser time zone.
 * @example formatLongDay("2026-04-07") // "Tuesday, April 7, 2026"
 */
export const formatLongDay = (day: string): string =>
  new Date(`${day}T12:00:00Z`).toLocaleDateString(undefined, {
    weekday: "long",
    year: "numeric",
    month: "long",
    day: "numeric",
    timeZone: "UTC",
  });

/**
 * A calendar day (YYYY-MM-DD) as its month and day.
 * @example formatShortDay("2026-04-07") // "Apr 7"
 */
export const formatShortDay = (day: string): string =>
  new Date(`${day}T12:00:00Z`).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });

/**
 * An instant's time of day in an IANA time zone, with its date when it
 * falls on another day than `day` (YYYY-MM-DD) there.
 * @example formatDayTime("2026-06-01T04:30:00Z", "2026-06-01", "America/Chicago") // "May 31, 11:30 PM"
 */
export const formatDayTime = (
  instant: string,
  day: string,
  timeZone: string,
): string => {
  const date = new Date(instant);
  const time = date.toLocaleTimeString(undefined, {
    hour: "numeric",
    minute: "2-digit",
    timeZone,
  });
  // en-CA formats a date as YYYY-MM-DD.
  const onDay = new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(date);
  return onDay === day ? time : `${formatShortDay(onDay)}, ${time}`;
};

/**
 * The month and year of a date, as UTC like formatDate.
 * @example formatMonthYear("2024-03-02") // "Mar 2024"
 */
export const formatMonthYear = (dateString: string): string => {
  return new Date(dateString).toLocaleDateString(undefined, {
    year: "numeric",
    month: "short",
    timeZone: "UTC",
  });
};

/**
 * An audio bitrate in kilobits per second.
 * @example formatBitrate(64000) // "64 kbps"
 */
export const formatBitrate = (bitsPerSecond: number): string =>
  `${Math.round(bitsPerSecond / 1000)} kbps`;

/**
 * The year of an ISO date, read in UTC like `formatDate`, so a release dated
 * January 1 does not show as the year before west of UTC.
 * @example formatYear("2015-01-01T00:00:00Z") // "2015"
 */
export const formatYear = (dateString: string): string =>
  String(new Date(dateString).getUTCFullYear());

/**
 * An instant's time of day, as the user's browser shows it, for a time
 * minutes away that needs no date.
 * @example formatTimeOfDay(new Date(2026, 10, 15, 15, 47)) // "3:47 PM" (locale-dependent)
 */
export const formatTimeOfDay = (date: Date): string =>
  date.toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });

/**
 * Formats an ISO datetime string into a localized date+time string in the user's timezone.
 * Includes the short timezone name so it's clear the time is local.
 * @example formatDateTime("2024-01-15T18:30:00Z") // "1/15/2024, 12:30 PM CST" (locale-dependent)
 */
export const formatDateTime = (dateString: string): string => {
  return new Date(dateString).toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    timeZoneName: "short",
  });
};

/**
 * Extracts the filename from a filepath.
 * @example getFilename("/path/to/file.txt") // "file.txt"
 */
export const getFilename = (filepath: string): string => {
  return filepath.split("/").pop() || filepath;
};

/**
 * Formats milliseconds as HH:MM:SS.mmm timestamp.
 * @example formatTimestamp(3661500) // "01:01:01.500"
 */
export const formatTimestamp = (ms: number): string => {
  const hours = Math.floor(ms / 3600000);
  const minutes = Math.floor((ms % 3600000) / 60000);
  const seconds = Math.floor((ms % 60000) / 1000);
  const millis = ms % 1000;

  const hh = String(hours).padStart(2, "0");
  const mm = String(minutes).padStart(2, "0");
  const ss = String(seconds).padStart(2, "0");
  const mmm = String(millis).padStart(3, "0");

  return `${hh}:${mm}:${ss}.${mmm}`;
};

/**
 * Human-readable labels for plugin metadata field names.
 */
export const METADATA_FIELD_LABELS: Record<string, string> = {
  title: "Title",
  subtitle: "Subtitle",
  authors: "Authors",
  narrators: "Narrators",
  series: "Series",
  seriesNumber: "Series Number",
  genres: "Genres",
  tags: "Tags",
  description: "Description",
  publisher: "Publisher",
  url: "URL",
  releaseDate: "Release Date",
  cover: "Cover Image",
  identifiers: "Identifiers",
  language: "Language",
  abridged: "Abridged",
};

/**
 * Formats a metadata field name into a human-readable label.
 * @example formatMetadataFieldLabel("releaseDate") // "Release Date"
 */
export const formatMetadataFieldLabel = (field: string): string => {
  // Own properties only: a name like "constructor" must not find Object's.
  return Object.prototype.hasOwnProperty.call(METADATA_FIELD_LABELS, field)
    ? METADATA_FIELD_LABELS[field]
    : field;
};

/**
 * Formats identifier type codes into human-readable labels.
 * @example formatIdentifierType("isbn_13") // "ISBN-13"
 */
export function formatIdentifierType(
  type: string,
  pluginTypes?: Array<{ id: string; name: string }>,
): string {
  switch (type) {
    case "isbn_10":
      return "ISBN-10";
    case "isbn_13":
      return "ISBN-13";
    case "asin":
      return "ASIN";
    case "uuid":
      return "UUID";
    case "goodreads":
      return "Goodreads";
    case "google":
      return "Google";
    case "other":
      return "Other";
    default: {
      const pluginType = pluginTypes?.find((pt) => pt.id === type);
      if (pluginType) {
        return pluginType.name;
      }
      return type;
    }
  }
}

const confidencePercent = (value: number) => Math.round(value * 100);

/**
 * A plugin result's score and the threshold it is held to, as percents.
 * Whole percents, except where rounding would make a score look equal to the
 * threshold it falls below (0.849 against 0.85): then one decimal place, the
 * score cut down and the threshold rounded up, so the two read apart.
 */
export function confidenceLabels(confidence: number, threshold?: number) {
  if (
    threshold != null &&
    confidence < threshold &&
    confidencePercent(confidence) >= confidencePercent(threshold)
  ) {
    const score = `${(Math.floor(confidence * 1000) / 10).toFixed(1)}%`;
    const shownThreshold = `${(Math.ceil(threshold * 1000) / 10).toFixed(1)}%`;
    // Still equal at a tenth of a percent (0.8499999999999999 against 0.85):
    // say it's under.
    return {
      score: score === shownThreshold ? `<${shownThreshold}` : score,
      threshold: shownThreshold,
    };
  }
  return {
    score: `${confidencePercent(confidence)}%`,
    threshold:
      threshold != null ? `${confidencePercent(threshold)}%` : undefined,
  };
}
