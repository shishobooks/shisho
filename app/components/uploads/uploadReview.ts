// What the upload page reads from an Upload, kept beside it so the parts
// of the page agree with each other and with the server's review.
import type { TrackOrderRow } from "@/components/library/TrackOrderList";
import type { PickedBook } from "@/components/uploads/PickBookDialog";
import type {
  UploadAudiobookResponse,
  UploadBookResponse,
  UploadFileResponse,
  UploadLibraryBook,
  UploadMatchResponse,
  UploadMetadataResponse,
  UploadResponse,
  UploadTrackSlot,
} from "@/types";
import { fileTypeLabel, formatCount, formatList } from "@/utils/format";

/**
 * Whether a file is a copy the user chose to leave out. A copy of a library
 * file since deleted isn't one anymore.
 */
export const isLeftOut = (f: UploadFileResponse) =>
  f.copy_answer === "leave_out" &&
  (f.copy_of_file_id != null || f.copy_of_upload_file_id != null);

/**
 * The files a Book adds: arrived, being converted, or added, and not left
 * out as copies.
 */
export const includedFiles = (upload: UploadResponse, bookId: number) =>
  upload.files.filter(
    (f) =>
      f.upload_book_id === bookId &&
      (f.status === "ready" ||
        f.status === "converting" ||
        f.status === "added") &&
      !isLeftOut(f),
  );

/** The library's Book with id, as the Upload knows it. */
export const libraryBook = (
  upload: UploadResponse,
  id: number | null,
): UploadLibraryBook | undefined =>
  id === null ? undefined : upload.library_books.find((b) => b.id === id);

/** A file's type as it'll be added: what it was converted to, if it was. */
export const addedType = (f: UploadFileResponse) =>
  f.converted_file_type ?? f.file_type;

/**
 * Whether a file asks about an exact copy, answered or not, while its Book
 * can still change.
 */
export const hasCopyQuestion = (
  upload: UploadResponse,
  f: UploadFileResponse,
) =>
  // Not a copy in a library the user lost, which the server doesn't name.
  f.copy_of_book_id !== null &&
  // Still asked while it converts again for another library.
  (f.status === "ready" || f.status === "converting") &&
  upload.books.some((b) => b.id === f.upload_book_id && b.status === "review");

/**
 * The library's Book a Book's files are in or join, null for a new Book not
 * yet added, as when the one chosen is in a library the user lost.
 */
export const libraryBookId = (book: UploadBookResponse): number | null =>
  book.target_lost ? null : (book.book_id ?? book.target_book_id);

/**
 * The library a Book's files go to: that of the library Book they join,
 * else the one chosen for it.
 */
export const bookLibraryId = (
  upload: UploadResponse,
  book: UploadBookResponse,
): number | null =>
  libraryBook(upload, libraryBookId(book))?.library_id ?? book.library_id;

/**
 * Whether a Book's files join a Book already in a library, rather than
 * making a new one.
 */
export const joinsLibraryBook = (book: UploadBookResponse) =>
  !book.target_lost && book.target_book_id !== null;

/**
 * What adding Books makes, as "2 books and 1 file": the new Books, and the
 * files that join Books already in a library. Empty when it's nothing.
 */
export const describeAdding = (
  upload: UploadResponse,
  books: UploadBookResponse[],
): string => {
  const joining = books.filter(joinsLibraryBook);
  const files = joining.reduce(
    (n, b) => n + includedFiles(upload, b.id).length,
    0,
  );
  const made = books.length - joining.length;
  return formatList([
    ...(made > 0 ? [formatCount(made, "book")] : []),
    ...(files > 0 ? [formatCount(files, "file")] : []),
  ]);
};

/**
 * The Books of the Upload a file can be moved to: one added only while the
 * user can still reach the Book it became.
 */
export const otherBooks = (upload: UploadResponse, bookId?: number) =>
  upload.books.filter(
    (b) =>
      b.id !== bookId &&
      !b.left_out &&
      (b.status === "review" ||
        (b.status === "added" && b.book_id !== null && b.takes_copies)),
  );

