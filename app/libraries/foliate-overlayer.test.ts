import { describe, expect, it } from "vitest";

import { Overlayer } from "@/libraries/foliate/overlayer.js";

// A range whose only box is the given one.
const rangeAt = (left: number, top: number, width: number, height: number) =>
  ({
    getClientRects: () => [
      { left, top, width, height, right: left + width, bottom: top + height },
    ],
  }) as unknown as Range;

describe("Overlayer.hitTestAll", () => {
  // Overlapping highlights are each a choice, so a tap finds every one
  // under it, the newest first.
  it("finds every key drawn under the point", () => {
    const overlayer = new Overlayer() as Overlayer & {
      add: (key: string, range: Range, draw: unknown) => void;
    };
    const draw = () =>
      document.createElementNS("http://www.w3.org/2000/svg", "g");
    overlayer.add("a", rangeAt(0, 0, 100, 20), draw);
    overlayer.add("b", rangeAt(50, 0, 100, 20), draw);
    overlayer.add("c", rangeAt(0, 40, 100, 20), draw);

    expect(overlayer.hitTestAll({ x: 60, y: 10 }).map(([key]) => key)).toEqual([
      "b",
      "a",
    ]);
    expect(overlayer.hitTestAll({ x: 10, y: 10 }).map(([key]) => key)).toEqual([
      "a",
    ]);
    expect(overlayer.hitTestAll({ x: 10, y: 30 })).toEqual([]);
  });
});
