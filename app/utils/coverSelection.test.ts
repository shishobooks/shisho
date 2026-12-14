import { describe, expect, it } from "vitest";

import type { File } from "@/types";

import {
  getCoverFileType,
  getOwnCoverShape,
  selectCoverFile,
} from "./coverSelection";

const file = (overrides: Partial<File> & { id: number }): File =>
  ({
    book_id: 1,
    library_id: 1,
    filepath: "",
    file_type: "epub",
    file_role: "main",
    filesize_bytes: 0,
    ...overrides,
  }) as File;

const epubMain = file({
  id: 1,
  file_type: "epub",
  cover_image_filename: "epub.cover.jpg",
});
const cbzMain = file({
  id: 2,
  file_type: "cbz",
  cover_image_filename: "cbz.cover.jpg",
});
const pdfMain = file({
  id: 3,
  file_type: "pdf",
  cover_image_filename: "pdf.cover.jpg",
});
const mobiMain = file({
  id: 20,
  file_type: "mobi",
  cover_image_filename: "mobi.cover.jpg",
});
const azw3Main = file({
  id: 21,
  file_type: "azw3",
  cover_image_filename: "azw3.cover.jpg",
});
const m4bMain = file({
  id: 4,
  file_type: "m4b",
  cover_image_filename: "m4b.cover.jpg",
});
const epubMainNoCover = file({
  id: 5,
  file_type: "epub",
  cover_image_filename: undefined,
});
const m4bMainNoCover = file({
  id: 6,
  file_type: "m4b",
  cover_image_filename: undefined,
});
const pdfSupplement = file({
  id: 7,
  file_type: "pdf",
  file_role: "supplement",
  cover_image_filename: "supp.cover.jpg",
});
const epubSupplement = file({
  id: 8,
  file_type: "epub",
  file_role: "supplement",
  cover_image_filename: "supp.cover.jpg",
});
const preferredCBZ = file({
  id: 9,
  file_type: "cbz",
  cover_image_filename: "cbz2.cover.jpg",
  is_preferred_cover: true,
});
const mp3Main = file({
  id: 11,
  file_type: "mp3",
  cover_image_filename: "mp3.cover.jpg",
});
const preferredM4B = file({
  id: 10,
  file_type: "m4b",
  cover_image_filename: "m4b2.cover.jpg",
  is_preferred_cover: true,
});

describe("selectCoverFile", () => {
  it("prefers book file in default mode", () => {
    expect(selectCoverFile([m4bMain, epubMain], "book")?.id).toBe(epubMain.id);
  });

  it("falls back to audiobook in default mode when no book file has a cover", () => {
    expect(selectCoverFile([epubMainNoCover, m4bMain], "book")?.id).toBe(
      m4bMain.id,
    );
  });

  it("prefers audiobook in audiobook mode", () => {
    expect(selectCoverFile([epubMain, m4bMain], "audiobook")?.id).toBe(
      m4bMain.id,
    );
  });

  it("falls back to book file in audiobook mode when no audiobook has a cover", () => {
    expect(selectCoverFile([epubMain, m4bMainNoCover], "audiobook")?.id).toBe(
      epubMain.id,
    );
  });

  it("treats an MP3 audiobook like an M4B", () => {
    expect(selectCoverFile([epubMain, mp3Main], "audiobook")?.id).toBe(
      mp3Main.id,
    );
    expect(selectCoverFile([mp3Main, epubMain], "book")?.id).toBe(epubMain.id);
    expect(getCoverFileType([mp3Main], "book")).toBe("audiobook");
    expect(getOwnCoverShape([mp3Main], "book")).toBe("audiobook");
  });

  it("picks the older of two Files of one type, in either order", () => {
    const laterMp3 = { ...mp3Main, id: 99, cover_image_filename: "b.jpg" };
    expect(selectCoverFile([laterMp3, mp3Main], "audiobook")?.id).toBe(
      mp3Main.id,
    );
    expect(selectCoverFile([mp3Main, laterMp3], "audiobook")?.id).toBe(
      mp3Main.id,
    );
    const laterEpub = { ...epubMain, id: 98, cover_image_filename: "c.jpg" };
    expect(selectCoverFile([laterEpub, epubMain], "book")?.id).toBe(
      epubMain.id,
    );
  });

  it("orders M4B before MP3", () => {
    expect(selectCoverFile([mp3Main, m4bMain], "audiobook")?.id).toBe(
      m4bMain.id,
    );
  });

  it("treats CBZ as a book file", () => {
    expect(selectCoverFile([cbzMain], "book")?.id).toBe(cbzMain.id);
  });

  it("treats PDF as a book file", () => {
    expect(selectCoverFile([pdfMain], "book")?.id).toBe(pdfMain.id);
  });

  it("returns null for empty files", () => {
    expect(selectCoverFile([], "book")).toBeNull();
    expect(selectCoverFile(undefined, "book")).toBeNull();
  });

  it("skips files with no cover", () => {
    expect(selectCoverFile([epubMainNoCover, m4bMain], "book")?.id).toBe(
      m4bMain.id,
    );
  });

  it("skips PDF supplement when M4B main has cover", () => {
    expect(selectCoverFile([pdfSupplement, m4bMain], "book")?.id).toBe(
      m4bMain.id,
    );
  });

  it("skips EPUB supplement when M4B main has cover", () => {
    expect(selectCoverFile([epubSupplement, m4bMain], "book")?.id).toBe(
      m4bMain.id,
    );
  });

  it("returns null when only supplements have covers", () => {
    expect(selectCoverFile([pdfSupplement, m4bMainNoCover], "book")).toBeNull();
  });

  it("audiobook_fallback_book behaves like audiobook mode", () => {
    expect(
      selectCoverFile([epubMain, m4bMain], "audiobook_fallback_book")?.id,
    ).toBe(m4bMain.id);
  });

  it("unknown aspect ratio falls through to default", () => {
    expect(selectCoverFile([m4bMain, epubMain], "weird")?.id).toBe(epubMain.id);
  });

  // Preferred cover tests
  it("preferred ebook file wins over first in bucket", () => {
    expect(selectCoverFile([epubMain, preferredCBZ], "book")?.id).toBe(
      preferredCBZ.id,
    );
  });

  it("preferred audiobook file wins over first in bucket", () => {
    expect(selectCoverFile([m4bMain, preferredM4B], "audiobook")?.id).toBe(
      preferredM4B.id,
    );
  });

  it("preferred ebook in non-selected bucket does not affect audiobook selection", () => {
    expect(
      selectCoverFile([epubMain, preferredCBZ, m4bMain], "audiobook")?.id,
    ).toBe(m4bMain.id);
  });

  it("preferred audiobook in non-selected bucket does not affect ebook selection", () => {
    expect(selectCoverFile([epubMain, cbzMain, preferredM4B], "book")?.id).toBe(
      epubMain.id,
    );
  });

  it("no preferred falls back to first file (existing behavior)", () => {
    expect(selectCoverFile([epubMain, cbzMain], "book")?.id).toBe(epubMain.id);
  });

  it("orders EPUB, then AZW3, then MOBI, then CBZ, then PDF", () => {
    expect(
      selectCoverFile([cbzMain, mobiMain, azw3Main, epubMain], "book")?.id,
    ).toBe(epubMain.id);
    expect(selectCoverFile([cbzMain, mobiMain, azw3Main], "book")?.id).toBe(
      azw3Main.id,
    );
    expect(selectCoverFile([pdfMain, cbzMain, mobiMain], "book")?.id).toBe(
      mobiMain.id,
    );
    expect(selectCoverFile([pdfMain, cbzMain], "book")?.id).toBe(cbzMain.id);
  });

  it("preferred MOBI wins over EPUB", () => {
    const preferredMobi = { ...mobiMain, is_preferred_cover: true };
    expect(selectCoverFile([epubMain, preferredMobi], "book")?.id).toBe(
      mobiMain.id,
    );
  });

  it("treats MOBI and AZW3 as book files in audiobook fallback", () => {
    expect(selectCoverFile([mobiMain], "audiobook")?.id).toBe(mobiMain.id);
    expect(selectCoverFile([azw3Main], "audiobook")?.id).toBe(azw3Main.id);
  });
});

