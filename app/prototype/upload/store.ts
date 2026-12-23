// PROTOTYPE, throwaway. Fake state for the upload flow (ADR 0040), in memory
// only: nothing is sent to the server and a reload starts over.
import { useSyncExternalStore } from "react";

export type MetaChoice = "identify" | "auto";
export type Outcome =
  | "waiting"
  | "identified"
  | "auto"
  | "nomatch"
  | "skipped"
  | "edited"
  | "joined";
export type Scene = "start" | "review" | "metadata" | "done";

export interface UTrack {
  id: string;
  name: string;
  minutes: number;
  /** Already in the library, when new Tracks join an existing File. */
  existing?: boolean;
}

export interface UFile {
  id: string;
  name: string;
  type: string;
  mb: number;
  progress: number;
  supplement?: boolean;
  supplementOnly?: boolean;
  matchIndex?: number;
  searchTitle?: string;
  searchAuthor?: string;
  /** What a search sends besides title and author; from the file at first. */
  identifiers?: { type: string; value: string }[];
  /** Confidence of the best match, when it isn't a good one. */
  weak?: number;
  narrator?: string;
  tracks?: UTrack[];
  /** Why the Track order may be wrong. */
  orderGuessed?: boolean;
  convertedFrom?: string;
  duplicate?: boolean;
  excluded?: boolean;
  /** Overrides the Book's choice for this File. */
  meta?: MetaChoice;
  outcome?: Outcome;
  noMatch?: boolean;
}

export interface Existing {
  library: string;
  files: string[];
  why: string;
  /** A File the new audio could join as Tracks. */
  joinable?: { label: string; tracks: UTrack[] };
}

export interface UBook {
  id: string;
  title: string;
  author: string;
  hue: number;
  files: UFile[];
  library: string;
  path: string;
  meta: MetaChoice;
  existing?: Existing;
  target: "new" | "existing";
  joinTracks?: boolean;
  /** The question was answered (variant C). */
  answered?: boolean;
  answer?: string;
  status: "review" | "adding" | "added";
}

export interface Problem {
  id: string;
  name: string;
  mb: number;
  reason: string;
  unsupportedType?: string;
}

/** Where a file goes when the user picks another Book for it. */
export type Pick =
  | { in: "upload"; bookId: string }
  | {
      in: "library";
      title: string;
      author: string;
      library: string;
      types: string[];
    };

export interface State {
  scene: Scene;
  books: UBook[];
  problems: Problem[];
  running: boolean;
}

export const LIBRARIES: { name: string; paths: string[] }[] = [
  { name: "Books", paths: ["/media/books", "/media/archive"] },
  { name: "Comics", paths: ["/media/comics"] },
  { name: "Kids", paths: ["/media/kids"] },
];

let seq = 0;
const id = () => `p${++seq}`;

const tracks = (names: string[], minutes = 24): UTrack[] =>
  names.map((name, i) => ({
    id: id(),
    name,
    minutes: minutes + ((i * 7) % 13),
  }));

const pad = (n: number) => String(n).padStart(2, "0");

const book = (
  title: string,
  author: string,
  hue: number,
  files: UFile[],
  extra: Partial<UBook> = {},
): UBook => ({
  id: id(),
  title,
  author,
  hue,
  files,
  library: "Books",
  path: "/media/books",
  meta: "identify",
  target: extra.existing ? "existing" : "new",
  status: "review",
  ...extra,
});

const file = (
  name: string,
  type: string,
  mb: number,
  extra: Partial<UFile> = {},
): UFile => ({ id: id(), name, type, mb, progress: 1, ...extra });

