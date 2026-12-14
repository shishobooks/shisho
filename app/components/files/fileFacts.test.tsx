import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import FactsLine from "@/components/common/FactsLine";
import {
  FileRoleMain,
  FileTypeCBZ,
  FileTypeEPUB,
  FileTypePDF,
  ReadingDirectionLTR,
  ReadingDirectionRTL,
  type File,
} from "@/types";

import {
  fileDiskRows,
  fileEditionRows,
  fileHeaderFacts,
  fileTrackCount,
} from "./fileFacts";

const file = (overrides: Partial<File>): File => ({
  id: 1,
  book_id: 1,
  library_id: 1,
  filepath: "/library/book.cbz",
  display_name: "book.cbz",
  file_type: FileTypeCBZ,
  file_role: FileRoleMain,
  filesize_bytes: 1000,
  created_at: "2024-01-01",
  updated_at: "2024-01-01",
  is_preferred_cover: false,
  grouping: "automatic",
  reachable_file_types: [],
  ...overrides,
});

const directionRow = (f: File) =>
  fileEditionRows(f).find((row) => row.label === "Reading Direction")?.value;

describe("fileEditionRows", () => {
  it("names a Page-based File that runs right to left", () => {
    expect(directionRow(file({ reading_direction: ReadingDirectionRTL }))).toBe(
      "Right to left",
    );
    expect(
      directionRow(
        file({
          file_type: FileTypePDF,
          reading_direction: ReadingDirectionRTL,
        }),
      ),
    ).toBe("Right to left");
  });

  it("leaves out left to right, the way nearly every book runs", () => {
    expect(directionRow(file({}))).toBeUndefined();
    expect(
      directionRow(file({ reading_direction: ReadingDirectionLTR })),
    ).toBeUndefined();
  });

  it("leaves it out for a File that isn't Page-based", () => {
    expect(
      directionRow(
        file({
          file_type: FileTypeEPUB,
          reading_direction: ReadingDirectionRTL,
        }),
      ),
    ).toBeUndefined();
  });
});

describe("word count", () => {
  const epub = file({
    file_type: FileTypeEPUB,
    filepath: "/library/book.epub",
    word_count: 95312,
  });

  it("is a rounded fact under the name, only exact for a screen reader", () => {
    render(<FactsLine facts={fileHeaderFacts(epub)} />);
    expect(screen.getByText("95K words")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
    expect(screen.getByText("95,312 words")).toHaveClass("sr-only");
  });

  it("has a row with the format's facts", () => {
    const row = fileDiskRows(epub).find((r) => r.label === "Words");
    render(<>{row?.value}</>);
    expect(screen.getByText("95K words")).toBeInTheDocument();
    expect(screen.getByText("95,312 words")).toHaveClass("sr-only");
  });

  it("is left out until the words are counted", () => {
    const uncounted = file({ file_type: FileTypeEPUB });
    render(<FactsLine facts={fileHeaderFacts(uncounted)} />);
    expect(screen.queryByText(/words?$/)).toBeNull();
    expect(
      fileDiskRows(uncounted).find((row) => row.label === "Words"),
    ).toBeUndefined();
  });
});

describe("Tracks", () => {
  const track = (id: number) => ({
    id,
    file_id: 1,
    sort_order: id,
    relative_path: `${id}.mp3`,
    filesize_bytes: 500,
    duration_seconds: 600,
  });
  const mp3 = (count: number) =>
    file({
      file_type: "mp3",
      filepath: "/library/1.mp3",
      filesize_bytes: 500 * count,
      audiobook_duration_seconds: 600 * count,
      tracks: Array.from({ length: count }, (_, i) => track(i + 1)),
    });

  it("counts a File's Tracks under its name, with its total length and size", () => {
    const { container } = render(
      <FactsLine facts={fileHeaderFacts(mp3(12))} />,
    );
    expect(container).toHaveTextContent("12 Tracks · 2h 0m · 5.86 KB");
    expect(
      fileDiskRows(mp3(12)).find((row) => row.label === "Tracks")?.value,
    ).toBe("12 Tracks");
  });

  it("says nothing of the Tracks of a single-file audiobook", () => {
    expect(fileTrackCount(mp3(1))).toBeNull();
    expect(fileTrackCount(file({}))).toBeNull();
    expect(
      fileDiskRows(mp3(1)).find((row) => row.label === "Tracks"),
    ).toBeUndefined();
  });

  const diskValue = (f: File, label: string) => {
    const row = fileDiskRows(f).find((r) => r.label === label);
    return row ? render(<>{row.value}</>).container.textContent : undefined;
  };

  it("shows the Book folder for a File of Tracks, not its first Track's file", () => {
    const discs = file({
      file_type: "mp3",
      filepath: "/library/Lantern Road/CD1/01 Departure.mp3",
      tracks: [
        { ...track(1), relative_path: "CD1/01 Departure.mp3" },
        { ...track(2), relative_path: "CD2/01 Night Market.mp3" },
      ],
    });
    expect(diskValue(discs, "File")).toBeUndefined();
    expect(diskValue(discs, "Folder")).toBe("/library/Lantern Road");
  });

  it("shows a single-file audiobook's file and folder", () => {
    const single = file({
      file_type: "m4b",
      filepath: "/library/Tidewater/CD1/Tidewater.m4b",
      tracks: [{ ...track(1), relative_path: "CD1/Tidewater.m4b" }],
    });
    expect(diskValue(single, "File")).toBe("Tidewater.m4b");
    expect(diskValue(single, "Folder")).toBe("/library/Tidewater/CD1");
  });

  it("says whether an MP3 audiobook is abridged, as an M4B does", () => {
    expect(
      fileEditionRows(mp3(1)).find((row) => row.label === "Abridged")?.value,
    ).toBe("Unknown");
  });
});

describe("FactsLine", () => {
  it("separates the facts with a dot", () => {
    const { container } = render(<FactsLine facts={["350 pages", "1 MB"]} />);
    expect(container).toHaveTextContent("350 pages · 1 MB");
  });
});
