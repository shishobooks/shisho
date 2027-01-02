import type {
  ReadingKind,
  ReadingPace,
  ReadingSource,
  ReadingStatsCount,
  ReadingStatsKind,
  ReadingStatsKindCount,
  ReadingStatsPlace,
  ReadingStatsRatingCount,
} from "@/types";
import { formatCount } from "@/utils/format";
import { formatProgress } from "@/utils/readingStatus";

// The rows of the Reading Stats breakdowns, from the API's counts.

/** One row of a breakdown: a name and how many finished books it counts. */
export interface CountRow {
  /** What selecting the row filters the finished books by. */
  value: string;
  label: string;
  books: number;
}

export const countRows = (counts: ReadingStatsCount[]): CountRow[] =>
  counts.map((count) => ({
    value: count.name,
    label: count.name,
    books: count.books,
  }));

export const KIND_LABELS: Record<ReadingStatsKind, string> = {
  ebook: "Ebooks",
  comic: "Comics",
  audiobook: "Audiobooks",
  unknown: "Unknown",
};

export const kindRows = (kinds: ReadingStatsKindCount[]): CountRow[] =>
  kinds.map((kind) => ({
    value: kind.kind,
    label: KIND_LABELS[kind.kind],
    books: kind.books,
  }));

export const ratingLabel = (stars: number) => formatCount(stars, "star");

// Highest first, as a reader scans a rating breakdown.
export const ratingRows = (ratings: ReadingStatsRatingCount[]): CountRow[] =>
  [...ratings]
    .sort((a, b) => b.rating - a.rating)
    .map((rating) => ({
      value: String(rating.rating),
      label: ratingLabel(rating.rating),
      books: rating.books,
    }));

// What each reading source is called. Shisho's own are named as Shisho's,
// apart from third-party devices and readers. The web app and the Shisho
// app each have a reader and a player, named apart (PLAYER_LABELS).
const SOURCE_LABELS: Record<ReadingSource, string> = {
  web_reader: "Shisho web reader",
  kobo: "Kobo",
  koreader: "KOReader",
  shisho_app: "Shisho app reader",
  audible: "Audible",
  crosspoint: "CrossPoint",
  crossink: "CrossInk",
};
// The sources that don't time reading, whose time is estimated, as the
// stats page's note says.
export const ESTIMATED_SOURCES: ReadonlySet<ReadingSource> = new Set([
  "kobo",
  "koreader",
  "crosspoint",
  "crossink",
]);
const PLAYER_LABELS: Partial<Record<ReadingSource, string>> = {
  web_reader: "Shisho web player",
  shisho_app: "Shisho app player",
};

/**
 * Where a Reading Session happened: the web app's or the Shisho app's
 * reader or player, or the device's kind, marked when its time was
 * estimated.
 */
export const sessionSourceLabel = (session: {
  source: ReadingSource;
  kind: ReadingKind;
  measured: boolean;
}): string => {
  const name =
    (session.kind === "listening" && PLAYER_LABELS[session.source]) ||
    SOURCE_LABELS[session.source];
  return withEstimate(name, session.measured);
};

/**
 * How far a session took the reader, or where it stayed when it went
 * nowhere, as opening a book and closing it again does.
 */
export const sessionProgressLine = (session: {
  start_percentage: number;
  end_percentage: number;
}): string => {
  const from = formatProgress(session.start_percentage);
  const to = formatProgress(session.end_percentage);
  return from === to ? `at ${from}` : `${from} to ${to}`;
};

/**
 * What tells a session apart from its Book's others, after the Book's
 * title: `when` it ran, which may be empty where a list already says it,
 * and how far it went for one that knows only its day, as two can share a
 * day.
 */
export const sessionName = (
  session: {
    day_only: boolean;
    start_percentage: number;
    end_percentage: number;
  },
  when: string,
): string =>
  session.day_only
    ? [when, sessionProgressLine(session)].filter(Boolean).join(", ")
    : when;

/** A session's place, marked when its time was estimated. */
export const withEstimate = (place: string, measured: boolean): string =>
  measured ? place : `${place} (estimated)`;

// The smallest listening speed shown apart from none.
const MIN_SPEED = 0.01;

/** A pace in words for each kind of file, null for a kind without one. */
export const paceTexts = (pace: ReadingPace) => {
  // A pace that rounds to 0 isn't none, so it says it's under the smallest
  // shown.
  const rate = (value: number | null, singular: string, plural: string) => {
    if (value === null) return null;
    const rounded = Math.round(value);
    return rounded === 0
      ? `Under 1 ${singular}`
      : formatCount(rounded, singular, plural);
  };
  const speed = pace.listening_speed;
  return {
    words: rate(pace.words_per_minute, "word per minute", "words per minute"),
    comicPages: rate(
      pace.comic_pages_per_hour,
      "page per hour",
      "pages per hour",
    ),
    pdfPages: rate(pace.pdf_pages_per_hour, "page per hour", "pages per hour"),
    speed:
      speed === null
        ? null
        : speed < MIN_SPEED / 2
          ? `Under ${MIN_SPEED.toLocaleString()}×`
          : `${speed.toLocaleString(undefined, { maximumFractionDigits: 2 })}×`,
  };
};

/**
 * The paces of one session or Read-through, empty without one. A book both
 * read and listened to has two: "250 words per minute" and "1.35×".
 */
export const paceList = (pace: ReadingPace | null | undefined): string[] => {
  if (!pace) return [];
  const { words, comicPages, pdfPages, speed } = paceTexts(pace);
  return [words, comicPages, pdfPages, speed].filter((text) => text !== null);
};

/**
 * `paceList` on a line of details, such as "250 words per minute · 1.35×", or
 * null without a pace.
 */
export const formatPace = (
  pace: ReadingPace | null | undefined,
): string | null => paceList(pace).join(" · ") || null;

/** One row of "Where you read". */
export interface PlaceRow {
  label: string;
  reading_seconds: number;
  listening_seconds: number;
}

/**
 * The rows of "Where you read", most time first: each device by its name,
 * and the web app, or a Shisho app whose Device was removed, split into its
 * reader and its player, each shown only with time. Any other removed
 * device is named by its kind.
 */
export const placeRows = (places: ReadingStatsPlace[]): PlaceRow[] =>
  places
    .flatMap((place): PlaceRow[] => {
      const player = PLAYER_LABELS[place.source];
      if (place.device_name || !player) {
        return [
          {
            label: place.device_name ?? SOURCE_LABELS[place.source],
            reading_seconds: place.reading_seconds,
            listening_seconds: place.listening_seconds,
          },
        ];
      }
      return [
        {
          label: SOURCE_LABELS[place.source],
          reading_seconds: place.reading_seconds,
          listening_seconds: 0,
        },
        {
          label: player,
          reading_seconds: 0,
          listening_seconds: place.listening_seconds,
        },
      ].filter((row) => row.reading_seconds + row.listening_seconds > 0);
    })
    .sort(
      (a, b) =>
        b.reading_seconds +
        b.listening_seconds -
        (a.reading_seconds + a.listening_seconds),
    );
