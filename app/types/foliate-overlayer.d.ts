// The vendored overlayer.js, which draws a section's annotations in an SVG
// over its page, and epubcfi.js, which reads and compares CFIs.
declare module "@/libraries/foliate/overlayer.js" {
  export class Overlayer {
    // Every key drawn under the point, newest first (a Shisho patch).
    hitTestAll(point: { x: number; y: number }): Array<[string, Range]>;
    static highlight(
      rects: DOMRectList,
      options?: { color?: string },
    ): SVGElement;
  }
}

declare module "@/libraries/foliate/epubcfi.js" {
  // The start of a CFI range, or its end with toEnd.
  export function collapse(cfi: string, toEnd?: boolean): string;
  // Orders two CFIs by where they are in the book.
  export function compare(a: string, b: string): number;
}
