import { describe, expect, it } from "vitest";

import type { TrackOrderRow } from "@/components/library/TrackOrderList";
import {
  audiobookTrackNames,
  bookMetadataChoice,
  keepOwnOrder,
  mainFileLabels,
  mainUnits,
  matchFileName,
  otherBooks,
  outcomesSummary,
  trackNames,
} from "@/components/uploads/uploadReview";
import type {
  UploadBookResponse,
  UploadFileResponse,
  UploadMatchResponse,
  UploadMetadataResponse,
  UploadResponse,
} from "@/types";

const row = (key: string): TrackOrderRow => ({
  key,
  path: key,
  title: null,
  durationSeconds: null,
});

describe("keepOwnOrder", () => {
  const own = [row("track:1"), row("track:2")];
  const keys = (rows: TrackOrderRow[]) => rows.map((r) => r.key);

  it("keeps a new Track where it was dropped", () => {
    const dropped = [row("track:1"), row("file:9"), row("track:2")];
    expect(keys(keepOwnOrder(dropped, own))).toEqual([
      "track:1",
      "file:9",
      "track:2",
    ]);
  });

  it("puts the File's own Tracks back in the order they play", () => {
    const dragged = [row("track:2"), row("file:9"), row("track:1")];
    expect(keys(keepOwnOrder(dragged, own))).toEqual([
      "track:1",
      "file:9",
      "track:2",
    ]);
  });
});

describe("trackName", () => {
  const track = (
    id: number,
    folder: string,
    name: string,
    more: Partial<UploadFileResponse> = {},
  ) =>
    ({
      id,
      folder,
      name,
      converted_name: null,
      upload_book_id: 1,
      status: "ready",
      copy_answer: null,
      copy_of_file_id: null,
      copy_of_upload_file_id: null,
      ...more,
    }) as UploadFileResponse;
  const uploadOf = (files: UploadFileResponse[], audiobooks: number[][]) =>
    ({
      files,
      audiobooks: audiobooks.map((ids, i) => ({
        id: i + 1,
        upload_book_id: 1,
        file_ids: ids,
      })),
    }) as unknown as UploadResponse;

  it("keeps the folders that tell a Book's Tracks apart, and no more", () => {
    const files = [
      track(1, "audio/Two Rivers/Disc 1", "Track 01.mp3"),
      track(2, "audio/Two Rivers/Disc 2", "Track 01.mp3"),
    ];
    const upload = uploadOf(files, [[1, 2]]);
    expect(trackNames(upload, files)).toEqual([
      "Disc 1/Track 01.mp3",
      "Disc 2/Track 01.mp3",
    ]);
    // Split into one audiobook each, they're still told apart.
    expect(trackNames(uploadOf(files, [[1], [2]]), files)).toEqual([
      "Disc 1/Track 01.mp3",
      "Disc 2/Track 01.mp3",
    ]);
  });

  it("names Tracks of one folder by their own names, as they're added", () => {
    const files = [
      track(1, "upload-samples/The Quiet Hours", "Opening.flac", {
        converted_name: "Opening.m4b",
      }),
      track(2, "upload-samples/The Quiet Hours", "Closing.mp3"),
    ];
    expect(trackNames(uploadOf(files, [[1, 2]]), files)).toEqual([
      "Opening.m4b",
      "Closing.mp3",
    ]);
  });

  it("keeps a Track's folders once it's left out", () => {
    // Split into one audiobook each, then both left out as copies: named
    // as their questions named them.
    const files = [1, 2].map((id) =>
      track(id, `Two Rivers/Disc ${id}`, "Track 01.mp3", {
        upload_audiobook_id: id,
        copy_answer: "leave_out",
        copy_of_file_id: 10 + id,
      }),
    );
    expect(trackNames(uploadOf(files, [[1], [2]]), files)).toEqual([
      "Disc 1/Track 01.mp3",
      "Disc 2/Track 01.mp3",
    ]);
  });

  it("names Tracks joining the library's audiobook where they go in it", () => {
    const files = [track(1, "Dune", "01.mp3"), track(2, "Dune", "02.mp3")];
    const upload = uploadOf(files, [[1, 2]]);
    const joining = {
      ...upload.audiobooks[0],
      joins: true,
      joined: null,
      join_paths: ["CD2/01.mp3", "CD2/02.mp3"],
    };
    expect(audiobookTrackNames(upload, joining, files)).toEqual([
      "CD2/01.mp3",
      "CD2/02.mp3",
    ]);
    // Not once they make a new Book instead.
    expect(
      audiobookTrackNames(upload, { ...joining, joins: false }, files),
    ).toEqual(["01.mp3", "02.mp3"]);
  });

  it("names an audiobook's match by its first Track and how many more", () => {
    const files = [
      track(1, "Two Rivers/Disc 1", "Track 01.mp3", { upload_audiobook_id: 1 }),
      track(2, "Two Rivers/Disc 2", "Track 01.mp3", { upload_audiobook_id: 1 }),
    ];
    const upload = uploadOf(files, [[1, 2]]);
    expect(
      matchFileName(upload, { upload_file_id: 1 } as UploadMatchResponse),
    ).toBe("Disc 1/Track 01.mp3 and 1 more Track");
  });

  it("changes no Track's name when one of them is left out", () => {
    const files = [
      track(1, "Two Rivers/Disc 1", "Track 01.mp3", {
        upload_audiobook_id: 1,
        copy_answer: "leave_out",
        copy_of_file_id: 11,
      }),
      track(2, "Two Rivers/Disc 2", "Track 01.mp3", {
        upload_audiobook_id: 2,
      }),
    ];
    expect(trackNames(uploadOf(files, [[1], [2]]), files)).toEqual([
      "Disc 1/Track 01.mp3",
      "Disc 2/Track 01.mp3",
    ]);
  });

  it("tells a left-out audiobook's Tracks apart among themselves", () => {
    const files = [1, 2].map((id) =>
      track(id, `Two Rivers/Disc ${id}`, "Track 01.mp3", {
        copy_answer: "leave_out",
        copy_of_file_id: 10 + id,
      }),
    );
    expect(trackNames(uploadOf(files, [[1, 2]]), files)).toEqual([
      "Disc 1/Track 01.mp3",
      "Disc 2/Track 01.mp3",
    ]);
  });
});

