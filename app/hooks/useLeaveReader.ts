import { useCallback, useRef } from "react";
import { useLocation, useNavigate } from "react-router-dom";

import { useNavigationHistory } from "@/contexts/NavigationHistory";

/**
 * Leaves a reader or the player for the book's page. Opened from that page,
 * it goes Back to it, walking past the reader's own entries, so the browser's
 * Back from the book page doesn't open the reader again. Opened from anywhere
 * else, or with nothing known before it, as after a reload, it replaces the
 * reader with the book's page.
 */
export const useLeaveReader = (libraryId: number | string, bookId: number) => {
  const navigate = useNavigate();
  const history = useNavigationHistory();
  const { pathname } = useLocation();
  // Asked again before the reader is gone, by a held key on the last page
  // or a second click, a second step Back would pass the book's page.
  const leavingRef = useRef(false);

  return useCallback(() => {
    if (leavingRef.current) return;
    leavingRef.current = true;
    const bookPage = `/libraries/${libraryId}/books/${bookId}`;
    const previous = history?.previousPathnames() ?? [];
    const steps = previous.findIndex((p) => p !== pathname);
    if (steps >= 0 && previous[steps] === bookPage) {
      navigate(-(steps + 1));
      return;
    }
    navigate(bookPage, { replace: true });
  }, [bookId, history, libraryId, navigate, pathname]);
};
