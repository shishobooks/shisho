import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import BookmarkNoteDialog from "./BookmarkNoteDialog";

const renderDialog = (mode: "add" | "edit") =>
  render(
    <BookmarkNoteDialog
      initialNote={mode === "edit" ? "The storm." : undefined}
      isPending={false}
      mode={mode}
      onOpenChange={vi.fn()}
      onSave={vi.fn()}
      open
      seconds={90}
    />,
  );

describe("BookmarkNoteDialog", () => {
  // An edit is for the note, so typing goes straight on from its end.
  it("opens an edit at the end of the note", () => {
    renderDialog("edit");
    const field = screen.getByLabelText("Note") as HTMLTextAreaElement;
    expect(field).toHaveFocus();
    expect(field.selectionStart).toBe("The storm.".length);
  });

  // A Bookmark is often added with no note, so the field waits to be chosen.
  it("leaves the note alone when adding", () => {
    renderDialog("add");
    expect(screen.getByLabelText("Note")).not.toHaveFocus();
  });
});