describe("bookMetadataChoice", () => {
  it("takes an audiobook's choice from its first Track, as the server does", () => {
    // Split, its second Track set to Automatic, and combined again.
    const files = [1, 2].map(
      (id) =>
        ({
          id,
          upload_book_id: 1,
          upload_audiobook_id: 1,
          status: "ready",
          supplement: false,
          copy_answer: null,
          metadata: id === 2 ? "automatic" : null,
        }) as UploadFileResponse,
    );
    const upload = {
      files,
      audiobooks: [
        {
          id: 1,
          upload_book_id: 1,
          file_ids: [1, 2],
          joins: false,
          joined: null,
        },
      ],
    } as unknown as UploadResponse;
    expect(
      bookMetadataChoice(upload, {
        id: 1,
        metadata: "identify",
      } as UploadBookResponse),
    ).toBe("identify");
  });
});

describe("outcomesSummary", () => {
  let next = 0;
  const outcome = (state: UploadMetadataResponse["state"], fileId = ++next) =>
    ({ state, file_id: fileId }) as UploadMetadataResponse;

  it("says a shared outcome once, of every file", () => {
    expect(outcomesSummary([])).toBeUndefined();
    expect(outcomesSummary([outcome("accepted")])).toBe("Identified");
    expect(outcomesSummary([outcome("skipped"), outcome("skipped")])).toBe(
      "Kept the files' metadata",
    );
  });

  it("counts the files of each outcome when they differ", () => {
    expect(
      outcomesSummary([
        outcome("skipped"),
        outcome("accepted"),
        outcome("accepted"),
      ]),
    ).toBe("1 kept the file's metadata, 2 identified");
  });

  it("counts an audiobook's Tracks as its one File", () => {
    expect(
      outcomesSummary([
        outcome("accepted"),
        outcome("filled", 99),
        outcome("filled", 99),
        outcome("filled", 99),
      ]),
    ).toBe("1 identified, 1 filled in automatically");
  });
});

describe("mainUnits", () => {
  const f = (
    id: number,
    file_type: string,
    overrides: Partial<UploadFileResponse> = {},
  ) =>
    ({
      id,
      file_type,
      converted_file_type: null,
      upload_book_id: 1,
      upload_audiobook_id: null,
      status: "ready",
      supplement: false,
      position: id,
      ...overrides,
    }) as UploadFileResponse;

  it("numbers two of a format in the order they were chosen, an audiobook's Tracks as one", () => {
    const upload = {
      files: [
        f(1, "m4b", { position: 5 }),
        f(2, "epub"),
        f(3, "mp3", { upload_audiobook_id: 7 }),
        f(4, "mp3", { upload_audiobook_id: 7 }),
        f(6, "pdf", { supplement: true }),
      ],
      audiobooks: [{ id: 7, file_type: "m4b" }],
    } as unknown as UploadResponse;
    expect(mainUnits(upload, 1).map((u) => u.label)).toEqual([
      "EPUB",
      "M4B 1",
      "M4B 2",
    ]);
    expect(mainFileLabels(upload, 1)).toEqual(
      new Map([
        [2, "EPUB"],
        [3, "M4B 1"],
        [4, "M4B 1"],
        [1, "M4B 2"],
      ]),
    );
  });
});

describe("otherBooks", () => {
  const b = (id: number, overrides: Partial<UploadBookResponse> = {}) =>
    ({
      id,
      status: "added",
      book_id: 40 + id,
      left_out: false,
      takes_copies: true,
      ...overrides,
    }) as UploadBookResponse;

  it("offers a Book added only while the user can reach the Book it became", () => {
    const upload = {
      books: [
        b(1, { status: "review", book_id: null }),
        b(2),
        b(3, { takes_copies: false }),
        b(4, { book_id: null }),
      ],
    } as UploadResponse;
    expect(otherBooks(upload, 1).map((x) => x.id)).toEqual([2]);
  });
});
