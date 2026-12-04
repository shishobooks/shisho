import { describe, expect, it } from "vitest";

import {
  FileTypeCBZ,
  FileTypeEPUB,
  FileTypeM4B,
  FileTypePDF,
  type ChapterInput,
} from "@/types";
import { formatTimestamp } from "@/utils/format";

import {
  getNextChapterTitle,
  normalizeChapterOrder,
  parseTimestampMs,
} from "./chapterUtils";

describe("getNextChapterTitle", () => {
  it('detects "Chapter N" pattern', () => {
    expect(getNextChapterTitle("Chapter 3")).toBe("Chapter 4");
  });

  it('detects "Ch. N" pattern', () => {
    expect(getNextChapterTitle("Ch. 3")).toBe("Ch. 4");
  });

  it('detects "Chapter N: Title" pattern and strips the title', () => {
    expect(getNextChapterTitle("Chapter 3: The Title")).toBe("Chapter 4");
  });

  it('detects "N: Title" pattern and strips the title', () => {
    expect(getNextChapterTitle("3: The Title")).toBe("4");
  });

  it("returns empty string for non-pattern titles", () => {
    expect(getNextChapterTitle("Introduction")).toBe("");
  });

  it("returns empty string for empty input", () => {
    expect(getNextChapterTitle("")).toBe("");
  });
});

describe("formatTimestamp", () => {
  it("formats 0 as 00:00:00.000", () => {
    expect(formatTimestamp(0)).toBe("00:00:00.000");
  });

  it("formats 3661001 as 01:01:01.001", () => {
    expect(formatTimestamp(3661001)).toBe("01:01:01.001");
  });

  it("formats milliseconds correctly", () => {
    expect(formatTimestamp(500)).toBe("00:00:00.500");
  });

  it("formats seconds correctly", () => {
    expect(formatTimestamp(5000)).toBe("00:00:05.000");
  });

  it("formats minutes correctly", () => {
    expect(formatTimestamp(300000)).toBe("00:05:00.000");
  });

  it("formats hours correctly", () => {
    expect(formatTimestamp(3600000)).toBe("01:00:00.000");
  });

  it("formats large values correctly", () => {
    // 99 hours, 59 minutes, 59 seconds, 999 milliseconds
    expect(formatTimestamp(359999999)).toBe("99:59:59.999");
  });

  it("pads single-digit values with leading zeros", () => {
    expect(formatTimestamp(1001)).toBe("00:00:01.001");
  });
});

describe("parseTimestampMs", () => {
  it('parses "01:30:00.500" to 5400500', () => {
    expect(parseTimestampMs("01:30:00.500")).toBe(5400500);
  });

  it('returns null for "invalid"', () => {
    expect(parseTimestampMs("invalid")).toBe(null);
  });

  it('returns null for ""', () => {
    expect(parseTimestampMs("")).toBe(null);
  });

  it("parses what formatTimestamp writes for 100 hours or more", () => {
    const ms = 100 * 3600000 + 1500;
    expect(formatTimestamp(ms)).toBe("100:00:01.500");
    expect(parseTimestampMs(formatTimestamp(ms))).toBe(ms);
  });

  it("rejects hours too large to count in whole milliseconds", () => {
    expect(parseTimestampMs(`${"9".repeat(310)}:00:00.000`)).toBe(null);
    expect(parseTimestampMs("9999999999:00:00.001")).toBe(null);
  });

  it('parses "00:00:00.000" to 0', () => {
    expect(parseTimestampMs("00:00:00.000")).toBe(0);
  });

  it("parses full format without milliseconds", () => {
    expect(parseTimestampMs("01:30:00")).toBe(5400000);
  });

  it("parses short format MM:SS.mmm", () => {
    expect(parseTimestampMs("30:00.500")).toBe(1800500);
  });

  it("parses short format MM:SS without milliseconds", () => {
    expect(parseTimestampMs("30:00")).toBe(1800000);
  });

  it("handles single-digit values", () => {
    expect(parseTimestampMs("1:2:3.4")).toBe(3723400);
  });

  it("pads milliseconds correctly when only 1 digit provided", () => {
    expect(parseTimestampMs("00:00:00.1")).toBe(100);
  });

  it("pads milliseconds correctly when only 2 digits provided", () => {
    expect(parseTimestampMs("00:00:00.12")).toBe(120);
  });

  it("returns null for invalid minutes (>= 60)", () => {
    expect(parseTimestampMs("00:60:00.000")).toBe(null);
  });

  it("returns null for invalid seconds (>= 60)", () => {
    expect(parseTimestampMs("00:00:60.000")).toBe(null);
  });

  it("handles whitespace-only string", () => {
    expect(parseTimestampMs("   ")).toBe(null);
  });

  it("trims whitespace from input", () => {
    expect(parseTimestampMs("  01:00:00.000  ")).toBe(3600000);
  });

  it("returns null for non-string input", () => {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    expect(parseTimestampMs(null as any)).toBe(null);
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    expect(parseTimestampMs(undefined as any)).toBe(null);
  });

  it("returns null for malformed timestamps", () => {
    expect(parseTimestampMs("1:2:3:4")).toBe(null);
    expect(parseTimestampMs("abc:de:fg")).toBe(null);
    expect(parseTimestampMs("00:00:00.")).toBe(null);
  });

  it("is inverse of formatTimestamp", () => {
    const testValues = [0, 1000, 60000, 3600000, 5400500, 3661001];
    for (const ms of testValues) {
      const formatted = formatTimestamp(ms);
      const parsed = parseTimestampMs(formatted);
      expect(parsed).toBe(ms);
    }
  });
});

