import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import AnnotationNoteDialog from "./AnnotationNoteDialog";

const renderDialog = (onSave = vi.fn().mockResolvedValue(undefined)) => {
  render(
    <AnnotationNoteDialog
      description="The sea was calm."
      isPending={false}
      onOpenChange={vi.fn()}
      onSave={onSave}
      open
      title="Highlight Note"
    />,
  );
  return onSave;
};

afterEach(() => {
  vi.restoreAllMocks();
});

describe("AnnotationNoteDialog", () => {
  it.each([
    ["Command", "{Meta>}{Enter}{/Meta}"],
    ["Control", "{Control>}{Enter}{/Control}"],
  ])("saves on %s+Enter", async (_, keys) => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const onSave = renderDialog();
    await user.type(screen.getByLabelText("Note"), "Quiet here.");

    await user.keyboard(keys);

    expect(onSave).toHaveBeenCalledWith("Quiet here.");
  });

  // Editing carries on from the end of the note, not its start, each time
  // the dialog opens, with the note it had or another.
  it("puts the caret after the note it opens with", () => {
    const props = {
      description: "The sea was calm.",
      isPending: false,
      onOpenChange: vi.fn(),
      onSave: vi.fn(),
      title: "Highlight Note",
    };
    const caret = () => {
      const field = screen.getByLabelText("Note") as HTMLTextAreaElement;
      expect(field).toHaveFocus();
      return [field.selectionStart, field.selectionEnd, field.value.length];
    };
    const { rerender } = render(
      <AnnotationNoteDialog {...props} initialNote="Quiet here." open />,
    );
    expect(caret()).toEqual([11, 11, 11]);

    rerender(
      <AnnotationNoteDialog
        {...props}
        initialNote="Quiet here."
        open={false}
      />,
    );
    rerender(
      <AnnotationNoteDialog {...props} initialNote="Quiet here." open />,
    );
    expect(caret()).toEqual([11, 11, 11]);

    rerender(
      <AnnotationNoteDialog
        {...props}
        initialNote="Quiet here."
        open={false}
      />,
    );
    rerender(<AnnotationNoteDialog {...props} initialNote="Loud." open />);
    expect(caret()).toEqual([5, 5, 5]);
  });

  // The hint is for the eye; the button keeps its plain name. The keys are
  // icons of one weight, so the two read as one hint.
  it.each([
    ["MacIntel", "", ["lucide-command", "lucide-corner-down-left"]],
    ["Win32", "Ctrl", ["lucide-corner-down-left"]],
  ])("shows the save shortcut on %s", (platform, text, icons) => {
    vi.spyOn(navigator, "platform", "get").mockReturnValue(platform);
    renderDialog();

    const save = screen.getByRole("button", { name: "Save" });
    const hint = save.querySelector("kbd");
    expect(hint).toHaveTextContent(new RegExp(`^${text}$`));
    expect(
      [...hint!.querySelectorAll("svg")].map((svg) =>
        [...svg.classList].find((c) => c.startsWith("lucide-")),
      ),
    ).toEqual(icons);
    expect(save).toHaveAttribute(
      "aria-keyshortcuts",
      platform === "MacIntel" ? "Meta+Enter" : "Control+Enter",
    );
  });

  // What's typed while a save runs would be gone once it closes the dialog.
  it("holds the note still while it saves", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderDialog(vi.fn(() => new Promise<void>(() => {})));
    const field = screen.getByLabelText("Note");
    await user.type(field, "Quiet here.");

    await user.keyboard("{Meta>}{Enter}{/Meta}");

    expect(field).toHaveAttribute("readonly");
  });

  // Another change to the Annotation, such as its color, can be saving as
  // the dialog opens, and the note is still the reader's to write.
  it("lets the note be written while something else saves", () => {
    render(
      <AnnotationNoteDialog
        description="The sea was calm."
        initialNote="Quiet here."
        isPending
        onOpenChange={vi.fn()}
        onSave={vi.fn()}
        open
        title="Highlight Note"
      />,
    );
    expect(screen.getByLabelText("Note")).not.toHaveAttribute("readonly");
  });

  it("keeps Enter alone for a new line", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const onSave = renderDialog();
    await user.type(screen.getByLabelText("Note"), "One{Enter}Two");

    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Note")).toHaveValue("One\nTwo");
  });

  it("saves nothing on Command+Enter without a change", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const onSave = renderDialog();
    await user.click(screen.getByLabelText("Note"));

    await user.keyboard("{Meta>}{Enter}{/Meta}");

    expect(onSave).not.toHaveBeenCalled();
  });
});