/** Where a file goes, as a move says it, for the Book the user picked. */
export const moveTo = (picked: PickedBook) =>
  "uploadBookId" in picked
    ? { upload_book_id: picked.uploadBookId }
    : { book_id: picked.bookId };

/** A Book's audiobooks, each one audiobook File made of Tracks. */
export const audiobooksOf = (upload: UploadResponse, bookId: number) =>
  upload.audiobooks.filter((a) => a.upload_book_id === bookId);

/** An audiobook's files in the order they play. */
export const audiobookFiles = (
  upload: UploadResponse,
  audiobook: UploadAudiobookResponse,
): UploadFileResponse[] => {
  const byId = new Map(upload.files.map((f) => [f.id, f]));
  return audiobook.file_ids.flatMap((id) => {
    const f = byId.get(id);
    return f ? [f] : [];
  });
};

/** The audiobook a file is a Track of, when it's one. */
export const audiobookOf = (upload: UploadResponse, fileId: number) =>
  upload.audiobooks.find((a) => a.file_ids.includes(fileId));

/** Whether an audiobook's files join, or joined, a File in the library. */
export const joinsLibraryFile = (audiobook: UploadAudiobookResponse) =>
  audiobook.joined !== null || audiobook.joins;

/**
 * Whether a file is a Track joining, or that joined, an audiobook in the
 * library, which keeps that File's metadata: nothing fills it in.
 */
export const joinsLibraryAudiobook = (
  upload: UploadResponse,
  file: UploadFileResponse,
) => {
  const audiobook = audiobookOf(upload, file.id);
  return !!audiobook && joinsLibraryFile(audiobook);
};

/**
 * Whether an audiobook of `count` files is shown as that one file, as a Scan
 * makes it: an audiobook of one Track says nothing more. While others of its
 * folder arrive, it's the audiobook they may join.
 */
export const shownAsFile = (
  audiobook: UploadAudiobookResponse,
  count: number,
) => count === 1 && !audiobook.arriving && !joinsLibraryFile(audiobook);

/**
 * Each file's name as it's added with the folders the others don't share,
 * as "Disc 1/01 Dune.mp3", so Tracks of one name in two discs can be told
 * apart.
 */
export const trackPaths = (files: UploadFileResponse[]): string[] => {
  const parts = files.map((f) => (f.folder ? f.folder.split("/") : []));
  let shared = 0;
  while (
    parts.length > 1 &&
    parts.every((p) => p.length > shared && p[shared] === parts[0][shared])
  ) {
    shared++;
  }
  // One file alone keeps no folder.
  const name = (f: UploadFileResponse) => f.converted_name ?? f.name;
  if (parts.length === 1) return [name(files[0])];
  return files.map((f, i) => [...parts[i].slice(shared), name(f)].join("/"));
};

/**
 * Where each Track of a Book's audiobooks is, by file id: among all of
 * them, so those split from one keep the disc folders that tell them apart.
 */
export const audiobookPaths = (
  upload: UploadResponse,
  bookId: number,
): Map<number, string> => {
  const byId = new Map(upload.files.map((f) => [f.id, f]));
  const included = new Set(includedFiles(upload, bookId).map((f) => f.id));
  const tracks = audiobooksOf(upload, bookId).flatMap((a) =>
    a.file_ids.flatMap((id) => {
      const f = byId.get(id);
      return f && included.has(id) ? [f] : [];
    }),
  );
  const paths = trackPaths(tracks);
  return new Map(tracks.map((f, i) => [f.id, paths[i]]));
};

/**
 * Names Tracks wherever the page shows them, from questions to results:
 * with the folders that tell each from its Book's other Tracks, as
 * audiobookPaths gives them. One left out as a copy is named among those
 * and the Book's other copies left out, so it keeps the name its question
 * gave it. Each Book's names are worked out once, for lists of many.
 */