const initialBooks = (): UBook[] => [
  book("Dracula", "Bram Stoker", 350, [
    file("Stoker, Bram - Dracula.epub", "EPUB", 1.4),
    file("Dracula (27 files)", "MP3", 742, {
      narrator: "Corinna Schultz",
      tracks: tracks(
        Array.from(
          { length: 27 },
          (_, i) => `${pad(i + 1)} - Chapter ${i + 1}.mp3`,
        ),
      ),
    }),
  ]),
  book(
    "Frankenstein",
    "Mary Shelley",
    150,
    [file("frankenstein-1818-text.epub", "EPUB", 2.1)],
    {
      existing: {
        library: "Books",
        files: ["EPUB", "M4B"],
        why: "Same title and author",
      },
    },
  ),
  book(
    "The War of the Worlds",
    "H. G. Wells",
    20,
    [
      file("CD3 (6 files)", "MP3", 118, {
        narrator: "Rebecca Dittman",
        tracks: tracks(
          Array.from({ length: 6 }, (_, i) => `CD3 - ${pad(i + 1)}.mp3`),
          11,
        ),
      }),
    ],
    {
      existing: {
        library: "Books",
        files: ["EPUB", "MP3"],
        why: "Same title and author",
        joinable: {
          label: "MP3 read by Rebecca Dittman, 18 Tracks",
          tracks: [1, 2, 4].flatMap((cd) =>
            Array.from({ length: 6 }, (_, i) => ({
              id: id(),
              name: `CD${cd} - ${pad(i + 1)}.mp3`,
              minutes: 11 + i,
              existing: true,
            })),
          ),
        },
      },
    },
  ),
  book(
    "Pride and Prejudice",
    "Jane Austen",
    320,
    [
      file("Pride and Prejudice.m4b", "M4B", 311, {
        narrator: "Karen Savage",
        duplicate: true,
        excluded: true,
      }),
    ],
    {
      existing: {
        library: "Books",
        files: ["EPUB", "M4B"],
        why: "The exact same file is already there",
      },
    },
  ),
  book("The Count of Monte Cristo", "Alexandre Dumas", 220, [
    file("Monte Cristo (118 files)", "MP3", 1904, {
      narrator: "David Clarke",
      progress: 0.41,
      orderGuessed: true,
      tracks: tracks(
        Array.from({ length: 118 }, (_, i) => `montecristo_${i + 1}_dumas.mp3`),
      ),
    }),
  ]),
  book(
    "Little Nemo in Slumberland",
    "Winsor McCay",
    45,
    [
      file("Little Nemo v01.cbz", "CBZ", 164, {
        convertedFrom: "Little Nemo v01.cbr",
        weak: 0.64,
      }),
    ],
    { library: "Comics", path: "/media/comics" },
  ),
  book("Treasure Island", "Robert Louis Stevenson", 190, [
    file("Treasure Island.epub", "EPUB", 3.2),
    file("map.pdf", "PDF", 0.8, { supplement: true }),
  ]),
  book(
    "Alice's Adventures in Wonderland",
    "Lewis Carroll",
    280,
    [file("alice.epub", "EPUB", 4.6)],
    {
      target: "new",
      existing: {
        library: "Kids",
        files: ["EPUB"],
        why: "Same title and author, in another library",
      },
    },
  ),
  book("Middlemarch", "George Eliot", 100, [
    file("Middlemarch.m4b", "M4B", 886, {
      narrator: "Margaret Espaillat",
      progress: 0.12,
    }),
  ]),
  book("untitled_scan_0417", "Unknown author", 0, [
    file("untitled_scan_0417.pdf", "PDF", 48, { noMatch: true, weak: 0 }),
  ]),
  book("Moby-Dick; or, The Whale", "Herman Melville", 205, [
    file("Moby Dick.epub", "EPUB", 1.1, { weak: 0.78 }),
  ]),
  book("The Time Machine", "H. G. Wells", 60, [
    file("wells_time_machine.epub", "EPUB", 0.6),
  ]),
  book("Jane Eyre", "Charlotte Brontë", 10, [
    file("Jane Eyre - Charlotte Bronte.epub", "EPUB", 1.3),
  ]),
  book("The Picture of Dorian Gray", "Oscar Wilde", 260, [
    file("dorian.epub", "EPUB", 0.7),
  ]),
  book("Walden", "Henry David Thoreau", 130, [
    file("Walden.epub", "EPUB", 0.9),
  ]),
  book("The Secret Garden", "Frances Hodgson Burnett", 115, [
    file("SecretGarden.epub", "EPUB", 2.8),
  ]),
];

