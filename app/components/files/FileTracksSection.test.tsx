import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { TooltipProvider } from "@/components/ui/tooltip";
import type { File, FileTrack } from "@/types";

import FileTracksSection from "./FileTracksSection";

const track = (
  id: number,
  sortOrder: number,
  relativePath: string,
  durationSeconds: number,
  title?: string,
): FileTrack => ({
  id,
  file_id: 1,
  sort_order: sortOrder,
  relative_path: relativePath,
  filesize_bytes: 1000,
  duration_seconds: durationSeconds,
  title,
});

const fileWith = (tracks: FileTrack[], fileType = "mp3") =>
  ({ id: 1, file_type: fileType, tracks }) as unknown as File;

const renderSection = (file: File) =>
  render(
    <TooltipProvider>
      <FileTracksSection file={file} />
    </TooltipProvider>,
  );

describe("FileTracksSection", () => {
  it("lists the Tracks in play order with their names and lengths", () => {
    renderSection(
      fileWith([
        track(3, 2, "02 - The Vanishing Glass.mp3", 1234),
        track(2, 1, "01 - The Boy Who Lived.mp3", 65, "The Boy Who Lived"),
      ]),
    );

    expect(
      screen.getByRole("heading", { name: "2 Tracks" }),
    ).toBeInTheDocument();
    const [first, second] = screen.getAllByRole("listitem");
    expect(first).toHaveTextContent("1");
    expect(
      within(first).getByText("01 - The Boy Who Lived.mp3"),
    ).toBeInTheDocument();
    expect(within(first).getByText("The Boy Who Lived")).toBeInTheDocument();
    expect(within(first).getByText("1:05")).toBeInTheDocument();
    expect(
      within(second).getByText("02 - The Vanishing Glass.mp3"),
    ).toBeInTheDocument();
    expect(within(second).getByText("20:34")).toBeInTheDocument();
  });

  it("names a Track in a disc folder with its disc folder, so the order reads right", () => {
    renderSection(
      fileWith([
        track(1, 1, "CD1/01 Departure.mp3", 10),
        track(2, 2, "CD2/01 Night Market.mp3", 10),
      ]),
    );

    const [first, second] = screen.getAllByRole("listitem");
    expect(within(first).getByText("CD1/01 Departure.mp3")).toBeInTheDocument();
    expect(
      within(second).getByText("CD2/01 Night Market.mp3"),
    ).toBeInTheDocument();
  });

  it("shows nothing for a File of one Track", () => {
    const { container } = renderSection(
      fileWith([track(1, 1, "book.m4b", 3600)], "m4b"),
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("shows nothing for a File with no Tracks", () => {
    const { container } = renderSection(fileWith([], "epub"));
    expect(container).toBeEmptyDOMElement();
  });
});
