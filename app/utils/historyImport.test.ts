import { afterEach, describe, expect, it, vi } from "vitest";

import { clipName, clipNames } from "@/utils/historyImport";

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