const trackNamer = (upload: UploadResponse) => {
  const included = new Map<number, Map<number, string>>();
  const withLeftOut = new Map<number, Map<number, string>>();
  return (file: UploadFileResponse): string => {
    const own = file.converted_name ?? file.name;
    const bookId = file.upload_book_id;
    if (bookId === null) return own;
    let paths = included.get(bookId);
    if (!paths) {
      paths = audiobookPaths(upload, bookId);
      included.set(bookId, paths);
    }
    const inBook = paths.get(file.id);
    if (inBook) return inBook;
    let all = withLeftOut.get(bookId);
    if (!all) {
      const ids = new Set(paths.keys());
      const tracks = upload.files.filter(
        (f) =>
          f.upload_book_id === bookId &&
          f.upload_audiobook_id !== null &&
          (ids.has(f.id) || isLeftOut(f)),
      );
      const names = trackPaths(tracks);
      all = new Map(tracks.map((f, i) => [f.id, names[i]]));
      withLeftOut.set(bookId, all);
    }
    return all.get(file.id) ?? own;
  };
};

/** A Track's name, as trackNamer names it. */
export const trackName = (
  upload: UploadResponse,
  file: UploadFileResponse,
): string => trackNamer(upload)(file);

/** Tracks named as trackName names them, so a list reads as the table. */
export const trackNames = (
  upload: UploadResponse,
  files: UploadFileResponse[],
): string[] => {
  const name = trackNamer(upload);
  return files.map((f) => name(f));
};

/**
 * An audiobook's Tracks named as the page lists them: where they went, or
 * go, in the library File they join, else as trackNames names them.
 */
export const audiobookTrackNames = (
  upload: UploadResponse,
  audiobook: UploadAudiobookResponse,
  files: UploadFileResponse[],
): string[] => {
  const names = trackNames(upload, files);
  return files.map((f, i) => {
    const at = audiobook.file_ids.indexOf(f.id);
    return (
      audiobook.joined?.paths[at] ??
      (audiobook.joins ? audiobook.join_paths[at] : undefined) ??
      names[i]
    );
  });
};

/**
 * An audiobook named by one of its Tracks and how many more it has, as
 * "01 Dune.mp3 and 11 more Tracks".
 */
export const audiobookTitle = (name: string, tracks: number) =>
  tracks > 1 ? `${name} and ${formatCount(tracks - 1, "more Track")}` : name;

/**
 * A Book's main files whose metadata is filled in: not Tracks joining an
 * audiobook in the library, which keep that File's.
 */
export const filledFiles = (upload: UploadResponse, bookId: number) =>
  includedFiles(upload, bookId).filter(
    (f) => !f.supplement && !joinsLibraryAudiobook(upload, f),
  );

/** An Upload's file as a row of a Track order list, named `name`. */
export const fileTrackRow = (
  f: UploadFileResponse,
  name: string,
): TrackOrderRow => ({
  key: `file:${f.id}`,
  path: name,
  title: f.track_title,
  durationSeconds: f.duration_seconds,
});

/**
 * Where an audiobook's Tracks go among the library File's it could join,
 * as rows: the File's own Tracks, and the Upload's files marked new.
 */
export const joinRows = (
  upload: UploadResponse,
  audiobook: UploadAudiobookResponse,
): TrackOrderRow[] => {
  const join = audiobook.join;
  if (!join) return [];
  const rows = new Map<string, TrackOrderRow>();
  for (const t of join.tracks) {
    rows.set(`track:${t.id}`, {
      key: `track:${t.id}`,
      path: t.relative_path,
      title: t.title,
      durationSeconds: t.duration_seconds,
    });
  }
  for (const f of audiobookFiles(upload, audiobook)) {
    // Where it would go in the Book's folder, beside the File's own.
    const path = audiobook.join_paths[audiobook.file_ids.indexOf(f.id)];
    rows.set(`file:${f.id}`, {
      ...fileTrackRow(f, path ?? trackName(upload, f)),
      tag: "New",
    });
  }
  return audiobook.join_order.flatMap((slot) => {
    const row = rows.get(slotKey(slot));
    return row ? [row] : [];
  });
};

/** A row's key for a place in a join order. */
export const slotKey = (slot: UploadTrackSlot) =>
  slot.track_id !== null ? `track:${slot.track_id}` : `file:${slot.file_id}`;

/** Whether a join order's row is one of the library File's own Tracks. */
export const isLibraryTrackRow = (row: TrackOrderRow) =>
  row.key.startsWith("track:");

