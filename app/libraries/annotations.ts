import {
  AnnotationColorBlue,
  AnnotationColorGreen,
  AnnotationColorPink,
  AnnotationColorYellow,
  AnnotationKindBookmark,
  AnnotationKindHighlight,
  PlacementEstimated,
  PlacementNotFound,
  type AnnotationColor,
  type AnnotationResponse,
} from "@/types";

// The Highlight colors, in the order the toolbar offers them.
export const HIGHLIGHT_COLORS: AnnotationColor[] = [
  AnnotationColorYellow,
  AnnotationColorPink,
  AnnotationColorBlue,
  AnnotationColorGreen,
];

// What each color is drawn with, over the page and as a swatch. The page
// draws them translucent, so overlapping Highlights both show.
export const HIGHLIGHT_FILL: Record<AnnotationColor, string> = {
  yellow: "#facc15",
  pink: "#f472b6",
  blue: "#60a5fa",
  green: "#4ade80",
};

export const HIGHLIGHT_LABEL: Record<AnnotationColor, string> = {
  yellow: "Yellow",
  pink: "Pink",
  blue: "Blue",
  green: "Green",
};

// The Tailwind class for a color's swatch.
export const HIGHLIGHT_SWATCH: Record<AnnotationColor, string> = {
  yellow: "bg-yellow-400",
  pink: "bg-pink-400",
  blue: "bg-blue-400",
  green: "bg-green-400",
};

export const isHighlight = (a: AnnotationResponse) =>
  a.kind === AnnotationKindHighlight;

export const isBookmark = (a: AnnotationResponse) =>
  a.kind === AnnotationKindBookmark;

// A Highlight whose passage wasn't found in this copy of the book: it isn't
// drawn, and lists last.
export const isUnfound = (a: AnnotationResponse) =>
  a.placement === PlacementNotFound;

// A Bookmark placed only by how far through the book it was.
export const isApproximate = (a: AnnotationResponse) =>
  a.placement === PlacementEstimated;

// An id a reader gives a write, so sending it again after a lost answer
// makes nothing new.
export const newClientId = () =>
  globalThis.crypto?.randomUUID?.() ??
  `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;

// What an Annotation is called in a control's name.
export const annotationName = (annotation: AnnotationResponse) => {
  if (annotation.page != null) {
    return `bookmark on page ${(annotation.page + 1).toLocaleString()}`;
  }
  const kind = isHighlight(annotation) ? "highlight" : "bookmark";
  const text = annotation.text?.trim();
  if (!text) return kind;
  const words = text.split(/\s+/).slice(0, 6).join(" ");
  return `${kind} "${words}${text.length > words.length ? "…" : ""}"`;
};

// A box on screen, in this page's coordinates.
export interface ScreenRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

// Where a box in a section's frame is on this page. The frame may be scaled,
// as a fixed-layout book's is.
export const frameRectToScreen = (
  doc: Document,
  box: { left: number; top: number; width: number; height: number },
): ScreenRect => {
  const frame = doc.defaultView?.frameElement as HTMLElement | null;
  const frameRect = frame?.getBoundingClientRect();
  const scale =
    frame && frameRect && frame.offsetWidth
      ? frameRect.width / frame.offsetWidth
      : 1;
  return {
    left: (frameRect?.left ?? 0) + box.left * scale,
    top: (frameRect?.top ?? 0) + box.top * scale,
    width: box.width * scale,
    height: box.height * scale,
  };
};

// range with both ends in text. A selection can end on an element, as one
// of a whole paragraph or a triple click does, and foliate writes such an
// end's CFI without its offset, so it would mark nothing.
export const textBoundRange = (range: Range): Range => {
  const doc = range.startContainer.ownerDocument;
  if (!doc) return range;
  const texts = (root: Node) => {
    const walker = doc.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    const out: Text[] = [];
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      if ((n as Text).data.length > 0) out.push(n as Text);
    }
    return out;
  };
  const inRange = texts(range.commonAncestorContainer).filter((t) =>
    range.intersectsNode(t),
  );
  if (inRange.length === 0) return range;
  const out = range.cloneRange();
  if (range.startContainer.nodeType !== Node.TEXT_NODE) {
    out.setStart(inRange[0], 0);
  }
  if (range.endContainer.nodeType !== Node.TEXT_NODE) {
    const last = inRange[inRange.length - 1];
    out.setEnd(last, last.data.length);
  }
  return out;
};

// The elements a reader lays out apart from the text beside them, as the
// server reads a passage (blockElements in pkg/reflowable).
const BLOCKS = new Set([
  "address",
  "article",
  "aside",
  "blockquote",
  "body",
  "br",
  "caption",
  "dd",
  "div",
  "dl",
  "dt",
  "figcaption",
  "figure",
  "footer",
  "h1",
  "h2",
  "h3",
  "h4",
  "h5",
  "h6",
  "header",
  "hr",
  "li",
  "main",
  "nav",
  "ol",
  "p",
  "pre",
  "section",
  "table",
  "td",
  "th",
  "tr",
  "ul",
]);

// The block text belongs to, so two texts in different blocks read apart.
const blockOf = (node: Node) => {
  for (let n = node.parentNode; n; n = n.parentNode) {
    if (n.nodeType === Node.ELEMENT_NODE) {
      const name = (n as Element).localName.toLowerCase();
      if (BLOCKS.has(name)) return n;
    }
  }
  return null;
};

// The text a Bookmark at range's start is listed by, for a File the server
// can't read: up to max characters, blocks read apart as the reader shows
// them, stopping at a whole word.
export const bookmarkText = (range: Range, max: number): string => {
  const doc = range.startContainer.ownerDocument;
  if (!doc) return "";
  const walker = doc.createTreeWalker(
    range.commonAncestorContainer,
    NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT,
  );
  let text = "";
  let block: Node | null | undefined;
  for (let n = walker.currentNode; n; n = walker.nextNode()!) {
    if (!range.intersectsNode(n)) continue;
    if (n.nodeType === Node.ELEMENT_NODE) {
      // A line break is a break of its own.
      if ((n as Element).localName.toLowerCase() === "br") text += " ";
      continue;
    }
    const node = n as Text;
    const start = node === range.startContainer ? range.startOffset : 0;
    const end = node === range.endContainer ? range.endOffset : node.length;
    const here = blockOf(node);
    if (block !== undefined && here !== block) text += " ";
    block = here;
    text += node.data.slice(start, end);
    if (text.length > max * 2) break;
  }
  const collapsed = text.replace(/\s+/g, " ").trim();
  if (collapsed.length <= max) return collapsed;
  const cut = collapsed.slice(0, max + 1);
  const space = cut.lastIndexOf(" ");
  return (space > 0 ? cut.slice(0, space) : cut.slice(0, max)).trimEnd();
};

// An Annotation's text as a list shows it: a Bookmark's is the start of what
// follows its place, so it trails off.
export const annotationText = (annotation: AnnotationResponse) => {
  const text = annotation.text?.trim();
  if (!text) return null;
  return isBookmark(annotation) ? `${text}…` : text;
};