const initialProblems = (): Problem[] => [
  {
    id: id(),
    name: "The Midnight Ledger.epub",
    mb: 2.2,
    reason:
      "This file is DRM-protected, so only the store's own apps can open it.",
  },
  {
    id: id(),
    name: "old palm books.lit",
    unsupportedType: "LIT",
    mb: 0.4,
    reason: "Shisho can't open LIT files, and no installed plugin can.",
  },
  {
    id: id(),
    name: "Emma.epub",
    mb: 0.1,
    reason: "The file is damaged and can't be read.",
  },
];

let state: State = {
  scene: "start",
  books: [],
  problems: [],
  running: false,
};
const listeners = new Set<() => void>();
const set = (next: Partial<State>) => {
  state = { ...state, ...next };
  listeners.forEach((l) => l());
};
const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => listeners.delete(l);
};
export const useUpload = () => useSyncExternalStore(subscribe, () => state);

const mapBooks = (fn: (b: UBook) => UBook) =>
  set({ books: state.books.map(fn) });
const patchBook = (bookId: string, patch: Partial<UBook>) =>
  mapBooks((b) => (b.id === bookId ? { ...b, ...patch } : b));
const patchFile = (fileId: string, patch: Partial<UFile>) =>
  mapBooks((b) =>
    b.files.some((f) => f.id === fileId)
      ? {
          ...b,
          files: b.files.map((f) => (f.id === fileId ? { ...f, ...patch } : f)),
        }
      : b,
  );

// Fake transfer: about 60 MB a second, one tick every 400 ms.
setInterval(() => {
  if (!state.running) return;
  let budget = 24;
  let busy = false;
  const books = state.books.map((b) => ({
    ...b,
    files: b.files.map((f) => {
      if (f.progress >= 1) return f;
      busy = true;
      if (budget <= 0) return f;
      const take = Math.min(budget, f.mb * (1 - f.progress));
      budget -= take;
      return { ...f, progress: Math.min(1, f.progress + take / f.mb + 1e-6) };
    }),
  }));
  if (!busy) set({ running: false });
  else set({ books });
}, 400);

// Derived -------------------------------------------------------------------

export const isAudio = (f: UFile) => f.type === "MP3" || f.type === "M4B";
export const included = (b: UBook) => b.files.filter((f) => !f.excluded);
export const isTransferring = (b: UBook) =>
  included(b).some((f) => f.progress < 1);
export const isReady = (b: UBook) =>
  b.status === "review" && included(b).length > 0 && !isTransferring(b);
/** Every file in it is left out, so there is nothing to add. */
export const isLeftOut = (b: UBook) =>
  b.status === "review" && included(b).length === 0;
export const fileMeta = (b: UBook, f: UFile): MetaChoice => f.meta ?? b.meta;
export const sameType = (b: UBook, f: UFile) =>
  b.target === "existing" &&
  !f.duplicate &&
  !f.supplement &&
  !b.joinTracks &&
  !!b.existing?.files.includes(f.type);

export const totals = (s: State) => {
  const files = s.books.flatMap((b) => b.files);
  const mb = files.reduce((n, f) => n + f.mb, 0);
  const done = files.reduce((n, f) => n + f.mb * f.progress, 0);
  return {
    mb,
    done,
    percent: mb ? (done / mb) * 100 : 0,
    left: files.filter((f) => f.progress < 1).length,
  };
};

export interface QueueItem {
  book: UBook;
  file: UFile;
  /** An earlier File, or the library, already set the Book's fields. */
  bookSet: boolean;
}
/** Every File the user identifies: ebooks before audiobooks in each Book. */
export const identifyItems = (s: State): QueueItem[] =>
  s.books
    .filter((b) => b.status === "added")
    .flatMap((b) => {
      const mine = included(b)
        .filter((f) => !f.supplement && !(b.joinTracks && f.tracks))
        .filter(
          (f) =>
            f.outcome &&
            f.outcome !== "joined" &&
            fileMeta(b, f) === "identify",
        )
        .sort((x, y) => Number(isAudio(x)) - Number(isAudio(y)));
      return mine.map((f, i) => ({
        book: b,
        file: f,
        bookSet: b.target === "existing" || i > 0,
      }));
    });

