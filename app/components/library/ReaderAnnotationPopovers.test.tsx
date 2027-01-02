import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { AnnotationResponse } from "@/types";

import { HighlightPopover } from "./ReaderAnnotationPopovers";

const highlight = {
  id: 1,
  kind: "highlight",
  color: "pink",
  note: null,
  text: "The sea was calm.",
} as AnnotationResponse;

describe("HighlightPopover", () => {
  // Focus on another color would look like a second one chosen.
  it("opens with focus on the Highlight's own color", async () => {
    render(
      <HighlightPopover
        chosen={null}
        highlights={[highlight]}
        onChoose={vi.fn()}
        onColor={vi.fn()}
        onDelete={vi.fn()}
        onNote={vi.fn()}
        onOpenChange={vi.fn()}
        open
        pending={false}
        rect={{ left: 10, top: 10, width: 40, height: 20 }}
      />,
    );

    const pink = await screen.findByRole("button", { name: "Highlight pink" });
    await vi.waitFor(() => expect(pink).toHaveFocus());
  });

  // The chooser's button is gone once one is chosen, so focus goes on.
  it("moves focus to the chosen Highlight's color", async () => {
    const blue = {
      ...highlight,
      id: 2,
      color: "blue",
      text: "The gulls.",
    } as AnnotationResponse;
    const props = {
      highlights: [highlight, blue],
      onChoose: vi.fn(),
      onColor: vi.fn(),
      onDelete: vi.fn(),
      onNote: vi.fn(),
      onOpenChange: vi.fn(),
      open: true,
      pending: false,
      rect: { left: 10, top: 10, width: 40, height: 20 },
    };
    const { rerender } = render(<HighlightPopover chosen={null} {...props} />);
    const choice = await screen.findByRole("button", { name: /The gulls/ });
    choice.focus();

    rerender(<HighlightPopover chosen={blue} {...props} />);

    const own = await screen.findByRole("button", { name: "Highlight blue" });
    await vi.waitFor(() => expect(own).toHaveFocus());
  });

  // While another color change is saved the colors are off, so focus
  // waits for them.
  it("moves focus to the chosen color once it can take it", async () => {
    const blue = {
      ...highlight,
      id: 2,
      color: "blue",
      text: "The gulls.",
    } as AnnotationResponse;
    const props = {
      highlights: [highlight, blue],
      onChoose: vi.fn(),
      onColor: vi.fn(),
      onDelete: vi.fn(),
      onNote: vi.fn(),
      onOpenChange: vi.fn(),
      open: true,
      rect: { left: 10, top: 10, width: 40, height: 20 },
    };
    const { rerender } = render(
      <HighlightPopover chosen={null} pending {...props} />,
    );
    (await screen.findByRole("button", { name: /The gulls/ })).focus();
    rerender(<HighlightPopover chosen={blue} pending {...props} />);
    rerender(<HighlightPopover chosen={blue} pending={false} {...props} />);

    const own = await screen.findByRole("button", { name: "Highlight blue" });
    await vi.waitFor(() => expect(own).toHaveFocus());
  });
});
