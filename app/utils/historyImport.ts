import type {
  HistoryImport,
  HistoryImportFinish,
  HistoryImportListeningPass,
  HistoryImportRowResponse,
  HistoryImportService,
} from "@/types";
import { formatCount, formatDuration } from "@/utils/format";
import {
  readThroughDatesLabel,
  readThroughOutcomeLabel,
} from "@/utils/readingStatus";

// The name of the service an export came from, as people know it.
export const SERVICE_NAMES: Record<HistoryImportService, string> = {
  goodreads: "Goodreads",
  storygraph: "StoryGraph",
  audible: "Audible",
};

// The service's name as a possessive, as the service writes it: Goodreads
// writes "Goodreads'".
export const SERVICE_POSSESSIVES: Record<HistoryImportService, string> = {
  goodreads: "Goodreads'",
  storygraph: "StoryGraph's",
  audible: "Audible's",
};

// What the service calls the collections that become Lists: Goodreads has
// shelves, StoryGraph tags. Audible's export brings none.
export const SHELF_NOUNS: Record<
  HistoryImportService,
  { singular: string; plural: string; title: string; titlePlural: string }
> = {
  goodreads: {
    singular: "shelf",
    plural: "shelves",
    title: "Shelf",
    titlePlural: "Shelves",
  },
  storygraph: {
    singular: "tag",
    plural: "tags",
    title: "Tag",
    titlePlural: "Tags",
  },
  audible: {
    singular: "collection",
    plural: "collections",
    title: "Collection",
    titlePlural: "Collections",
  },
};

// The most characters of a shelf or List name a line of the review shows.
const MAX_SHOWN_NAME = 60;

// Browsers older than the build's target lack Intl.Segmenter, and there a
// name is cut by code point instead.
const graphemes =
  typeof Intl.Segmenter === "function"
    ? new Intl.Segmenter(undefined, { granularity: "grapheme" })
    : null;

// A shelf or List name cut to fit a line, ending in "…" when cut. It counts
// characters as people see them, so it never splits an emoji or an accent.
export const clipName = (name: string): string => {
  const chars = graphemes
    ? Array.from(graphemes.segment(name), (part) => part.segment)
    : Array.from(name);
  if (chars.length <= MAX_SHOWN_NAME) return name;
  return `${chars
    .slice(0, MAX_SHOWN_NAME - 1)
    .join("")
    .trimEnd()}…`;
};

// Names joined for a line, each cut to fit, with the full names to show
// as a tooltip when any was cut.
export const clipNames = (
  names: string[],
): { text: string; title?: string } => {
  const text = names.map(clipName).join(", ");
  const full = names.join(", ");
  return text === full ? { text } : { text, title: full };
};

// How Shisho decided an Audible pass was finished, as a card says it. An
// older Audible app's way of logging the end is still the end.
const FINISH_LABELS: Record<HistoryImportFinish, string | null> = {
  end: "listened to the end",
  reset: "listened to the end",
  library: "marked finished in Audible",
  none: null,
};

// Time listened as a card's lines say it: "2h 10m in 3 sessions".
const listeningTime = (seconds: number, sessions: number) =>
  `${formatDuration(seconds)} in ${formatCount(sessions, "session")}`;

/** A line of an Audible entry's listening, and the pass its sessions are. */
export interface ListeningLine {
  text: string;
  /** The pass's place in data.passes, or -1 for listening after a finish. */
  pass: number;
}

// afterEnd says when listening after a finish came: after finishing, or
// after it ended when the user said the last of passes didn't finish.
export const afterEnd = (passes: HistoryImportListeningPass[]) => {
  const own = passes.filter((pass) => !pass.extra);
  return own[own.length - 1]?.outcome === "abandoned"
    ? "after it ended"
    : "after finishing";
};

/**
 * What an Audible entry of the review says of its listening: a line for
 * each pass with how Shisho decided it ended, or that the user changed it,
 * and a line for listening after a finish that comes in with no
 * Read-through. The card's summary says how many sessions come in, so no
 * line totals them. Empty for an entry from another service.
 */
export const listeningLines = (
  row: HistoryImportRowResponse,
): ListeningLine[] => {
  const listening = row.listening;
  if (!listening) return [];
  const lines: ListeningLine[] = [];
  listening.passes.forEach((pass, i) => {
    const days = readThroughDatesLabel({
      outcome: pass.outcome === "underway" ? "underway" : "finished",
      begin_day: pass.begin_day ?? undefined,
      end_day: pass.end_day ?? undefined,
    });
    const outcome =
      pass.outcome === ""
        ? "Stopped partway"
        : pass.outcome === "underway"
          ? "Still listening"
          : readThroughOutcomeLabel({ outcome: pass.outcome, paused: false });
    const how = pass.from_shisho
      ? "as Shisho has it"
      : pass.finish !== "none" && pass.outcome !== "finished"
        ? "you changed it from finished"
        : FINISH_LABELS[pass.finish];
    const lead = pass.extra
      ? `Listened again ${afterEnd(listening.passes)}, as its own Read-through: `
      : "";
    lines.push({
      text: `${lead}${outcome}, ${days}: ${listeningTime(pass.seconds, pass.sessions)}${how ? `, ${how}` : ""}`,
      pass: i,
    });
  });
  if (listening.extra.sessions > 0) {
    lines.push({
      text: `Listened again ${afterEnd(listening.passes)}: ${listeningTime(listening.extra.seconds, listening.extra.sessions)}, with no Read-through of its own`,
      pass: -1,
    });
  }
  return lines;
};

// importCounts says what an applied import brought in, as its record and
// the message after applying it list it, leaving out what it brought none
// of. The first count of Read-throughs names them; the rest follow it.
export const importCounts = (imp: HistoryImport): string => {
  const parts: string[] = [];
  const readThroughs = (count: number, done: string) =>
    parts.push(
      parts.length === 0
        ? `${formatCount(count, "Read-through")} ${done}`
        : `${count.toLocaleString()} ${done}`,
    );
  if (imp.read_throughs_created > 0) {
    readThroughs(imp.read_throughs_created, "added");
    if (imp.unlinked_created > 0) {
      parts[0] += ` (${imp.unlinked_created.toLocaleString()} unlinked)`;
    }
  }
  if (imp.read_throughs_updated > 0) {
    readThroughs(imp.read_throughs_updated, "updated");
  }
  if (imp.read_throughs_linked > 0) {
    readThroughs(imp.read_throughs_linked, "linked");
  }
  if (imp.sessions_created > 0) {
    parts.push(
      `${formatCount(imp.sessions_created, "listening session")} added`,
    );
  }
  if (imp.ratings_set > 0) {
    parts.push(`${formatCount(imp.ratings_set, "Rating")} set`);
  }
  if (imp.to_read_added > 0) {
    parts.push(`${formatCount(imp.to_read_added, "book")} added to To Read`);
  }
  if (imp.list_entries_added > 0) {
    parts.push(
      imp.lists_created > 0
        ? `${formatCount(imp.list_entries_added, "book")} added to Lists (${formatCount(imp.lists_created, "new List")})`
        : `${formatCount(imp.list_entries_added, "book")} added to Lists`,
    );
  }
  return parts.length > 0 ? parts.join(", ") : "Nothing new";
};
