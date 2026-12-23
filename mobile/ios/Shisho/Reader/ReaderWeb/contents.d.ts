// For the web app's unit test of contents.js.
interface Section {
  createDocument?: () => Promise<Document> | Document;
}
interface Resolved {
  index: number;
  anchor: (doc: Document) => Element | number | null;
}
export declare const placeChapters: (
  view: {
    book: {
      sections: Section[];
      resolveHref: (href: string) => Resolved | null | Promise<Resolved | null>;
      resources?: { navPath?: string; ncxPath?: string };
    };
    getSectionFractions: () => number[];
  },
  chapters: { href?: string | null }[],
  relative: boolean,
  log: (message: string) => void,
) => Promise<{ target: string | null; position: number | null }[]>;
