import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  FileRoleMain,
  FileTypeEPUB,
  FileTypeM4B,
  FileTypeMP3,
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

  it("shows a length of 0:00, and none for a File without one", () => {
    render(
      <CombineFilesDialog
        book={{
          ...book,
          files: [
            { ...makeFile(1, "Part One"), audiobook_duration_seconds: 0 },
            makeFile(2, "Part Two"),
          ] as File[],
        }}
        onOpenChange={vi.fn()}
        open
      />,
    );

    const row = (name: string) =>
      screen.getByRole("button", { name: `Drag ${name}` }).parentElement
        ?.textContent;
    expect(row("Part One")).toMatch(/0:00/);
    expect(row("Part Two")).not.toMatch(/\d:\d\d/);
  });

  it("numbers only the Files it will combine", async () => {
    const user = createUser();
    render(<CombineFilesDialog book={book} onOpenChange={vi.fn()} open />);
    const row = (name: string) =>
      screen.getByRole("button", { name: `Drag ${name}` }).parentElement
        ?.textContent;

    await user.click(
      screen.getByRole("checkbox", { name: "Include Part One" }),
    );

    expect(row("Part One")).toMatch(/^Part One/);
    expect(row("Part Three")).toMatch(/^1Part Three/);
    expect(row("Part Two")).toMatch(/^2Part Two/);
  });

  it("tells screen readers a dragged File's place among those it will combine", async () => {
    const user = createUser();
    render(<CombineFilesDialog book={book} onOpenChange={vi.fn()} open />);
    const live = () =>
      [...document.querySelectorAll("[aria-live]")]
        .map((e) => e.textContent)
        .join(" ");

    await user.click(
      screen.getByRole("checkbox", { name: "Include Part One" }),
    );
    screen.getByRole("button", { name: "Drag Part Two" }).focus();
    await user.keyboard(" ");
    await vi.waitFor(() =>
      expect(live()).toMatch(/Part Two .*position \d of 2 to combine/),
    );
    await user.keyboard("{Escape}");

    screen.getByRole("button", { name: "Drag Part One" }).focus();
    await user.keyboard(" ");
    await vi.waitFor(() =>
      expect(live()).toMatch(/Part One .*left out of the Combine/),
    );
    await user.keyboard("{Escape}");
  });

  it("holds still and stays open while it combines", () => {
    isPending = true;
    render(
      <CombineFilesDialog
        book={{
          ...book,
          files: [
            ...book.files!,
            makeFile(5, "Track 1", FileTypeMP3),
            makeFile(6, "Track 2", FileTypeMP3),
          ],
        }}
        onOpenChange={vi.fn()}
        open
      />,
    );

    expect(
      screen.getByRole("button", { name: "Move Part One down" }),
    ).toBeDisabled();
    expect(
      screen.getByRole("checkbox", { name: "Include Part One" }),
    ).toBeDisabled();
    expect(screen.getByRole("button", { name: "MP3" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Close" })).toBeDisabled();
  });

  it("names each File by its file too when they share a title", () => {
    render(
      <CombineFilesDialog
        book={{
          ...book,
          files: [1, 2].map((id) => ({
            ...makeFile(id, "Book"),
            filepath: `/library/Book/Part ${id}.m4b`,
          })),
        }}
        onOpenChange={vi.fn()}
        open
      />,
    );

    for (const file of ["Part 1.m4b", "Part 2.m4b"]) {
      expect(
        screen.getByRole("checkbox", { name: `Include Book (${file})` }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: `Drag Book (${file})` }),
      ).toBeInTheDocument();
    }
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
