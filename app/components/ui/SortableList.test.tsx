import type { ClientRect } from "@dnd-kit/core";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { isSortableDragActive } from "./sortableDrag";
import { restrictToList, SortableList } from "./SortableList";

const rect = (top: number, height: number): ClientRect => ({
  top,
  bottom: top + height,
  height,
  left: 0,
  right: 300,
  width: 300,
});

// A list from 100 to 400, with a 40-high row in it at 200, in a scrolling
// body showing 150 to 300 of it.
const moved = (
  y: number,
  { keyboard = false, x = 25 }: { keyboard?: boolean; x?: number } = {},
) =>
  restrictToList({
    transform: { x, y, scaleX: 1, scaleY: 1 },
    activatorEvent: keyboard
      ? new KeyboardEvent("keydown")
      : new PointerEvent("pointerdown"),
    draggingNodeRect: rect(200, 40),
    containerNodeRect: rect(100, 300),
    scrollableAncestorRects: [rect(150, 150)],
  } as unknown as Parameters<typeof restrictToList>[0]);

describe("restrictToList", () => {
  it("moves a row only up and down", () => {
    expect(moved(20)).toMatchObject({ x: 0, y: 20 });
  });

  it("stops a row dragged with the pointer at the edges of what's in view", () => {
    expect(moved(-500).y).toBe(-50);
    expect(moved(500).y).toBe(60);
  });

  it("stops a row moved from the keyboard only at the ends of the list", () => {
    expect(moved(-500, { keyboard: true }).y).toBe(-100);
    expect(moved(500, { keyboard: true }).y).toBe(160);
  });
});

describe("SortableList", () => {
  it("doesn't count a drag let go before it got going as still underway", () => {
    render(
      <SortableList
        getItemId={(item) => item}
        items={["a", "b"]}
        renderItem={(item, _index, drag) => (
          <div {...drag.attributes} {...drag.listeners}>
            {item}
          </div>
        )}
      />,
    );

    const pointer = { button: 0, isPrimary: true, clientX: 0 };
    fireEvent.pointerDown(screen.getByText("a"), { ...pointer, clientY: 0 });
    // Past the distance that starts a drag, and let go before React has
    // rendered it.
    act(() => {
      fireEvent.pointerMove(document, { ...pointer, clientY: 20 });
      fireEvent.pointerUp(document, { ...pointer, clientY: 20 });
    });

    expect(isSortableDragActive()).toBe(false);
  });
});