describe("getCoverFileType", () => {
  it("returns book by default for empty files", () => {
    expect(getCoverFileType(undefined, "book")).toBe("book");
    expect(getCoverFileType([], "book")).toBe("book");
  });

  it("returns book when an epub main exists (default mode)", () => {
    expect(getCoverFileType([epubMainNoCover], "book")).toBe("book");
  });

  it("returns audiobook when only an m4b main exists (default mode)", () => {
    expect(getCoverFileType([m4bMainNoCover], "book")).toBe("audiobook");
  });

  it("returns book when only a pdf main exists (default mode)", () => {
    expect(getCoverFileType([pdfMain], "book")).toBe("book");
  });

  it("returns audiobook when audiobook mode and m4b main exists", () => {
    expect(
      getCoverFileType([epubMainNoCover, m4bMainNoCover], "audiobook"),
    ).toBe("audiobook");
  });

  it("ignores PDF supplement when picking variant for M4B-only main book", () => {
    expect(getCoverFileType([m4bMainNoCover, pdfSupplement], "book")).toBe(
      "audiobook",
    );
  });

  it("ignores EPUB supplement when picking variant for M4B-only main book", () => {
    expect(getCoverFileType([m4bMainNoCover, epubSupplement], "book")).toBe(
      "audiobook",
    );
  });

  it("returns book when only a MOBI or AZW3 main exists", () => {
    expect(getCoverFileType([mobiMain], "audiobook")).toBe("book");
    expect(getCoverFileType([azw3Main], "audiobook")).toBe("book");
  });

  it("returns book when no main file exists at all", () => {
    expect(getCoverFileType([pdfSupplement], "book")).toBe("book");
  });
});

// A cover on its own, as on the book's page, takes the shape of the File
// the server took it from, which needn't be the kind the library prefers.
describe("getOwnCoverShape", () => {
  it("follows the File the cover comes from", () => {
    expect(getOwnCoverShape([epubMainNoCover, m4bMain], "book")).toBe(
      "audiobook",
    );
    expect(getOwnCoverShape([epubMain, m4bMainNoCover], "audiobook")).toBe(
      "book",
    );
    expect(getOwnCoverShape([epubMain, m4bMain], "audiobook")).toBe(
      "audiobook",
    );
  });

  it("falls back to the kind that would give the cover when none has one", () => {
    expect(getOwnCoverShape([epubMainNoCover, m4bMainNoCover], "book")).toBe(
      "book",
    );
    expect(getOwnCoverShape([m4bMainNoCover], "book")).toBe("audiobook");
  });
});
