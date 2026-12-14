import { describe, expect, it } from "vitest";

import {
  canAddChapters,
  coverRank,
  isAudiobookFileType,
  isEbookFileType,
  isMainEligibleFileType,
  isReflowableFileType,
} from "./fileTypes";

describe("isEbookFileType", () => {
  it("includes every ebook format", () => {
    for (const ft of ["epub", "kepub", "azw3", "mobi", "cbz", "pdf"]) {
      expect(isEbookFileType(ft)).toBe(true);
    }
  });

  it("excludes audiobooks and other files", () => {
    for (const ft of ["m4b", "mp3", "txt", "azw", ""]) {
      expect(isEbookFileType(ft)).toBe(false);
    }
  });
});

describe("isAudiobookFileType", () => {
  it("includes M4B and MP3", () => {
    expect(isAudiobookFileType("m4b")).toBe(true);
    expect(isAudiobookFileType("mp3")).toBe(true);
  });

  it("excludes ebooks and other files", () => {
    for (const ft of [
      "epub",
      "kepub",
      "azw3",
      "mobi",
      "cbz",
      "pdf",
      "m4a",
      "",
    ]) {
      expect(isAudiobookFileType(ft)).toBe(false);
    }
  });
});

describe("canAddChapters", () => {
  it("allows page-based files and every audiobook type", () => {
    for (const ft of ["cbz", "pdf", "m4b", "mp3"]) {
      expect(canAddChapters(ft)).toBe(true);
    }
  });

  it("refuses reflowable ebooks", () => {
    for (const ft of ["epub", "kepub", "azw3", "mobi"]) {
      expect(canAddChapters(ft)).toBe(false);
    }
  });
});

describe("isReflowableFileType", () => {
  it("includes EPUB, KePub, AZW3, and MOBI and nothing else", () => {
    for (const ft of ["epub", "kepub", "azw3", "mobi"]) {
      expect(isReflowableFileType(ft)).toBe(true);
    }
    for (const ft of ["cbz", "pdf", "m4b", "mp3", "azw", ""]) {
      expect(isReflowableFileType(ft)).toBe(false);
    }
  });
});

describe("isMainEligibleFileType", () => {
  it("includes every built-in type", () => {
    for (const ft of [
      "epub",
      "kepub",
      "azw3",
      "mobi",
      "cbz",
      "pdf",
      "m4b",
      "mp3",
    ]) {
      expect(isMainEligibleFileType(ft)).toBe(true);
    }
  });

  it("excludes other types", () => {
    for (const ft of ["txt", "azw", "prc", ""]) {
      expect(isMainEligibleFileType(ft)).toBe(false);
    }
  });
});

describe("coverRank", () => {
  it("orders EPUB, KePub, AZW3, MOBI, CBZ, PDF, and M4B before MP3", () => {
    expect(coverRank("epub")).toBeLessThan(coverRank("kepub"));
    expect(coverRank("kepub")).toBeLessThan(coverRank("azw3"));
    expect(coverRank("azw3")).toBeLessThan(coverRank("mobi"));
    expect(coverRank("mobi")).toBeLessThan(coverRank("cbz"));
    expect(coverRank("cbz")).toBeLessThan(coverRank("pdf"));
    expect(coverRank("m4b")).toBeLessThan(coverRank("mp3"));
    expect(coverRank("pdf")).toBeLessThan(coverRank("plugin-format"));
    expect(coverRank("mp3")).toBeLessThan(coverRank("plugin-format"));
  });
});
