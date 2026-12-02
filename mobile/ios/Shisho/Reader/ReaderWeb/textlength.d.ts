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
