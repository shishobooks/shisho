import { describe, expect, it } from "vitest";

import type { TrackOrderRow } from "@/components/library/TrackOrderList";
import {
  fileTrackRow,
  keepOwnOrder,
  outcomesSummary,
} from "@/components/uploads/uploadReview";
import type { UploadFileResponse, UploadMetadataResponse } from "@/types";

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

describe("fileTrackRow", () => {
  it("names a converted file as it's added", () => {
    const f = {
      id: 1,
      folder: "Dune",
      name: "01 Dune.flac",
      converted_name: "01 Dune.m4b",
      track_title: "Chapter 1",
      duration_seconds: 5,
    } as UploadFileResponse;
    expect(fileTrackRow(f).path).toBe("Dune/01 Dune.m4b");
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
    ).toBe("1 kept its own metadata, 2 identified");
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
