import type { HistoryImportService } from "@/types";

// The name of the service an export came from, as people know it.
export const SERVICE_NAMES: Record<HistoryImportService, string> = {
  goodreads: "Goodreads",
  storygraph: "StoryGraph",
};
