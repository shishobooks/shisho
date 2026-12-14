import { describe, expect, it } from "vitest";

import type { File, FileTrack } from "@/types";

import {
  locateTime,
  sortedTracks,
  timeInFile,
  timelineDuration,
  timelineTracks,
  type TimelineTrack,
} from "./audioTracks";

const track = (
  id: number,
  sortOrder: number,
  durationSeconds: number,
): FileTrack =>
  ({
    id,
    file_id: 42,
    sort_order: sortOrder,
    duration_seconds: durationSeconds,
    filesize_bytes: 1000,
    relative_path: `${sortOrder}.mp3`,
  }) as FileTrack;

const fileWith = (
  tracks: FileTrack[] | undefined,
  duration?: number,
): Pick<File, "id" | "tracks" | "audiobook_duration_seconds"> => ({
  id: 42,
  tracks,
  audiobook_duration_seconds: duration,
});

// Three Tracks of 100, 50 and 200 seconds: 0-100, 100-150, 150-350.
const tracks = timelineTracks(
  fileWith([track(11, 1, 100), track(12, 2, 50), track(13, 3, 200)]),
);

describe("timelineTracks", () => {
  it("lays the Tracks end to end in play order, each at its own stream", () => {
    const shuffled = timelineTracks(
      fileWith([track(13, 3, 200), track(11, 1, 100), track(12, 2, 50)]),
    );
    expect(shuffled).toEqual([
      {
        id: 11,
        url: "/api/books/files/42/tracks/11/stream",
        startSeconds: 0,
        durationSeconds: 100,
      },
      {
        id: 12,
        url: "/api/books/files/42/tracks/12/stream",
        startSeconds: 100,
        durationSeconds: 50,
      },
      {
        id: 13,
        url: "/api/books/files/42/tracks/13/stream",
        startSeconds: 150,
        durationSeconds: 200,
      },
    ]);
  });

  it("plays a File loaded without its Tracks as one Track at the File's stream", () => {
    for (const missing of [undefined, []]) {
      expect(timelineTracks(fileWith(missing, 3600))).toEqual([
        {
          id: null,
          url: "/api/books/files/42/stream",
          startSeconds: 0,
          durationSeconds: 3600,
        },
      ]);
    }
  });

  it("leaves the length of a File with neither Tracks nor a duration unknown", () => {
    expect(timelineTracks(fileWith(undefined))[0].durationSeconds).toBe(0);
  });
});

describe("sortedTracks", () => {
  it("orders by sort order without changing what it was given", () => {
    const given = [track(2, 2, 1), track(1, 1, 1)];
    expect(sortedTracks(given).map((t) => t.id)).toEqual([1, 2]);
    expect(given.map((t) => t.id)).toEqual([2, 1]);
    expect(sortedTracks(undefined)).toEqual([]);
  });
});

describe("timelineDuration", () => {
  it("is where the last Track ends", () => {
    expect(timelineDuration(tracks)).toBe(350);
    expect(timelineDuration([])).toBe(0);
  });
});

describe("locateTime", () => {
  it("finds the Track and the time within it", () => {
    expect(locateTime(tracks, 0)).toEqual({ index: 0, offsetSeconds: 0 });
    expect(locateTime(tracks, 42.5)).toEqual({
      index: 0,
      offsetSeconds: 42.5,
    });
    expect(locateTime(tracks, 120)).toEqual({ index: 1, offsetSeconds: 20 });
    expect(locateTime(tracks, 300)).toEqual({ index: 2, offsetSeconds: 150 });
  });

  it("puts a boundary at the start of the Track that begins there", () => {
    expect(locateTime(tracks, 100)).toEqual({ index: 1, offsetSeconds: 0 });
    expect(locateTime(tracks, 150)).toEqual({ index: 2, offsetSeconds: 0 });
    expect(locateTime(tracks, 99.99)).toEqual({
      index: 0,
      offsetSeconds: 99.99,
    });
  });

  it("puts a time within a millisecond below a boundary in the Track after it", () => {
    // Chapters are stored in whole milliseconds, so one starting at a Track
    // that begins at 10.1235 seconds is stored at 10.123.
    const uneven = timelineTracks(
      fileWith([track(1, 1, 10.1235), track(2, 2, 20)]),
    );
    expect(locateTime(uneven, 10.123)).toEqual({
      index: 1,
      offsetSeconds: 0,
    });
    expect(locateTime(uneven, 10.1226)).toEqual({
      index: 1,
      offsetSeconds: 0,
    });
    // More than a millisecond below is still the Track before.
    expect(locateTime(uneven, 10.122).index).toBe(0);
  });

  it("ends at the end of the last Track", () => {
    expect(locateTime(tracks, 350)).toEqual({ index: 2, offsetSeconds: 200 });
  });

  it("clamps to the File", () => {
    expect(locateTime(tracks, -5)).toEqual({ index: 0, offsetSeconds: 0 });
    expect(locateTime(tracks, 1000)).toEqual({ index: 2, offsetSeconds: 200 });
    expect(locateTime(tracks, Number.NaN)).toEqual({
      index: 0,
      offsetSeconds: 0,
    });
  });

  it("lets a last Track of unknown length take any later time", () => {
    const unknown: TimelineTrack[] = timelineTracks(fileWith(undefined));
    expect(locateTime(unknown, 125)).toEqual({ index: 0, offsetSeconds: 125 });
  });

  it("passes over a Track of no length", () => {
    const withEmpty = timelineTracks(
      fileWith([track(1, 1, 10), track(2, 2, 0), track(3, 3, 10)]),
    );
    expect(locateTime(withEmpty, 10)).toEqual({ index: 2, offsetSeconds: 0 });
  });
});

describe("timeInFile", () => {
  it("adds the Track's start to the time within it", () => {
    expect(timeInFile(tracks, 0, 30)).toBe(30);
    expect(timeInFile(tracks, 1, 20)).toBe(120);
    expect(timeInFile(tracks, 2, 200)).toBe(350);
  });

  it("round-trips with locateTime", () => {
    for (const seconds of [0, 12.25, 100, 149.5, 150, 349]) {
      const { index, offsetSeconds } = locateTime(tracks, seconds);
      expect(timeInFile(tracks, index, offsetSeconds)).toBeCloseTo(seconds);
    }
  });
});
