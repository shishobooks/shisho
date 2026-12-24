import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { ConfirmDialog } from "./confirm-dialog";

const renderPending = (keepOpenWhilePending: boolean) => {
  const onOpenChange = vi.fn();
  render(
    <ConfirmDialog
      description="Each Track becomes its own File."
      isPending
      keepOpenWhilePending={keepOpenWhilePending}
      onConfirm={vi.fn()}
      onOpenChange={onOpenChange}
      open
      title="Split File"
    />,
  );
  return onOpenChange;
};

describe("ConfirmDialog while pending", () => {
  it("can still be closed", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const onOpenChange = renderPending(false);

    await user.keyboard("{Escape}");
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("stays open with keepOpenWhilePending, so a failure has it to show in", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const onOpenChange = renderPending(true);

    expect(screen.getByRole("button", { name: "Close" })).toBeDisabled();
    await user.keyboard("{Escape}");
    expect(onOpenChange).not.toHaveBeenCalled();
  });
});
