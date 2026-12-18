import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import { mockCoverDimensions } from "@/testing/coverDimensions";
import type { Book, File } from "@/types";

import BookFilesList from "./BookFilesList";

// Covers carry the server's render key from useAuth.
vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

mockCoverDimensions();

const makeFile = (id: number, overrides: Partial<File> = {}): File => ({
  id,
  created_at: "2024-01-01T00:00:00Z",
  updated_at: "2024-01-01T00:00:00Z",
  library_id: 1,
  book_id: 1,
  filepath: `/library/Tidewater/Part ${id}.m4b`,
  display_name: "Tidewater",
  file_type: "m4b",
  file_role: "main",
  filesize_bytes: 1000,
  is_preferred_cover: false,
  grouping: "split",
  reachable_file_types: [],
  ...overrides,
});

const renderList = (files: File[]) =>
  render(
    <MemoryRouter>
      <BookFilesList book={{ id: 1, files } as Book} file={files[0]} />
    </MemoryRouter>,
  );

describe("BookFilesList", () => {
  it("shows the names on disk of Files of one type that share a title", () => {
    renderList([makeFile(1), makeFile(2)]);
    expect(screen.getByText("Part 1.m4b")).toBeInTheDocument();
    expect(screen.getByText("Part 2.m4b")).toBeInTheDocument();
  });

  it("shows no name on disk for a title no other File of its type has", () => {
    renderList([
      makeFile(1),
      makeFile(2, { display_name: "Ebb", filepath: "/library/Ebb.m4b" }),
    ]);
    expect(screen.queryByText("Part 1.m4b")).toBeNull();
    expect(screen.queryByText("Ebb.m4b")).toBeNull();
  });
});
