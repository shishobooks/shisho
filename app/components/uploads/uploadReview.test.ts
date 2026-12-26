import { describe, expect, it } from "vitest";

import type { TrackOrderRow } from "@/components/library/TrackOrderList";
import { keepOwnOrder } from "@/components/uploads/uploadReview";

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
