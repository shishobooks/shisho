// For the web app's unit test of textlength.js.
interface MeasuredSection {
  id: string;
  size: number;
  linear?: string;
}
export declare const textLength: (xhtml: string) => number;
export declare const measureByText: (
  book: { sections?: MeasuredSection[] } | null | undefined,
  lengths: Record<string, number> | null | undefined,
) => boolean;
export declare const sharesBefore: (
  doc: Document,
  targets: Element[],
) => Map<Element, number>;
export declare const shareBefore: (
  body: HTMLElement,
  node: Node,
  offset: number,
) => number;
