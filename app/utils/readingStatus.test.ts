import { describe, expect, it, vi } from "vitest";

import type { ReadThrough } from "@/types";

import {
  formatProgress,
  readingStatusLabel,
  readingSummary,
  readingTransitions,
  readThroughDatesLabel,
  readThroughDeleteDescription,
  todayDay,
} from "./readingStatus";

const rt = (overrides: Partial<ReadThrough>): ReadThrough => ({
  id: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
  book_id: 1,
  book_title: null,
  book_authors: null,
  book_identifiers: null,
  rating_units: null,
  begin_day: undefined,
  end_day: undefined,
  outcome: "finished",
  paused: false,
  ...overrides,
});

describe("todayDay", () => {
  it("is the browser's local day, not the UTC one", () => {
    // 11pm on Oct 28 in a zone behind UTC is already Oct 29 in UTC.
    vi.setSystemTime(new Date(2026, 9, 28, 23, 30));
    expect(todayDay()).toBe("2026-10-28");
  });

  it("is the day in the user's time zone when they have one", () => {
    // 3pm on Oct 31 in Chicago is already Nov 1 in Kiritimati (UTC+14).
    vi.setSystemTime(new Date("2026-10-31T20:00:00Z"));
    expect(todayDay("Pacific/Kiritimati")).toBe("2026-11-01");
    expect(todayDay("America/Chicago")).toBe("2026-10-31");
    expect(todayDay(null)).toBe("2026-10-31");
  });

  it("pads the month and day", () => {
    vi.setSystemTime(new Date(2026, 0, 5, 12));
    expect(todayDay()).toBe("2026-01-05");
  });
});

describe("readingSummary", () => {
  it("is empty with no Read-throughs", () => {
    expect(readingSummary([])).toBeNull();
  });

  it("is empty with only one underway", () => {
    expect(
      readingSummary([rt({ outcome: "underway", begin_day: "2026-03-01" })]),
    ).toBeNull();
  });

  it("counts finishes and names the latest finish's month", () => {
    expect(
      readingSummary([
        rt({ id: 1, end_day: "2021-06-10" }),
        rt({ id: 2, end_day: "2024-03-02" }),
      ]),
    ).toBe("Read twice, last finished Mar 2024");
  });

  it("says once and counts beyond two", () => {
    expect(readingSummary([rt({ end_day: "2024-03-02" })])).toBe(
      "Read once, last finished Mar 2024",
    );
    expect(
      readingSummary([
        rt({ id: 1, end_day: "2020-01-01" }),
        rt({ id: 2, end_day: "2021-01-01" }),
        rt({ id: 3, end_day: undefined }),
      ]),
    ).toBe("Read 3 times, last finished Jan 2021");
  });

  it("leaves out the month when no finish is dated", () => {
    expect(readingSummary([rt({ end_day: undefined })])).toBe("Read once");
  });

  it("counts abandoned Read-throughs separately", () => {
    expect(
      readingSummary([
        rt({ id: 1, end_day: "2024-03-02" }),
        rt({ id: 2, outcome: "abandoned", end_day: "2025-01-01" }),
      ]),
    ).toBe("Read once, last finished Mar 2024 · Didn't finish once");
    expect(
      readingSummary([rt({ outcome: "abandoned", end_day: "2025-01-01" })]),
    ).toBe("Didn't finish once");
  });
});

describe("readingTransitions", () => {
  it("offers only the transitions valid from each status", () => {
    expect(readingTransitions(null)).toEqual(["start", "finish"]);
    expect(readingTransitions("to_read")).toEqual(["start", "finish"]);
    expect(readingTransitions("currently_reading")).toEqual([
      "pause",
      "finish",
      "abandon",
    ]);
    expect(readingTransitions("paused")).toEqual([
      "resume",
      "finish",
      "abandon",
    ]);
    expect(readingTransitions("read")).toEqual(["start", "finish"]);
    expect(readingTransitions("did_not_finish")).toEqual(["start", "finish"]);
    expect(readingTransitions("reference")).toEqual(["start", "finish"]);
  });
});

describe("readingStatusLabel", () => {
  it("names every status", () => {
    expect(readingStatusLabel("currently_reading")).toBe("Currently Reading");
    expect(readingStatusLabel("paused")).toBe("Paused");
    expect(readingStatusLabel("to_read")).toBe("To Read");
    expect(readingStatusLabel("read")).toBe("Read");
    expect(readingStatusLabel("did_not_finish")).toBe("Did Not Finish");
    expect(readingStatusLabel("reference")).toBe("Reference");
  });
});

describe("formatProgress", () => {
  it.each([
    [0.62, "62%"],
    [0.125, "13%"],
    [1, "100%"],
    [0, "0%"],
    [0.004, "0%"],
  ])("shows %d as %s", (progress, label) => {
    expect(formatProgress(progress)).toBe(label);
  });
});

describe("readThroughDeleteDescription", () => {
  it("says the reading time recorded during it goes too", () => {
    for (const unlinked of [false, true]) {
      for (const underway of [false, true]) {
        expect(readThroughDeleteDescription({ underway, unlinked })).toMatch(
          /reading time recorded during it is deleted too/,
        );
      }
    }
  });

  it("warns that deleting the read underway sends its book back to the start", () => {
    expect(
      readThroughDeleteDescription({ underway: true, unlinked: false }),
    ).toMatch(/Every file opens at the start again/);
    expect(
      readThroughDeleteDescription({ underway: true, unlinked: true }),
    ).not.toMatch(/Every file opens/);
  });

  it("speaks of the reading history, not the book, once it's unlinked", () => {
    expect(
      readThroughDeleteDescription({ underway: false, unlinked: true }),
    ).toMatch(/^It won't count in your reading history anymore/);
  });
});

describe("readThroughDatesLabel", () => {
  it("names its days, or the one day it began and ended on", () => {
    expect(
      readThroughDatesLabel(
        rt({ begin_day: "2026-03-01", end_day: "2026-03-09" }),
      ),
    ).toBe("Mar 1, 2026 to Mar 9, 2026");
    expect(
      readThroughDatesLabel(
        rt({ begin_day: "2026-12-18", end_day: "2026-12-18" }),
      ),
    ).toBe("Dec 18, 2026");
  });
});