/** The place in a join order a row's key names. */
export const keySlot = (key: string): UploadTrackSlot =>
  key.startsWith("track:")
    ? { track_id: Number(key.slice("track:".length)), file_id: null }
    : { track_id: null, file_id: Number(key.slice("file:".length)) };

/**
 * rows with the library File's own Tracks back in the order they play, in
 * the places they hold: an Upload places new Tracks among them, and only a
 * Book's Reorder Tracks can reorder the File's.
 */
export const keepOwnOrder = (
  rows: TrackOrderRow[],
  own: TrackOrderRow[],
): TrackOrderRow[] => {
  let next = 0;
  return rows.map((row) =>
    isLibraryTrackRow(row) ? (own[next++] ?? row) : row,
  );
};

export type Question =
  | { kind: "copy"; id: string; file: UploadFileResponse; asking: boolean }
  | { kind: "book"; id: string; book: UploadBookResponse; asking: boolean }
  | {
      kind: "order";
      id: string;
      book: UploadBookResponse;
      audiobook: UploadAudiobookResponse;
      asking: boolean;
    }
  | {
      kind: "join";
      id: string;
      book: UploadBookResponse;
      audiobook: UploadAudiobookResponse;
      asking: boolean;
    };

/**
 * The Upload's questions in the order shown: each Book's copies, then the
 * Book itself, then its audiobooks.
 */
export const questionsOf = (upload: UploadResponse): Question[] => {
  const out: Question[] = [];
  for (const book of upload.books) {
    if (book.status !== "review") continue;
    for (const file of upload.files) {
      if (file.upload_book_id === book.id && hasCopyQuestion(upload, file)) {
        out.push({
          kind: "copy",
          id: `upload-question-file-${file.id}`,
          file,
          asking: file.asking_copy,
        });
      }
    }
    if (book.question !== null) {
      out.push({
        kind: "book",
        id: `upload-question-book-${book.id}`,
        book,
        asking: book.asking,
      });
    }
    for (const audiobook of audiobooksOf(upload, book.id)) {
      if (audiobook.join !== null) {
        out.push({
          kind: "join",
          id: `upload-question-join-${audiobook.id}`,
          book,
          audiobook,
          asking: audiobook.asking_join,
        });
      }
      // Asked once its folder has arrived, not shown as answered before.
      if (audiobook.asks_order && !audiobook.arriving) {
        out.push({
          kind: "order",
          id: `upload-question-order-${audiobook.id}`,
          book,
          audiobook,
          asking: audiobook.asking_order,
        });
      }
    }
  }
  return out;
};

const OUTCOMES: Record<UploadMetadataResponse["state"], string> = {
  waiting: "Not filled in yet",
  filling: "Filling in…",
  filled: "Filled in automatically",
  no_match: "No match found",
  failed: "Couldn't be filled in",
  accepted: "Identified",
  skipped: "Kept the file's metadata",
};

/** What came of filling in a File's metadata, in a few words, said of
 *  several Files when files is more than one. */
export const outcomeLabel = (match: UploadMetadataResponse, files = 1) =>
  match.state === "skipped" && files > 1
    ? "Kept the files' metadata"
    : OUTCOMES[match.state];

// The same outcomes, said of a number of Files: one, then several.
const COUNTED: Record<UploadMetadataResponse["state"], [string, string]> = {
  waiting: ["not filled in yet", "not filled in yet"],
  filling: ["filling in", "filling in"],
  filled: ["filled in automatically", "filled in automatically"],
  no_match: ["with no match found", "with no match found"],
  failed: ["couldn't be filled in", "couldn't be filled in"],
  accepted: ["identified", "identified"],
  skipped: ["kept the file's metadata", "kept the files' metadata"],
};

/**
 * What came of filling in several Files' metadata, in one phrase: the
 * outcome when they share one, else how many Files had each.
 */
