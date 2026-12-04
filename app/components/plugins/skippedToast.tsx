import type { ReactNode } from "react";
import { toast } from "sonner";

// Long enough to read a few skip reasons before the toast closes.
const SKIPPED_TOAST_MS = 15_000;
// The toast lists this many skipped items, so it fits on a phone without a
// scroll area, which would fight the toast's swipe to dismiss.
const SKIPPED_TOAST_LIMIT = 5;

export interface SkippedItem {
  key: string;
  text: ReactNode;
}

// toastSkippedList warns with title and lists the first few items, pointing
// to the server log for the rest.
export const toastSkippedList = (title: string, items: SkippedItem[]) => {
  toast.warning(title, {
    description: (
      <ul className="mt-1 space-y-1 break-words">
        {items.slice(0, SKIPPED_TOAST_LIMIT).map((item) => (
          <li key={item.key}>{item.text}</li>
        ))}
        {items.length > SKIPPED_TOAST_LIMIT && (
          <li>
            And {items.length - SKIPPED_TOAST_LIMIT} more, listed in the server
            log.
          </li>
        )}
      </ul>
    ),
    duration: SKIPPED_TOAST_MS,
  });
};
