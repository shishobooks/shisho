import { useEffect, useRef } from "react";

import { HIGHLIGHT_FILL, isHighlight } from "@/libraries/annotations";
import { Overlayer } from "@/libraries/foliate/overlayer.js";
import type { AnnotationColor, AnnotationResponse } from "@/types";

// The parts of <foliate-view> drawing uses.
type HighlightView = HTMLElement & {
  addAnnotation?: (annotation: { value: string }) => Promise<unknown>;
  deleteAnnotation?: (annotation: { value: string }) => Promise<unknown>;
};

const warn = (err: unknown) =>
  console.warn("useFoliateHighlights: couldn't draw a highlight", err);

/**
 * Draws the placed Highlights of a Book open in foliate, in their colors, and
 * keeps them drawn as they change and as sections load. foliate keys what it
 * draws by CFI, and draws only in a section on screen, so each section that
 * loads asks for its own again ("create-overlay"). A Highlight whose passage
 * wasn't found has no CFI and isn't drawn. Of two on the same words, the one
 * made last, which comes last in the list, gives the color; a tap there
 * offers both.
 */
export function useFoliateHighlights(
  view: HTMLElement | null,
  ready: boolean,
  annotations: AnnotationResponse[] | undefined,
) {
  // What's drawn, by CFI, with its color.
  const drawnRef = useRef(new Map<string, AnnotationColor>());
  const wantedRef = useRef(new Map<string, AnnotationColor>());

  useEffect(() => {
    const wanted = new Map<string, AnnotationColor>();
    for (const a of annotations ?? []) {
      if (isHighlight(a) && a.cfi && a.color) wanted.set(a.cfi, a.color);
    }
    wantedRef.current = wanted;
    const foliate = view as HighlightView | null;
    if (!foliate || !ready) return;
    const drawn = drawnRef.current;
    for (const cfi of [...drawn.keys()]) {
      if (wanted.has(cfi)) continue;
      drawn.delete(cfi);
      foliate.deleteAnnotation?.({ value: cfi })?.catch(warn);
    }
    for (const [cfi, color] of wanted) {
      if (drawn.get(cfi) === color) continue;
      drawn.set(cfi, color);
      // Adding again replaces what's drawn, as for a new color.
      foliate.addAnnotation?.({ value: cfi })?.catch(warn);
    }
  }, [view, ready, annotations]);

  useEffect(() => {
    const foliate = view as HighlightView | null;
    if (!foliate) return;
    // A new Book draws everything anew.
    drawnRef.current = new Map();
    const handleDraw = (evt: Event) => {
      const { draw, annotation } = (
        evt as CustomEvent<{
          draw: (
            func: typeof Overlayer.highlight,
            opts: { color: string },
          ) => void;
          annotation: { value: string };
        }>
      ).detail;
      const color = wantedRef.current.get(annotation.value);
      if (color) draw(Overlayer.highlight, { color: HIGHLIGHT_FILL[color] });
    };
    const handleOverlay = () => {
      for (const cfi of wantedRef.current.keys()) {
        foliate.addAnnotation?.({ value: cfi })?.catch(warn);
      }
    };
    foliate.addEventListener("draw-annotation", handleDraw);
    foliate.addEventListener("create-overlay", handleOverlay);
    return () => {
      foliate.removeEventListener("draw-annotation", handleDraw);
      foliate.removeEventListener("create-overlay", handleOverlay);
    };
  }, [view]);

  // A Book opened again, as after a retry, starts with nothing drawn.
  useEffect(() => {
    if (!ready) drawnRef.current = new Map();
  }, [ready]);
}