export const outcomesSummary = (outcomes: UploadMetadataResponse[]) => {
  // An audiobook's Tracks share their File's one outcome.
  const matches = [...new Map(outcomes.map((m) => [m.file_id, m])).values()];
  const counts = new Map<UploadMetadataResponse["state"], number>();
  for (const m of matches) counts.set(m.state, (counts.get(m.state) ?? 0) + 1);
  if (counts.size === 0) return undefined;
  if (counts.size === 1) return outcomeLabel(matches[0], matches.length);
  return [...counts]
    .map(([state, n]) => `${n} ${COUNTED[state][n === 1 ? 0 : 1]}`)
    .join(", ");
};

/**
 * How a Book in the review gets its metadata: its choice, or undefined when
 * one of its Files was set otherwise.
 */
export const bookMetadataChoice = (
  upload: UploadResponse,
  book: UploadBookResponse,
) =>
  filledFiles(upload, book.id).some(
    (f) => f.metadata !== null && f.metadata !== book.metadata,
  )
    ? undefined
    : book.metadata;

/** The Upload's record of how the library File a file became got its
 *  metadata. */
export const matchOfFile = (
  upload: UploadResponse,
  file: Pick<UploadFileResponse, "file_id">,
) =>
  file.file_id === null
    ? undefined
    : upload.outcomes.find((m) => m.file_id === file.file_id);

/** The upload file a match is for. */
export const fileOf = (upload: UploadResponse, match: UploadMatchResponse) =>
  upload.files.find((f) => f.id === match.upload_file_id);

/**
 * The name of the file a match is for, as the table names it: an
 * audiobook by its first Track.
 */
export const matchFileName = (
  upload: UploadResponse,
  match: UploadMatchResponse,
) => {
  const file = fileOf(upload, match);
  if (!file) return undefined;
  const audiobook = audiobookOf(upload, file.id);
  return audiobook
    ? audiobookTitle(trackName(upload, file), audiobook.file_ids.length)
    : (file.converted_name ?? file.name);
};

/**
 * A Book's main files as it adds them, each a File or an audiobook's
 * Tracks, in the order they were chosen, with the label the files step
 * and the review both show: its format, numbered when the Book has two of
 * one format.
 */
export const mainUnits = (upload: UploadResponse, bookId: number) => {
  const units = new Map<string, UploadFileResponse[]>();
  for (const f of includedFiles(upload, bookId)) {
    if (f.supplement) continue;
    const key =
      f.upload_audiobook_id === null
        ? `file-${f.id}`
        : `audiobook-${f.upload_audiobook_id}`;
    units.set(key, [...(units.get(key) ?? []), f]);
  }
  const list = [...units.values()]
    .map((files) => ({
      files,
      type: unitType(upload, files[0]),
      position: Math.min(...files.map((f) => f.position)),
    }))
    .sort((a, b) => a.position - b.position);
  return list.map((unit) => {
    const same = list.filter((o) => o.type === unit.type);
    const type = fileTypeLabel(unit.type ?? "");
    return {
      files: unit.files,
      type: unit.type,
      label: same.length > 1 ? `${type} ${same.indexOf(unit) + 1}` : type,
    };
  });
};

/** The label of each main file of a Book, by its id. */
export const mainFileLabels = (upload: UploadResponse, bookId: number) =>
  new Map(
    mainUnits(upload, bookId).flatMap((u) =>
      u.files.map((f) => [f.id, u.label] as const),
    ),
  );

// What a main file is added as: an audiobook's Tracks as the audiobook.
const unitType = (upload: UploadResponse, f: UploadFileResponse) =>
  (f.upload_audiobook_id !== null &&
    upload.audiobooks.find((a) => a.id === f.upload_audiobook_id)?.file_type) ||
  addedType(f);

/** The label of each File of a Book in the list, by its match. */
export const fileLabels = (
  upload: UploadResponse,
  matches: UploadMatchResponse[],
) => {
  const labels = new Map<number, string>();
  for (const bookId of new Set(matches.map((m) => m.upload_book_id))) {
    for (const [id, label] of mainFileLabels(upload, bookId)) {
      labels.set(id, label);
    }
  }
  for (const m of matches) {
    const f = fileOf(upload, m);
    if (!labels.has(m.upload_file_id) && f) {
      labels.set(m.upload_file_id, fileTypeLabel(addedType(f) ?? ""));
    }
  }
  return labels;
};
