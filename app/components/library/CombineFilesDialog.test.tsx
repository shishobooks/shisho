import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  FileRoleMain,
  FileTypeEPUB,
  FileTypeM4B,
  type Book,
  type File,
} from "@/types";

import { CombineFilesDialog } from "./CombineFilesDialog";

const mutateAsync = vi.fn();
let isPending = false;

vi.mock("@/hooks/queries/books", () => ({
  useCombineFiles: () => ({ mutateAsync, isPending }),
}));

const makeFile = (id: number, name: string, file_type = FileTypeM4B) =>
  ({
    id,
    display_name: name,
    filepath: `/library/Book/${name}.m4b`,
    file_type,
    file_role: FileRoleMain,
    tracks: [{ id: id * 10 }],
  }) as unknown as File;

const book = {
  id: 7,
  title: "Book",
  files: [
    makeFile(1, "Part One"),
    makeFile(2, "Part Two"),
    makeFile(3, "Part Three"),
    makeFile(4, "The Ebook", FileTypeEPUB),
  ],
} as unknown as Book;

const createUser = () =>
  userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

describe("CombineFilesDialog", () => {
  beforeEach(() => {
    mutateAsync.mockReset();
    mutateAsync.mockResolvedValue(undefined);
    isPending = false;
  });

  // As Reorder Tracks lists Tracks: its place, then its length.
  it("numbers the Files and gives their lengths", () => {
    const timed = (id: number, name: string, seconds: number) =>
      ({
        ...makeFile(id, name),
        audiobook_duration_seconds: seconds,
      }) as unknown as File;
    render(
      <CombineFilesDialog
        book={{
          ...book,
          files: [timed(1, "Part One", 65), timed(2, "Part Two", 3600)],
        }}
        onOpenChange={vi.fn()}
        open
      />,
    );

    const row = (name: string) =>
      screen.getByRole("button", { name: `Drag ${name}` }).parentElement
        ?.textContent;
    expect(row("Part One")).toMatch(/1Part One.*1:05/);
    expect(row("Part Two")).toMatch(/2Part Two.*1:00:00/);
  });

  it("holds still and stays open while it combines", () => {
    isPending = true;
    render(<CombineFilesDialog book={book} onOpenChange={vi.fn()} open />);

    expect(
      screen.getByRole("button", { name: "Move Part One down" }),
    ).toBeDisabled();
    expect(screen.getByRole("button", { name: "Close" })).toBeDisabled();
  });

  it("lists only the audiobook Files", () => {
    render(<CombineFilesDialog book={book} onOpenChange={vi.fn()} open />);

    expect(
      screen.getByRole("checkbox", { name: "Include Part One" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("checkbox", { name: "Include The Ebook" }),
    ).not.toBeInTheDocument();
  });

  it("tells Files apart by their first Track's disc folder", () => {
    const disc = (id: number, folder: string) =>
      ({
        ...makeFile(id, "Same Title"),
        filepath: `/library/Book/${folder}/01.mp3`,
        tracks: [{ id: id * 10, relative_path: `${folder}/01.mp3` }],
      }) as unknown as File;
    render(
      <CombineFilesDialog
        book={{ ...book, files: [disc(1, "CD1"), disc(2, "CD2")] }}
        onOpenChange={vi.fn()}
        open
      />,
    );

    expect(screen.getByText("CD1/01.mp3")).toBeInTheDocument();
    expect(screen.getByText("CD2/01.mp3")).toBeInTheDocument();
  });

  it("combines the included Files in the order set", async () => {
    const user = createUser();
    const onOpenChange = vi.fn();
    render(<CombineFilesDialog book={book} onOpenChange={onOpenChange} open />);

    await user.click(
      screen.getByRole("button", { name: "Move Part Three up" }),
    );
    await user.click(
      screen.getByRole("checkbox", { name: "Include Part One" }),
    );
    await user.click(screen.getByRole("button", { name: "Combine 2 files" }));

    expect(mutateAsync).toHaveBeenCalledWith({
      bookId: 7,
      payload: { file_ids: [3, 2] },
    });
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("needs two Files to combine", async () => {
    const user = createUser();
    render(<CombineFilesDialog book={book} onOpenChange={vi.fn()} open />);

    await user.click(
      screen.getByRole("checkbox", { name: "Include Part One" }),
    );
    await user.click(
      screen.getByRole("checkbox", { name: "Include Part Two" }),
    );

    expect(
      screen.getByRole("button", { name: "Combine 1 file" }),
    ).toBeDisabled();
  });
});
