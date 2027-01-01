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
});
