import equal from "fast-deep-equal";
import { useState } from "react";

/**
 * Returns `value` while `open`, and once closed, the value from the last
 * render it was open, until it opens again. A dialog that changes its
 * parent's state as it closes (an Apply that replaces what it compares
 * against or warns about) uses it to keep showing what it showed through its
 * exit animation, instead of flashing the new state.
 */
export const useValueWhileOpen = <T>(open: boolean, value: T): T => {
  const [lastOpen, setLastOpen] = useState(value);
  // Kept during render, so the render that closes the dialog still holds the
  // value from the one before. Compared by content: callers pass arrays
  // rebuilt on every render, and a new reference each time would never settle.
  if (open && !equal(lastOpen, value)) setLastOpen(value);
  return open ? value : lastOpen;
};
