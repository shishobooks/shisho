import { useCallback, useEffect, useRef, useState } from "react";

import { LocationHistory } from "@/libraries/locationHistory";

// The parts of foliate's <foliate-view> the history uses. Only the
// paginator has settled(); the fixed-layout renderer never ignores a move.
type HistoryBook = HTMLElement & {
  goTo?: (target: string) => unknown;
  renderer?: { settled?: () => Promise<void> };
};

// Where the reader is, as foliate last reported it: the CFI of what the
// screen shows.
interface Here {
  cfi: string;
}

const warn = (err: unknown) =>
  console.warn("useLocationHistory: couldn't move", err);

/**
 * Back and forward through the places a reader jumped from in a Book open
 * in foliate, by the rules in `LocationHistory`. Every jump the reader makes
 * goes through `jump`, which records where it left from. foliate keeps a
 * history of its own, but it counts every result of a search as a jump and
 * can't tell a jump from turning into the next chapter, which it reports
 * the same way.
 *
 * foliate doesn't queue moves, and one can land before an earlier one still
 * loading a section, so jumps and moves back and forward take turns. Each
 * also waits for a page turn in progress to land: foliate ignores a move
 * until then, and where the reader is isn't known until then either.
 */
export function useLocationHistory(view: HTMLElement | null) {
  const historyRef = useRef(new LocationHistory());
  const hereRef = useRef<Here | null>(null);
  const turnRef = useRef<Promise<unknown>>(Promise.resolve());
  // Which Book's moves are queued: reset() starts a new queue.
  const bookRef = useRef(0);
  const [state, setState] = useState({ canGoBack: false, canGoForward: false });

  const sync = useCallback(() => {
    const history = historyRef.current;
    setState({
      canGoBack: history.canGoBack,
      canGoForward: history.canGoForward,
    });
  }, []);

  // Runs `task` once the moves before it and any page turn have landed,
  // unless another Book opened meanwhile.
  const takeTurn = useCallback(
    <T>(task: () => Promise<T>): Promise<T | undefined> => {
      const book = bookRef.current;
      const turn = turnRef.current
        .then(() => (view as HistoryBook | null)?.renderer?.settled?.())
        .then(() => (bookRef.current === book ? task() : undefined));
      turnRef.current = turn.catch(() => {});
      return turn;
    },
    [view],
  );

  /** Starts over, for a Book just opened. */
  const reset = useCallback(() => {
    historyRef.current = new LocationHistory();
    hereRef.current = null;
    // A new queue: the last Book's renderer, replaced mid-turn, may never
    // let go of the old one.
    bookRef.current += 1;
    turnRef.current = Promise.resolve();
    sync();
  }, [sync]);

  useEffect(() => {
    if (!view) return;
    const handleRelocate = (evt: Event) => {
      const cfi = (evt as CustomEvent<{ cfi?: string }>).detail?.cfi;
      if (cfi) hereRef.current = { cfi };
    };
    view.addEventListener("relocate", handleRelocate);
    return () => view.removeEventListener("relocate", handleRelocate);
  }, [view]);

  /**
   * Makes a jump, recording where it left from if it moved the page, and
   * resolves to whether it did. Jumps in one `group`, such as one search's
   * results, record one entry. A failed jump records nothing and rejects.
   */
  const jump = useCallback(
    (go: () => unknown, group?: object) =>
      takeTurn(async () => {
        const history = historyRef.current;
        const origin = hereRef.current;
        // foliate reports where a jump landed before the jump resolves.
        await go();
        // A Book opened again meanwhile has a history of its own.
        if (!origin || historyRef.current !== history) return;
        // A jump that didn't move the view, such as to a search result on
        // the page shown, leaves nothing to go back to. Any move counts,
        // however short, such as to the page just before or a short scroll
        // up, so going back has somewhere to return to.
        const landed = hereRef.current;
        if (!landed || landed === origin || landed.cfi === origin.cfi) {
          return false;
        }
        history.recordJump(origin.cfi, group);
        sync();
        return true;
      }),
    [takeTurn, sync],
  );

  // prepare runs in the move's turn, once the moves before it have landed,
  // just before it goes. The move resolves to where it went, or null.
  const move = useCallback(
    (direction: "back" | "forward", prepare?: () => void) =>
      takeTurn(async (): Promise<string | null> => {
        prepare?.();
        const here = hereRef.current;
        if (!view || !here) return null;
        const history = historyRef.current;
        const before = history.save();
        const target =
          direction === "back"
            ? history.back(here.cfi)
            : history.forward(here.cfi);
        sync();
        if (target === null) return null;
        try {
          // A move like any other, which the reader saves as the Reading
          // Position.
          await (view as HistoryBook).goTo?.(target);
        } finally {
          // A move that went nowhere, such as to a section that failed to
          // load, leaves the history as it was, to try again.
          if (hereRef.current === here && historyRef.current === history) {
            history.restore(before);
            sync();
          }
        }
        return target;
      }).catch((err: unknown) => {
        warn(err);
        return null;
      }),
    [view, takeTurn, sync],
  );

  return {
    ...state,
    jump,
    reset,
    goBack: useCallback(() => void move("back"), [move]),
    /**
     * Goes back, resolving to where once the move has landed, or null for
     * nowhere. prepare runs once the moves before it have landed.
     */
    goBackThen: useCallback(
      (prepare?: () => void) => move("back", prepare),
      [move],
    ),
    goForward: useCallback(() => void move("forward"), [move]),
    /** Goes forward, as goBackThen goes back. */
    goForwardThen: useCallback(
      (prepare?: () => void) => move("forward", prepare),
      [move],
    ),
  };
}
