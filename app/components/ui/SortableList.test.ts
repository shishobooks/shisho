import type { ClientRect } from "@dnd-kit/core";
import { describe, expect, it } from "vitest";

import { restrictToList } from "./SortableList";

const rect = (top: number, height: number): ClientRect => ({
  top,
  bottom: top + height,
  height,
  left: 0,
  right: 300,
  width: 300,
});

// A list from 100 to 400, with a 40-high row in it at 200.
const moved = (y: number, x = 25) =>
  restrictToList({
    transform: { x, y, scaleX: 1, scaleY: 1 },
    draggingNodeRect: rect(200, 40),
    containerNodeRect: rect(100, 300),
  } as Parameters<typeof restrictToList>[0]);

describe("restrictToList", () => {
  it("moves a row only up and down", () => {
    expect(moved(50)).toMatchObject({ x: 0, y: 50 });
  });

  it("stops a row at the top of the list", () => {
    expect(moved(-500).y).toBe(-100);
  });

  it("stops a row at the bottom of the list", () => {
    expect(moved(500).y).toBe(160);
  });
});
