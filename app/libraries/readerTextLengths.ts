// How far through a book a place is, measured by text. foliate measures by
// each section's size in the archive, which counts markup, so a chapter
// heavy with tags weighs more than its words. Shisho measures by the text
// each section holds instead, which the server counts (TextLengths in
// pkg/reflowable) and places a percentage by, so the web reader, the Shisho
// app, and the server agree, and come within a point or so of KOReader.
//
// The Shisho app repeats measureByText in
// mobile/ios/Shisho/Reader/ReaderWeb/textlength.js, which can't import
// TypeScript: change both.

interface MeasuredSection {
  id: string;
  size: number;
  linear?: string;
}

interface MeasuredBook {
  sections?: MeasuredSection[];
  rendition?: { layout?: string };
}

// Has book's progress measure each section by lengths, its text by the
// section's path in the archive, in place of its size. A book whose
// sections aren't all counted keeps foliate's sizes, since a mix of the two
// measures would be worse than either, as does a book with no text to
// measure by, such as one of photos laid out as pages. A fixed-layout book
// keeps them too: its pages are pictures as much as text, so a page with no
// text still counts. Reports whether it did.
export const measureByText = (
  book: MeasuredBook | null | undefined,
  lengths: Record<string, number> | null | undefined,
): boolean => {
  const sections = book?.sections;
  if (!lengths || !sections?.length) return false;
  if (book?.rendition?.layout === "pre-paginated") return false;
  if (!sections.every((section) => Number.isFinite(lengths[section.id]))) {
    return false;
  }
  const linear = sections.filter((section) => section.linear !== "no");
  if (!linear.some((section) => lengths[section.id] > 0)) return false;
  for (const section of sections) section.size = lengths[section.id];
  return true;
};
