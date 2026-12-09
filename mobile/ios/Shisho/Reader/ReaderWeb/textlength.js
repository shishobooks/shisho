// How far through a book a place is, measured by text. foliate measures by
// each section's size in the archive, which counts markup, so a chapter
// heavy with tags weighs more than its words. Shisho measures by the text
// each section holds instead: the server places a percentage that way
// (AtPercentage in pkg/reflowable), it tells the web reader each section's
// count (TextLengths there), and the app counts the copy it holds here. The
// three then agree, and come within a point or so of KOReader, which counts
// its own pages.
//
// The web reader repeats measureByText in app/libraries/readerTextLengths.ts,
// since this page can't import TypeScript: change both.

// A content document's pieces: a comment, CDATA (its text is the group), a
// tag (a > in a quoted attribute doesn't end it), an entity, a run of text,
// or a stray < or & that starts none of them.
const PIECE =
  /<!--[\s\S]*?-->|<!\[CDATA\[([\s\S]*?)\]\]>|<[a-z/!?](?:"[^"]*"|'[^']*'|[^"'>])*>|&(?:#x[0-9a-f]+|#[0-9]+|[a-z][a-z0-9]*);|[^<&]+|[<&]/giy;
const BODY_START = /<(?:[\w.-]+:)?body(?:\s(?:"[^"]*"|'[^']*'|[^"'>])*)?>/i;
const BODY_END = /<\/(?:[\w.-]+:)?body\s*>/gi;

// Code points in text: a surrogate pair is one.
const codePoints = (text) => {
  let pairs = 0;
  for (let i = 0; i < text.length; i++) {
    const unit = text.charCodeAt(i);
    if (unit >= 0xd800 && unit <= 0xdbff) pairs++;
  }
  return text.length - pairs;
};

// How much text the content document xhtml holds in its body, in code
// points, as the server counts it: every character of text, whitespace
// included, an entity as the one character it stands for, and nothing of
// tags or comments. A line break is one character, written \r\n or not. A
// document with no body holds none.
export const textLength = (source) => {
  const xhtml = source.replace(/\r\n?/g, "\n");
  const start = BODY_START.exec(xhtml);
  if (!start || start[0].endsWith("/>")) return 0;
  const from = start.index + start[0].length;
  let to = xhtml.length;
  for (const end of xhtml.matchAll(BODY_END)) to = end.index;
  const body = xhtml.slice(from, Math.max(from, to));
  let length = 0;
  PIECE.lastIndex = 0;
  for (let piece = PIECE.exec(body); piece; piece = PIECE.exec(body)) {
    const text = piece[0];
    if (piece[1] !== undefined) length += codePoints(piece[1]);
    else if (text[0] === "&") length += 1;
    else if (text[0] !== "<" || text.length === 1) length += codePoints(text);
  }
  return length;
};

// Has book's progress measure each section by lengths, its text by the
// section's path in the archive, in place of its size. A book whose
// sections aren't all counted keeps foliate's sizes, since a mix of the two
// measures would be worse than either, as does a book with no text to
// measure by, such as one of photos laid out as pages. A fixed-layout book
// keeps them too: its pages are pictures as much as text, so a page with no
// text still counts.
export const measureByText = (book, lengths) => {
  const sections = book?.sections;
  if (!lengths || !sections?.length) return false;
  if (book.rendition?.layout === "pre-paginated") return false;
  if (!sections.every((section) => Number.isFinite(lengths[section.id])))
    return false;
  const linear = sections.filter((section) => section.linear !== "no");
  if (!linear.some((section) => lengths[section.id] > 0)) return false;
  for (const section of sections) section.size = lengths[section.id];
  return true;
};

// The text nodes a section's text is counted from, as its textContent has
// them: CDATA too, which an XHTML section can hold.
const TEXT = NodeFilter.SHOW_TEXT | NodeFilter.SHOW_CDATA_SECTION;

// The share of a section's text before each target, in one pass: where a
// chapter starts in its section, for placing it in the book.
export const sharesBefore = (doc, targets) => {
  const shares = new Map();
  const body = doc.body;
  const total = body?.textContent?.length ?? 0;
  if (!body || total === 0) return shares;
  const pending = [...targets].sort((a, b) =>
    a === b ? 0 : a.compareDocumentPosition(b) & 4 ? -1 : 1,
  );
  const walker = doc.createTreeWalker(body, TEXT);
  let before = 0;
  for (let text = walker.nextNode(); text; text = walker.nextNode()) {
    while (
      pending.length &&
      (pending[0].contains(text) ||
        pending[0].compareDocumentPosition(text) & 4)
    )
      shares.set(pending.shift(), before / total);
    before += text.textContent?.length ?? 0;
  }
  for (const target of pending) shares.set(target, before / total);
  return shares;
};

// The share of body's text before a place in it, node and offset as a
// range's start: where the page showing starts, measured as sharesBefore
// measures the chapters, so the two compare. By its pages instead, a
// section of photos put a page a chapter or more from its text. It runs on
// every turn, so it counts the text nodes before the place rather than
// copying the text, and a section's total is counted once: a MOBI can be
// one section of megabytes.
const totals = new WeakMap();
export const shareBefore = (body, node, offset) => {
  let total = totals.get(body);
  if (total === undefined) {
    total = body.textContent?.length ?? 0;
    totals.set(body, total);
  }
  if (total === 0) return 0;
  try {
    const place = body.ownerDocument.createRange();
    place.setStart(body, 0);
    place.setEnd(node, offset);
    const walker = body.ownerDocument.createTreeWalker(body, TEXT);
    let before = 0;
    for (let text = walker.nextNode(); text; text = walker.nextNode()) {
      if (text === place.endContainer) {
        before += place.endOffset;
        break;
      }
      if (place.comparePoint(text, 0) > 0) break;
      before += text.length;
    }
    return Math.min(1, before / total);
  } catch {
    // A place outside the body, as before it.
    return 0;
  }
};
