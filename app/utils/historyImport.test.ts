import { afterEach, describe, expect, it, vi } from "vitest";

import type { HistoryImport } from "@/types";
import { clipName, clipNames, importCounts } from "@/utils/historyImport";

describe("clipName", () => {
  it("leaves a name that fits alone", () => {
    expect(clipName("Favorites")).toBe("Favorites");
    expect(clipName("a".repeat(60))).toBe("a".repeat(60));
  });

  it("cuts a long name short, by characters, without a trailing space", () => {
    expect(clipName("a".repeat(61))).toBe(`${"a".repeat(59)}…`);
    expect(clipName(`${"a".repeat(58)} ${"b".repeat(10)}`)).toBe(
      `${"a".repeat(58)}…`,
    );
    expect(clipName("😀".repeat(61))).toBe(`${"😀".repeat(59)}…`);
  });
});

describe("clipNames", () => {
  it("gives a tooltip only when a name was cut", () => {
    expect(clipNames(["a", "b"])).toEqual({ text: "a, b" });
    const long = "c".repeat(70);
    expect(clipNames(["a", long])).toEqual({
      text: `a, ${"c".repeat(59)}…`,
      title: `a, ${long}`,
    });
  });
});

describe("clipName, by characters as people see them", () => {
  it("never splits an emoji made of several code points", () => {
    const family = "👨‍👩‍👧";
    expect(clipName(family.repeat(61))).toBe(`${family.repeat(59)}…`);
  });
});

describe("clipName without Intl.Segmenter", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.resetModules();
  });

  it("loads and cuts by code point in a browser that lacks it", async () => {
    vi.stubGlobal("Intl", { ...Intl, Segmenter: undefined });
    vi.resetModules();
    const { clipName: clip } = await import("@/utils/historyImport");
    expect(clip("a".repeat(61))).toBe(`${"a".repeat(59)}…`);
  });
});

describe("importCounts", () => {
  const applied = (counts: Partial<HistoryImport>): HistoryImport => ({
    id: 1,
    created_at: "2026-03-01T00:00:00Z",
    updated_at: "2026-03-01T00:00:00Z",
    service: "audible",
    applied_at: "2026-03-01T12:00:00Z",
    read_throughs_created: 0,
    unlinked_created: 0,
    read_throughs_updated: 0,
    read_throughs_linked: 0,
    ratings_set: 0,
    rows_skipped: 0,
    to_read_added: 0,
    lists_created: 0,
    list_entries_added: 0,
    sessions_created: 0,
    ...counts,
  });

  it("lists what came in, with how many Read-throughs it changed", () => {
    expect(
      importCounts(
        applied({
          read_throughs_created: 9,
          unlinked_created: 1,
          read_throughs_updated: 2,
          sessions_created: 42,
        }),
      ),
    ).toBe(
      "9 Read-throughs added (1 unlinked), 2 updated, 42 listening sessions added",
    );
  });

  it("leaves out what nothing came in for", () => {
    expect(importCounts(applied({ sessions_created: 1 }))).toBe(
      "1 listening session added",
    );
    expect(
      importCounts(
        applied({
          read_throughs_updated: 1,
          read_throughs_linked: 2,
          sessions_created: 4,
        }),
      ),
    ).toBe("1 Read-through updated, 2 linked, 4 listening sessions added");
    expect(importCounts(applied({ ratings_set: 3 }))).toBe("3 Ratings set");
  });

  it("says when nothing came in", () => {
    expect(importCounts(applied({}))).toBe("Nothing new");
  });
});