export const fileIdentifiers = (f: UFile) =>
  f.identifiers ??
  (f.type === "EPUB"
    ? [{ type: "isbn_13", value: "9780393969047" }]
    : f.type === "M4B"
      ? [{ type: "asin", value: "B0C4F7K2XQ" }]
      : []);

/** One Upload at a time: this one still needs the user. */
export const isOpen = (s: State) =>
  s.books.some((b) => b.status !== "added" && !isLeftOut(b)) ||
  identifyItems(s).some((i) => i.file.outcome === "waiting");

export interface Candidate {
  title: string;
  subtitle?: string;
  authors: string;
  series?: string;
  publisher: string;
  date: string;
  narrator?: string;
  plugin: string;
  confidence: number;
}
export const candidates = (b: UBook, f: UFile): Candidate[] => {
  if (f.noMatch) return [];
  const narrator = isAudio(f) ? (f.narrator ?? "Full cast") : undefined;
  const base = {
    title: f.searchTitle ?? b.title,
    authors: f.searchAuthor ?? b.author,
    narrator,
  };
  const weak = f.searchTitle ? undefined : f.weak;
  return [
    {
      ...base,
      subtitle: isAudio(f) ? undefined : "A Norton Critical Edition",
      series: b.title.startsWith("Little Nemo")
        ? "Little Nemo #1"
        : "Classics Library #12",
      publisher: isAudio(f) ? "LibriVox" : "W. W. Norton",
      date: "May 27, 2016",
      plugin: isAudio(f) ? "Audnexus" : "Open Library",
      confidence: weak ?? 0.96,
    },
    {
      ...base,
      publisher: "Penguin Classics",
      date: "April 29, 2003",
      plugin: "Google Books",
      confidence: Math.min(0.88, (weak ?? 1) - 0.06),
    },
    {
      ...base,
      title: `${base.title} (Annotated)`,
      publisher: "Independently published",
      date: "January 4, 2021",
      plugin: "Google Books",
      confidence: Math.min(0.61, (weak ?? 1) - 0.13),
    },
  ];
};

/** Puts a file on a Book in this upload, or on one already in a library. */
const place = (f: UFile, pick: Pick, meta: MetaChoice = "identify") => {
  const target = state.books.find((b) =>
    pick.in === "upload"
      ? b.id === pick.bookId
      : b.target === "existing" &&
        b.title === pick.title &&
        b.existing?.library === pick.library,
  );
  if (target) {
    patchBook(target.id, { files: [...target.files, f] });
    return target.id;
  }
  if (pick.in === "upload") return;
  const added = book(pick.title, pick.author, 240, [f], {
    existing: { library: pick.library, files: pick.types, why: "You chose it" },
    answered: true,
    meta,
    status: state.books.some((b) => b.status === "review" && !isLeftOut(b))
      ? "review"
      : "added",
  });
  set({ books: [...state.books, added] });
  return added.id;
};

// Actions -------------------------------------------------------------------

