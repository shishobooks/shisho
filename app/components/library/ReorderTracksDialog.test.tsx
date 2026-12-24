import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ShishoAPIError } from "@/libraries/api";
import { FileRoleMain, FileTypeMP3, type File, type FileTrack } from "@/types";

import { ReorderTracksDialog } from "./ReorderTracksDialog";

const mutateAsync = vi.fn();
let isPending = false;

vi.mock("@/hooks/queries/books", () => ({
  useReorderTracks: () => ({ mutateAsync, isPending }),
}));

const toastSuccess = vi.fn();
vi.mock("sonner", () => ({
  toast: {
    success: (...args: unknown[]) => toastSuccess(...args),
    error: vi.fn(),
  },
}));

const track = (id: number, name: string, sortOrder: number) =>
  ({
    id,
    file_id: 5,
    sort_order: sortOrder,
    relative_path: name,
    duration_seconds: 60 * id,
    title: null,
  }) as unknown as FileTrack;

const makeFile = (tracks: FileTrack[]) =>
  ({
    id: 5,
    file_type: FileTypeMP3,
    file_role: FileRoleMain,
    tracks,
  }) as unknown as File;

const fourTracks = [
  track(1, "01.mp3", 1),
  track(2, "02.mp3", 2),
  track(3, "03.mp3", 3),
  track(4, "04.mp3", 4),
];

const createUser = () =>
  userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

const listed = () =>
  within(screen.getByRole("dialog"))
    .getAllByRole("button", { name: /^Drag / })
    .map((b) => b.getAttribute("aria-label")?.replace("Drag ", ""));

// What screen readers hear about a drag.
const live = () =>
  [...document.querySelectorAll("[aria-live]")]
    .map((e) => e.textContent)
    .join(" ");

