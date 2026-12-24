import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useRef, useState } from "react";
import { describe, expect, it, vi } from "vitest";

import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "./dialog";

describe("DialogContent open focus", () => {
  it("focuses the dialog itself rather than the header's close button", async () => {
    render(
      <Dialog open>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Share</DialogTitle>
            <DialogDescription>Share this book</DialogDescription>
          </DialogHeader>
          <DialogBody>
            <input aria-label="Label" />
          </DialogBody>
        </DialogContent>
      </Dialog>,
    );

    const dialog = await screen.findByRole("dialog");
    await waitFor(() => expect(dialog).toHaveFocus());
    expect(screen.getByRole("button", { name: "Close" })).not.toHaveFocus();
  });

  it("keeps focusing the first field of a dialog that has no header close button", async () => {
    render(
      <Dialog open>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle className="sr-only">Search</DialogTitle>
          <input aria-label="Search" />
        </DialogContent>
      </Dialog>,
    );

    const input = await screen.findByRole("textbox", { name: "Search" });
    await waitFor(() => expect(input).toHaveFocus());
  });

  it("leaves focus alone when the caller prevents the default", async () => {
    render(
      <Dialog open>
        <DialogContent onOpenAutoFocus={(event) => event.preventDefault()}>
          <DialogHeader>
            <DialogTitle>Custom</DialogTitle>
            <DialogDescription>Custom focus</DialogDescription>
          </DialogHeader>
        </DialogContent>
      </Dialog>,
    );

    const dialog = await screen.findByRole("dialog");
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(dialog).not.toHaveFocus();
    expect(screen.getByRole("button", { name: "Close" })).not.toHaveFocus();
  });
});

describe("DialogContent closeDisabled", () => {
  it("keeps the dialog open: the X is disabled, and Escape does nothing", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const onOpenChange = vi.fn();
    render(
      <Dialog onOpenChange={onOpenChange} open>
        <DialogContent closeDisabled>
          <DialogHeader>
            <DialogTitle>Saving</DialogTitle>
            <DialogDescription>Saving the order</DialogDescription>
          </DialogHeader>
        </DialogContent>
      </Dialog>,
    );

    expect(screen.getByRole("button", { name: "Close" })).toBeDisabled();
    await user.keyboard("{Escape}");
    expect(onOpenChange).not.toHaveBeenCalled();
  });
});

describe("DialogContent returnFocusRef", () => {
  const Opener = () => {
    const [open, setOpen] = useState(false);
    const menuButton = useRef<HTMLButtonElement>(null);
    return (
      <>
        <button ref={menuButton} type="button">
          Actions
        </button>
        {/* Opened as a menu item would, with focus somewhere else. */}
        <button onClick={() => setOpen(true)} type="button">
          Open
        </button>
        <Dialog onOpenChange={setOpen} open={open}>
          <DialogContent returnFocusRef={menuButton}>
            <DialogHeader>
              <DialogTitle>Reorder</DialogTitle>
              <DialogDescription>Reorder the Tracks</DialogDescription>
            </DialogHeader>
          </DialogContent>
        </Dialog>
      </>
    );
  };

  it("gives focus to the given element on closing", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(<Opener />);

    await user.click(screen.getByRole("button", { name: "Open" }));
    await screen.findByRole("dialog");
    await user.keyboard("{Escape}");

    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Actions" })).toHaveFocus(),
    );
  });
});
