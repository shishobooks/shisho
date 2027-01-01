import { describe, expect, it } from "vitest";

import {
  formatPace,
  placeRows,
  sessionSourceLabel,
} from "@/utils/readingStats";

describe("formatPace", () => {
  const none = {
    words_per_minute: null,
    comic_pages_per_hour: null,
    pdf_pages_per_hour: null,
    listening_speed: null,
  };

  it("shows a speed to the hundredth, without trailing zeros", () => {
    expect(formatPace({ ...none, listening_speed: 1.347 })).toBe("1.35×");
    expect(formatPace({ ...none, listening_speed: 1.5 })).toBe("1.5×");
  });

  it("shows both paces of a book read and listened to", () => {
    expect(
      formatPace({ ...none, words_per_minute: 249.6, listening_speed: 1.35 }),
    ).toBe("250 words per minute · 1.35×");
  });

  it("says one word or page in the singular, as rounded", () => {
    expect(formatPace({ ...none, words_per_minute: 1.2 })).toBe(
      "1 word per minute",
    );
    expect(formatPace({ ...none, comic_pages_per_hour: 0.8 })).toBe(
      "1 page per hour",
    );
    expect(formatPace({ ...none, pdf_pages_per_hour: 1.6 })).toBe(
      "2 pages per hour",
    );
  });

  it("says a pace that rounds to 0 is under the smallest it shows", () => {
    expect(formatPace({ ...none, listening_speed: 0.004 })).toBe("Under 0.01×");
    expect(formatPace({ ...none, words_per_minute: 0.3 })).toBe(
      "Under 1 word per minute",
    );
    expect(formatPace({ ...none, comic_pages_per_hour: 0.3 })).toBe(
      "Under 1 page per hour",
    );
  });

  // The Shisho app's tests round the same values.
  it("rounds halves up", () => {
    expect(formatPace({ ...none, listening_speed: 1.125 })).toBe("1.13×");
    expect(formatPace({ ...none, listening_speed: 0.005 })).toBe("0.01×");
  });

  it("shows nothing without a pace", () => {
    expect(formatPace(none)).toBeNull();
    expect(formatPace(null)).toBeNull();
  });
});

describe("sessionSourceLabel", () => {
  it("names the web reader and the web player apart, and marks estimates", () => {
    expect(
      sessionSourceLabel({
        source: "web_reader",
        kind: "reading",
        measured: true,
      }),
    ).toBe("Shisho web reader");
    expect(
      sessionSourceLabel({
        source: "web_reader",
        kind: "listening",
        measured: true,
      }),
    ).toBe("Shisho web player");
    expect(
      sessionSourceLabel({
        source: "koreader",
        kind: "reading",
        measured: false,
      }),
    ).toBe("KOReader (estimated)");
    expect(
      sessionSourceLabel({
        source: "crosspoint",
        kind: "reading",
        measured: false,
      }),
    ).toBe("CrossPoint (estimated)");
    expect(
      sessionSourceLabel({
        source: "crossink",
        kind: "reading",
        measured: false,
      }),
    ).toBe("CrossInk (estimated)");
  });

  it("names the Shisho app's reader and player apart", () => {
    expect(
      sessionSourceLabel({
        source: "shisho_app",
        kind: "reading",
        measured: true,
      }),
    ).toBe("Shisho app reader");
    expect(
      sessionSourceLabel({
        source: "shisho_app",
        kind: "listening",
        measured: true,
      }),
    ).toBe("Shisho app player");
  });
});

describe("placeRows", () => {
  it("splits the web into the reader and the player, most time first", () => {
    expect(
      placeRows([
        {
          source: "web_reader",
          device_id: null,
          device_name: null,
          reading_seconds: 600,
          listening_seconds: 3000,
        },
        {
          source: "kobo",
          device_id: null,
          device_name: "Bedside Kobo",
          reading_seconds: 1200,
          listening_seconds: 0,
        },
      ]),
    ).toEqual([
      {
        label: "Shisho web player",
        reading_seconds: 0,
        listening_seconds: 3000,
      },
      { label: "Bedside Kobo", reading_seconds: 1200, listening_seconds: 0 },
      {
        label: "Shisho web reader",
        reading_seconds: 600,
        listening_seconds: 0,
      },
    ]);
  });

  it("leaves out the half of the web with no time, and names a removed device by its kind", () => {
    expect(
      placeRows([
        {
          source: "web_reader",
          device_id: null,
          device_name: null,
          reading_seconds: 600,
          listening_seconds: 0,
        },
        {
          source: "koreader",
          device_id: null,
          device_name: null,
          reading_seconds: 60,
          listening_seconds: 0,
        },
      ]),
    ).toEqual([
      {
        label: "Shisho web reader",
        reading_seconds: 600,
        listening_seconds: 0,
      },
      { label: "KOReader", reading_seconds: 60, listening_seconds: 0 },
    ]);
  });

  it("names a Shisho app Device by name, and a removed one by its reader and player", () => {
    expect(
      placeRows([
        {
          source: "shisho_app",
          device_id: null,
          device_name: "iPhone 17 Pro",
          reading_seconds: 60,
          listening_seconds: 600,
        },
        {
          source: "shisho_app",
          device_id: null,
          device_name: null,
          reading_seconds: 120,
          listening_seconds: 300,
        },
      ]),
    ).toEqual([
      { label: "iPhone 17 Pro", reading_seconds: 60, listening_seconds: 600 },
      {
        label: "Shisho app player",
        reading_seconds: 0,
        listening_seconds: 300,
      },
      {
        label: "Shisho app reader",
        reading_seconds: 120,
        listening_seconds: 0,
      },
    ]);
  });
});
