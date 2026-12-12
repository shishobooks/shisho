import type { HistoryImportService } from "@/types";

// The name of the service an export came from, as people know it.
export const SERVICE_NAMES: Record<HistoryImportService, string> = {
  goodreads: "Goodreads",
  storygraph: "StoryGraph",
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
