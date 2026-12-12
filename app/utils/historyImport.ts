import type { HistoryImportService } from "@/types";

// The name of the service an export came from, as people know it.
export const SERVICE_NAMES: Record<HistoryImportService, string> = {
  goodreads: "Goodreads",
  storygraph: "StoryGraph",
};

// The service's name as a possessive, as the service writes it: Goodreads
// writes "Goodreads'".
export const SERVICE_POSSESSIVES: Record<HistoryImportService, string> = {
  goodreads: "Goodreads'",
  storygraph: "StoryGraph's",
};

// What the service calls the collections that become Lists: Goodreads has
// shelves, StoryGraph tags.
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
};

// The most characters of a shelf or List name a line of the review shows.
const MAX_SHOWN_NAME = 60;

const graphemes = new Intl.Segmenter(undefined, { granularity: "grapheme" });

// A shelf or List name cut to fit a line, ending in "…" when cut. It counts
// characters as people see them, so it never splits an emoji or an accent.
export const clipName = (name: string): string => {
  const chars = Array.from(graphemes.segment(name), (part) => part.segment);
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