describe("normalizeChapterOrder", () => {
  const makePageChapter = (
    title: string,
    start_page: number,
  ): ChapterInput => ({
    title,
    start_page,
    children: [],
  });

  const makeTimestampChapter = (
    title: string,
    start_timestamp_ms: number,
  ): ChapterInput => ({
    title,
    start_timestamp_ms,
    children: [],
  });

  it("sorts CBZ chapters by start_page", () => {
    const input = [
      makePageChapter("C", 10),
      makePageChapter("A", 0),
      makePageChapter("B", 5),
    ];
    const result = normalizeChapterOrder(input, FileTypeCBZ);
    expect(result.map((c) => c.title)).toEqual(["A", "B", "C"]);
  });

  it("sorts PDF chapters by start_page", () => {
    const input = [
      makePageChapter("C", 10),
      makePageChapter("A", 0),
      makePageChapter("B", 5),
    ];
    const result = normalizeChapterOrder(input, FileTypePDF);
    expect(result.map((c) => c.title)).toEqual(["A", "B", "C"]);
  });

  it("sorts M4B chapters by start_timestamp_ms", () => {
    const input = [
      makeTimestampChapter("C", 7000),
      makeTimestampChapter("A", 0),
      makeTimestampChapter("B", 3000),
    ];
    const result = normalizeChapterOrder(input, FileTypeM4B);
    expect(result.map((c) => c.title)).toEqual(["A", "B", "C"]);
  });

  it("treats missing start_page as 0 for page-based files", () => {
    const input: ChapterInput[] = [
      { title: "at page 5", start_page: 5, children: [] },
      { title: "no page", children: [] },
    ];
    const result = normalizeChapterOrder(input, FileTypeCBZ);
    expect(result.map((c) => c.title)).toEqual(["no page", "at page 5"]);
  });

  it("treats missing start_timestamp_ms as 0 for M4B", () => {
    const input: ChapterInput[] = [
      { title: "at 5s", start_timestamp_ms: 5000, children: [] },
      { title: "no timestamp", children: [] },
    ];
    const result = normalizeChapterOrder(input, FileTypeM4B);
    expect(result.map((c) => c.title)).toEqual(["no timestamp", "at 5s"]);
  });

  it("leaves EPUB chapters in their original order", () => {
    const input: ChapterInput[] = [
      { title: "Z", href: "z.xhtml", children: [] },
      { title: "A", href: "a.xhtml", children: [] },
      { title: "M", href: "m.xhtml", children: [] },
    ];
    const result = normalizeChapterOrder(input, FileTypeEPUB);
    expect(result.map((c) => c.title)).toEqual(["Z", "A", "M"]);
  });

  it("does not mutate the input array", () => {
    const input = [makePageChapter("B", 5), makePageChapter("A", 0)];
    const snapshot = input.map((c) => c.title);
    normalizeChapterOrder(input, FileTypeCBZ);
    expect(input.map((c) => c.title)).toEqual(snapshot);
  });

  it("returns an empty array unchanged", () => {
    expect(normalizeChapterOrder([], FileTypeCBZ)).toEqual([]);
    expect(normalizeChapterOrder([], FileTypeM4B)).toEqual([]);
    expect(normalizeChapterOrder([], FileTypeEPUB)).toEqual([]);
  });
});
