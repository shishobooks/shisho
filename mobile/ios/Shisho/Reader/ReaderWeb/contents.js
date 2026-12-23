import { sharesBefore } from "./textlength.js";

// Where a chapter's link goes in this book. Shisho keeps an EPUB's chapter
// links as its navigation document wrote them, relative to that document,
// as foliate's own table of contents resolves them.
const ROOT = "https://invalid.invalid/";
const fromNavigation = (href, base) => {
  try {
    const url = new URL(href, ROOT + base);
    url.search = "";
    return decodeURI(url.href.replace(ROOT, ""));
  } catch {
    return href;
  }
};

// The navigation document Shisho's chapter links are written relative to:
// the scan reads the nav, or the NCX when it can't, so the base is the one
// that resolves more of a few of them.
const navigationBase = async (book, chapters) => {
  const bases = [
    ...new Set(
      [book.resources?.navPath, book.resources?.ncxPath].filter(Boolean),
    ),
  ];
  if (bases.length < 2) return bases[0] ?? "";
  const sample = chapters.filter((c) => c.href).slice(0, 12);
  let best = bases[0];
  let bestCount = -1;
  for (const base of bases) {
    let count = 0;
    for (const { href } of sample) {
      try {
        const resolved = await book.resolveHref(fromNavigation(href, base));
        if (resolved && resolved.index >= 0) count += 1;
      } catch {
        // Not in this book.
      }
    }
    if (count > bestCount) [best, bestCount] = [base, count];
  }
  return best;
};

// Where each chapter goes and starts along the book, as the web reader
// places its chapter marks.
const place = async (view, chapters, relative) => {
  const { book } = view;
  const fractions = view.getSectionFractions();
  const base = relative ? await navigationBase(book, chapters) : "";
  const entries = [];
  const inSections = new Map();
  for (const [i, { href }] of chapters.entries()) {
    entries.push({ target: null, position: null });
    if (!href) continue;
    const target = relative ? fromNavigation(href, base) : href;
    let resolved;
    try {
      resolved = await book.resolveHref(target);
    } catch {
      // A link that can't be read leaves out its own chapter, not the rest.
    }
    if (!resolved || resolved.index < 0) continue;
    entries[i].target = target;
    const start = fractions[resolved.index];
    if (start === undefined) continue;
    // An EPUB link without a #fragment starts its section; a MOBI's
    // filepos or kindle:pos link can be anywhere in one.
    if (relative && !target.includes("#")) {
      entries[i].position = start;
      continue;
    }
    const waiting = inSections.get(resolved.index) ?? [];
    waiting.push({ i, resolved });
    inSections.set(resolved.index, waiting);
  }
  for (const [index, waiting] of inSections) {
    const start = fractions[index];
    const end = fractions[index + 1] ?? 1;
    // A chapter whose place in the section can't be found starts it.
    let doc = null;
    try {
      doc = await book.sections[index]?.createDocument?.();
    } catch {
      // The section can't be read.
    }
    const targets = waiting.map(({ resolved }) => {
      try {
        const t = doc ? resolved.anchor(doc) : null;
        return t?.nodeType === 1 ? t : null;
      } catch {
        return null;
      }
    });
    const shares = doc ? sharesBefore(doc, targets.filter(Boolean)) : new Map();
    waiting.forEach(({ i }, k) => {
      const share = targets[k] ? (shares.get(targets[k]) ?? 0) : 0;
      entries[i].position = start + share * (end - start);
    });
  }
  return entries;
};

// Each chapter's target and position, null where they can't be told. It
// always answers, since the readout waits for the chapters before it names
// the book instead.
export const placeChapters = (view, chapters, relative, log) =>
  place(view, chapters, relative).catch((err) => {
    log("contents: " + err);
    return chapters.map(() => ({ target: null, position: null }));
  });
