// foliate's loader loads what a chapter names one after another, waiting
// for each (Loader.loadReplaced and replaceCSS in epub.js). A photo
// cookbook's chapter names dozens of photos, each a read of the book and
// an inflate, so the reader reads them ahead, a few at a time, and each of
// foliate's asks takes the read already made, as the web reader fetches
// them ahead (openRangeEPUB in app/libraries/rangeEpub.ts).

// The path in the book that ref, written in the document at base, names,
// resolved as foliate resolves it (resolveURL in epub.js) so the two agree.
const resolveHref = (ref, base) => {
  const root = "https://invalid.invalid/";
  try {
    const url = new URL(ref, root + base);
    if (url.origin !== new URL(root).origin) return null;
    url.search = "";
    return decodeURI(url.href.replace(root, ""));
  } catch {
    return null;
  }
};

const resolveAll = (refs, base) =>
  refs
    .filter((ref) => ref !== "")
    .map((ref) => resolveHref(ref, base))
    .filter((href) => href !== null);

// What a stylesheet's url()s name, as foliate's replaceCSS finds them.
export const stylesheetHrefs = (css, base) =>
  resolveAll(
    [...css.matchAll(/url\(\s*["']?([^'"\n]*?)\s*["']?\s*\)/gi)].map(
      (match) => match[1],
    ),
    base,
  );

const XLINK = "http://www.w3.org/1999/xlink";

// The resources a chapter's document names that foliate loads with it,
// found with the selectors Loader.loadReplaced uses. A link with a
// #fragment names another chapter, which foliate doesn't load with it, but
// the caller keeps only what foliate reads whole.
export const documentHrefs = (text, base) => {
  let doc = new DOMParser().parseFromString(text, "application/xhtml+xml");
  if (doc.querySelector("parsererror"))
    doc = new DOMParser().parseFromString(text, "text/html");
  const refs = [];
  for (const [selector, attribute] of [
    ["link[href]", "href"],
    ["[src]", "src"],
    ["[poster]", "poster"],
    ["object[data]", "data"],
  ])
    for (const el of doc.querySelectorAll(selector))
      refs.push(el.getAttribute(attribute) ?? "");
  for (const el of doc.querySelectorAll("[*|href]:not([href])"))
    refs.push(el.getAttributeNS(XLINK, "href") ?? "");
  for (const el of doc.querySelectorAll("[srcset]"))
    for (const candidate of el.getAttribute("srcset").split(","))
      refs.push(candidate.trim().split(/\s+/)[0]);
  const inline = [
    ...[...doc.querySelectorAll("style")].map((el) => el.textContent ?? ""),
    ...[...doc.querySelectorAll("[style]")].map(
      (el) => el.getAttribute("style") ?? "",
    ),
  ];
  return [
    ...resolveAll(refs, base),
    ...inline.flatMap((css) => stylesheetHrefs(css, base)),
  ];
};

// Reads names ahead with read, at most limit at a time, in order. take
// hands over a read made ahead, or reads now what wasn't. Starting again,
// for the next chapter, lets the reads foliate never asked for go: it
// already holds those, as a font another chapter loaded. add queues more
// for the same chapter, as what its stylesheet names.
export const readAhead = (read, limit) => {
  let early = new Map();
  let queue = [];
  let running = 0;
  const pump = () => {
    while (running < limit && queue.length) {
      const name = queue.shift();
      let data;
      try {
        data = Promise.resolve(read(name));
      } catch (error) {
        data = Promise.reject(error);
      }
      early.set(name, data);
      running++;
      const done = () => {
        running--;
        pump();
      };
      data.then(done, done);
    }
  };
  return {
    start(names) {
      early = new Map();
      queue = [...new Set(names)];
      pump();
    },
    add(names) {
      for (const name of names)
        if (!early.has(name) && !queue.includes(name)) queue.push(name);
      pump();
    },
    take(name) {
      const data = early.get(name);
      if (!data) {
        queue = queue.filter((queued) => queued !== name);
        return read(name);
      }
      early.delete(name);
      // One that failed ahead is read again, as foliate would ask.
      return data.catch(() => read(name));
    },
  };
};