export const actions = {
  attach: (problem: Problem, pick: Pick) => {
    if (!problem.unsupportedType) return;
    const supplement = file(problem.name, problem.unsupportedType, problem.mb, {
      supplement: true,
      supplementOnly: true,
    });
    set({ problems: state.problems.filter((p) => p.id !== problem.id) });
    return place(supplement, pick);
  },
  supplement: (bookId: string, fileId: string, supplement: boolean) => {
    const b = state.books.find((b) => b.id === bookId);
    if (!b || !included(b).some((f) => f.id !== fileId && !f.supplement))
      return;
    const f = b.files.find((f) => f.id === fileId);
    if (f && !f.supplementOnly) patchFile(fileId, { supplement });
  },
  start: () =>
    set({
      scene: "review",
      books: initialBooks(),
      problems: initialProblems(),
      running: true,
    }),
  scene: (scene: Scene) => {
    if (scene === "start") {
      set({ scene, books: [], problems: [], running: false });
      return;
    }
    const books = initialBooks();
    set({
      scene,
      books,
      problems: initialProblems(),
      running: scene === "review",
    });
    if (scene === "review") return;
    // Everything arrived and was added, some of it on automatic.
    const auto = new Set(["Walden", "The Secret Garden", "Jane Eyre"]);
    mapBooks((b) => {
      const files = b.files.map((f) => ({ ...f, progress: 1 }));
      return {
        ...b,
        files,
        answered: true,
        meta: auto.has(b.title) ? "auto" : b.meta,
      };
    });
    mapBooks((b) => (isReady(b) ? landed(b) : b));
    if (scene === "done") {
      const outcomes: Outcome[] = ["identified", "identified", "edited"];
      let i = 0;
      mapBooks((b) => ({
        ...b,
        files: b.files.map((f) =>
          f.outcome === "waiting"
            ? {
                ...f,
                outcome: f.noMatch
                  ? "nomatch"
                  : (outcomes[i++ % 7] ?? "identified"),
              }
            : f,
        ),
      }));
    }
  },
  finishTransfers: () => {
    mapBooks((b) => ({
      ...b,
      files: b.files.map((f) => ({ ...f, progress: 1 })),
    }));
    set({ running: false });
  },
  setScene: (scene: Scene) => set({ scene }),
  metaAll: (meta: MetaChoice) =>
    mapBooks((b) =>
      b.status === "review"
        ? {
            ...b,
            meta,
            files: b.files.map((f) => ({ ...f, meta: undefined })),
          }
        : b,
    ),
  destAll: (library: string, path: string) =>
    mapBooks((b) =>
      b.status === "review" && b.target === "new" ? { ...b, library, path } : b,
    ),
  book: patchBook,
  file: patchFile,
  removeBook: (bookId: string) =>
    set({ books: state.books.filter((b) => b.id !== bookId) }),
  removeFile: (fileId: string) =>
    set({
      books: state.books
        .map((b) => ({ ...b, files: b.files.filter((f) => f.id !== fileId) }))
        .filter((b) => b.files.length > 0),
    }),
  moveFile: (fileId: string, to: Pick | "new") => {
    const from = state.books.find((b) => b.files.some((f) => f.id === fileId));
    const moving = from?.files.find((f) => f.id === fileId);
    if (!from || !moving) return;
    const at = state.books.indexOf(from) + 1;
    const rest = state.books.map((b) => ({
      ...b,
      files: b.files.filter((f) => f.id !== fileId),
    }));
    if (to === "new") {
      rest.splice(
        at,
        0,
        book(from.title, from.author, from.hue + 40, [moving], {
          library: from.library,
          path: from.path,
        }),
      );
    }
    set({ books: rest.filter((b) => b.files.length > 0) });
    if (to !== "new") return place(moving, to, from.meta);
  },
  splitTracks: (fileId: string) =>
    mapBooks((b) => ({
      ...b,
      files: b.files.flatMap((f) =>
        f.id === fileId && f.tracks
          ? f.tracks.map((t) =>
              file(t.name, f.type, Math.round(f.mb / f.tracks!.length), {
                narrator: f.narrator,
              }),
            )
          : [f],
      ),
    })),
  reorder: (fileId: string, next: UTrack[]) =>
    patchFile(fileId, { tracks: next, orderGuessed: false }),
  add: (bookIds: string[]) => {
    mapBooks((b) => (bookIds.includes(b.id) ? { ...b, status: "adding" } : b));
    bookIds.forEach((bookId, i) =>
      setTimeout(
        () =>
          mapBooks((b) =>
            b.id === bookId && b.status === "adding" ? landed(b) : b,
          ),
        500 + i * 180,
      ),
    );
  },
  resolve: (fileId: string, outcome: Outcome) => patchFile(fileId, { outcome }),
  autoRest: () =>
    mapBooks((b) => ({
      ...b,
      files: b.files.map((f) =>
        f.outcome === "waiting"
          ? { ...f, outcome: f.noMatch ? "nomatch" : "auto" }
          : f,
      ),
    })),
};

const landed = (b: UBook): UBook => ({
  ...b,
  status: "added",
  files: b.files.map((f) =>
    f.excluded || f.supplement
      ? f
      : {
          ...f,
          outcome:
            b.joinTracks && f.tracks
              ? "joined"
              : fileMeta(b, f) === "identify"
                ? "waiting"
                : f.noMatch
                  ? "nomatch"
                  : "auto",
        },
  ),
});
