import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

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

describe("AnnotationNoteDialog", () => {
  it.each([
    ["Command", "{Meta>}{Enter}{/Meta}"],
    ["Control", "{Control>}{Enter}{/Control}"],
  ])("saves on %s+Enter", async (_, keys) => {
    const user = userEvent.setup();
    const onSave = renderDialog();
    await user.type(screen.getByLabelText("Note"), "Quiet here.");

    await user.keyboard(keys);

    expect(onSave).toHaveBeenCalledWith("Quiet here.");
  });

  it("keeps Enter alone for a new line", async () => {
    const user = userEvent.setup();
    const onSave = renderDialog();
    await user.type(screen.getByLabelText("Note"), "One{Enter}Two");

    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Note")).toHaveValue("One\nTwo");
  });

  it("saves nothing on Command+Enter without a change", async () => {
    const user = userEvent.setup();
    const onSave = renderDialog();
    await user.click(screen.getByLabelText("Note"));

    await user.keyboard("{Meta>}{Enter}{/Meta}");

    expect(onSave).not.toHaveBeenCalled();
  });
});