describe("ReorderTracksDialog", () => {
  beforeEach(() => {
    mutateAsync.mockReset();
    mutateAsync.mockResolvedValue(undefined);
    toastSuccess.mockReset();
    isPending = false;
  });

  it("lists the Tracks in play order, whatever order the File has them in", () => {
    render(
      <ReorderTracksDialog
        file={makeFile([
          fourTracks[2],
          fourTracks[0],
          fourTracks[3],
          fourTracks[1],
        ])}
        onOpenChange={vi.fn()}
        open
      />,
    );

    expect(listed()).toEqual(["01.mp3", "02.mp3", "03.mp3", "04.mp3"]);
    expect(screen.getByRole("button", { name: "Save order" })).toBeDisabled();
  });

  it("saves the order set with the buttons", async () => {
    const user = createUser();
    const onOpenChange = vi.fn();
    render(
      <ReorderTracksDialog
        file={makeFile(fourTracks)}
        onOpenChange={onOpenChange}
        open
      />,
    );

    // The second Track to the end, from the keyboard: focus stays on the
    // button that moved it, so Enter can be pressed again.
    screen.getByRole("button", { name: "Move 02.mp3 down" }).focus();
    await user.keyboard("{Enter}");
    expect(
      screen.getByRole("button", { name: "Move 02.mp3 down" }),
    ).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(listed()).toEqual(["01.mp3", "03.mp3", "04.mp3", "02.mp3"]);
    // At the end Move down is off, so focus goes to Move up.
    expect(
      screen.getByRole("button", { name: "Move 02.mp3 down" }),
    ).toBeDisabled();
    expect(
      screen.getByRole("button", { name: "Move 02.mp3 up" }),
    ).toHaveFocus();
    await user.click(screen.getByRole("button", { name: "Save order" }));

    expect(mutateAsync).toHaveBeenCalledWith({
      fileId: 5,
      payload: { listed_track_ids: [1, 2, 3, 4], track_ids: [1, 3, 4, 2] },
    });
    await vi.waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    expect(toastSuccess).toHaveBeenCalledWith("Reordered 4 tracks");
  });

  it("holds the order still while it's being saved", () => {
    isPending = true;
    render(
      <ReorderTracksDialog
        file={makeFile(fourTracks)}
        onOpenChange={vi.fn()}
        open
      />,
    );

    const dialog = within(screen.getByRole("dialog"));
    for (const name of [/^Drag /, /^Move .* up$/, /^Move .* down$/]) {
      for (const button of dialog.getAllByRole("button", { name })) {
        expect(button).toBeDisabled();
      }
    }
    // A save that fails keeps the dialog, so it can't be closed meanwhile.
    expect(dialog.getByRole("button", { name: "Close" })).toBeDisabled();
  });

  it("names the Track to screen readers, and numbers the rows as they'd drop, while it's dragged", async () => {
    const user = createUser();
    render(
      <ReorderTracksDialog
        file={makeFile(fourTracks)}
        onOpenChange={vi.fn()}
        open
      />,
    );

    screen.getByRole("button", { name: "Drag 02.mp3" }).focus();
    await user.keyboard(" ");

    // jsdom lays nothing out, so the drag is over the first row at once.
    await vi.waitFor(() =>
      expect(live()).toMatch(/02\.mp3 .*position \d of 4/),
    );
    expect(live()).not.toMatch(/draggable item/i);
    // Each row's number shows where it would go, before the drop.
    const rowText = (name: string) =>
      screen.getByRole("button", { name: `Drag ${name}` }).parentElement
        ?.textContent;
    expect(rowText("02.mp3")).toMatch(/^102\.mp3/);
    expect(rowText("01.mp3")).toMatch(/^201\.mp3/);
    await user.keyboard("{Escape}");
  });

  it("numbers the rows from the order they're in now when it changes mid-drag", async () => {
    const user = createUser();
    render(
      <ReorderTracksDialog
        file={makeFile(fourTracks)}
        onOpenChange={vi.fn()}
        open
      />,
    );

    screen.getByRole("button", { name: "Drag 02.mp3" }).focus();
    await user.keyboard(" ");
    await vi.waitFor(() => expect(live()).toMatch(/02\.mp3/));
    // The drag is over the first row, so 02 would go first, and then 04
    // moves up past 03.
    await user.click(screen.getByRole("button", { name: "Move 04.mp3 up" }));

    const rowText = (name: string) =>
      screen.getByRole("button", { name: `Drag ${name}` }).parentElement
        ?.textContent;
    expect(rowText("04.mp3")).toMatch(/^304\.mp3/);
    expect(rowText("03.mp3")).toMatch(/^403\.mp3/);
  });

  it("cancels the drag on Escape rather than closing, and closes on the next one", async () => {
    const user = createUser();
    const onOpenChange = vi.fn();
    render(
      <ReorderTracksDialog
        file={makeFile(fourTracks)}
        onOpenChange={onOpenChange}
        open
      />,
    );

    screen.getByRole("button", { name: "Drag 02.mp3" }).focus();
    await user.keyboard(" ");
    await vi.waitFor(() => expect(live()).toMatch(/02\.mp3/));
    await user.keyboard("{Escape}");

    await vi.waitFor(() => expect(live()).toMatch(/canceled/));
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(listed()).toEqual(["01.mp3", "02.mp3", "03.mp3", "04.mp3"]);
    await user.keyboard("{Escape}");
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("closes when the File can't be reordered any more", () => {
    const onOpenChange = vi.fn();
    const { rerender } = render(
      <ReorderTracksDialog
        file={makeFile(fourTracks)}
        onOpenChange={onOpenChange}
        open
      />,
    );
    expect(onOpenChange).not.toHaveBeenCalled();

    // A Split elsewhere leaves it one Track.
    rerender(
      <ReorderTracksDialog
        file={makeFile([fourTracks[0]])}
        onOpenChange={onOpenChange}
        open
      />,
    );
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("starts over from the File's Tracks after a save refused as stale", async () => {
    const user = createUser();
    mutateAsync.mockRejectedValue(
      new ShishoAPIError("The File's Tracks changed.", "conflict", 409),
    );
    const onOpenChange = vi.fn();
    const { rerender } = render(
      <ReorderTracksDialog
        file={makeFile(fourTracks)}
        onOpenChange={onOpenChange}
        open
      />,
    );

    await user.click(screen.getByRole("button", { name: "Move 04.mp3 up" }));
    await user.click(screen.getByRole("button", { name: "Save order" }));
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(listed()).toEqual(["01.mp3", "02.mp3", "04.mp3", "03.mp3"]);

    // The Book reloads with a Track another change added.
    rerender(
      <ReorderTracksDialog
        file={makeFile([...fourTracks, track(9, "05.mp3", 5)])}
        onOpenChange={onOpenChange}
        open
      />,
    );

    expect(listed()).toEqual([
      "01.mp3",
      "02.mp3",
      "03.mp3",
      "04.mp3",
      "05.mp3",
    ]);
    expect(screen.getByRole("button", { name: "Save order" })).toBeDisabled();
  });

  it("keeps the order set when the Book reloads with the same Tracks", async () => {
    const user = createUser();
    const file = makeFile(fourTracks);
    const { rerender } = render(
      <ReorderTracksDialog file={file} onOpenChange={vi.fn()} open />,
    );

    await user.click(screen.getByRole("button", { name: "Move 04.mp3 up" }));
    rerender(
      <ReorderTracksDialog file={{ ...file }} onOpenChange={vi.fn()} open />,
    );

    expect(listed()).toEqual(["01.mp3", "02.mp3", "04.mp3", "03.mp3"]);
  });

  it("keeps the order set when the Tracks change before it's saved", async () => {
    const user = createUser();
    const { rerender } = render(
      <ReorderTracksDialog
        file={makeFile(fourTracks)}
        onOpenChange={vi.fn()}
        open
      />,
    );

    await user.click(screen.getByRole("button", { name: "Move 04.mp3 up" }));
    // A Scan adds a Track. The save still names the order loaded, so the
    // server refuses it rather than the list dropping the user's work.
    rerender(
      <ReorderTracksDialog
        file={makeFile([...fourTracks, track(9, "05.mp3", 5)])}
        onOpenChange={vi.fn()}
        open
      />,
    );
    expect(listed()).toEqual(["01.mp3", "02.mp3", "04.mp3", "03.mp3"]);

    await user.click(screen.getByRole("button", { name: "Save order" }));
    expect(mutateAsync).toHaveBeenCalledWith({
      fileId: 5,
      payload: { listed_track_ids: [1, 2, 3, 4], track_ids: [1, 2, 4, 3] },
    });
  });

  it("starts over at once when the Tracks that made the save stale are already loaded", async () => {
    const user = createUser();
    mutateAsync.mockRejectedValue(
      new ShishoAPIError("The File's Tracks changed.", "conflict", 409),
    );
    const { rerender } = render(
      <ReorderTracksDialog
        file={makeFile(fourTracks)}
        onOpenChange={vi.fn()}
        open
      />,
    );

    await user.click(screen.getByRole("button", { name: "Move 04.mp3 up" }));
    // A Scan adds a Track, and the Book reloads before the user saves; the
    // reload after the refusal finds nothing new.
    rerender(
      <ReorderTracksDialog
        file={makeFile([...fourTracks, track(9, "05.mp3", 5)])}
        onOpenChange={vi.fn()}
        open
      />,
    );
    await user.click(screen.getByRole("button", { name: "Save order" }));

    await vi.waitFor(() =>
      expect(listed()).toEqual([
        "01.mp3",
        "02.mp3",
        "03.mp3",
        "04.mp3",
        "05.mp3",
      ]),
    );
    expect(screen.getByRole("button", { name: "Save order" })).toBeDisabled();
  });
});
