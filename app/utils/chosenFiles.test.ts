import { describe, expect, it } from "vitest";

import type { UploadResponse } from "@/types";
import { pairWithUpload, type ChosenFile } from "@/utils/chosenFiles";

const uploadOf = (
  files: {
    id: number;
    name: string;
    folder?: string;
    size: number;
    status?: string;
    modified_at?: string;
  }[],
): UploadResponse =>
  ({
    id: 1,
    files: files.map((f) => ({
      id: f.id,
      name: f.name,
      folder: f.folder ?? "",
      size: f.size,
      status: f.status ?? "waiting",
      modified_at: f.modified_at ?? null,
    })),
  }) as unknown as UploadResponse;

const chosen = (
  name: string,
  size: number,
  folder = "",
  lastModified?: number,
): ChosenFile => ({
  file: new File([new Uint8Array(size)], name, { lastModified }),
  folder,
});

describe("pairWithUpload", () => {
  it("pairs by name, folder, and size, then by name and size alone", () => {
    const upload = uploadOf([
      { id: 1, name: "a.epub", folder: "One", size: 3 },
      { id: 2, name: "a.epub", folder: "Two", size: 3 },
      { id: 3, name: "b.cbz", folder: "Two", size: 5 },
    ]);
    const { paired, unpaired } = pairWithUpload(
      upload,
      [chosen("a.epub", 3, "Two"), chosen("b.cbz", 5), chosen("c.pdf", 1)],
      () => false,
    );
    expect(paired.map((p) => p.uploadFileId)).toEqual([2, 3]);
    expect(unpaired.map((c) => c.file.name)).toEqual(["c.pdf"]);
  });

  it("leaves files that arrived, that this tab holds, or that changed size", () => {
    const upload = uploadOf([
      { id: 1, name: "a.epub", size: 3, status: "arrived" },
      { id: 2, name: "b.epub", size: 3 },
      { id: 3, name: "c.epub", size: 3 },
    ]);
    const { paired, unpaired } = pairWithUpload(
      upload,
      [chosen("a.epub", 3), chosen("b.epub", 3), chosen("c.epub", 4)],
      (id) => id === 2,
    );
    expect(paired).toEqual([]);
    expect(unpaired).toHaveLength(3);
  });

  it("pairs folders as Shisho stores them", () => {
    const upload = uploadOf([
      { id: 1, name: "a.epub", folder: "Shelf/Inner", size: 3 },
    ]);
    const { paired } = pairWithUpload(
      upload,
      [chosen("a.epub", 3, " Shelf/./Inner /")],
      () => false,
    );
    expect(paired.map((p) => p.uploadFileId)).toEqual([1]);
  });

  it("pairs each file of the Upload once", () => {
    const upload = uploadOf([{ id: 1, name: "a.epub", size: 3 }]);
    const { paired, unpaired } = pairWithUpload(
      upload,
      [chosen("a.epub", 3), chosen("a.epub", 3, "Copy")],
      () => false,
    );
    expect(paired.map((p) => p.uploadFileId)).toEqual([1]);
    expect(unpaired).toHaveLength(1);
  });

  it("leaves a file changed since, or one from another folder", () => {
    const changedAt = Date.UTC(2026, 0, 2, 3, 4, 5);
    const upload = uploadOf([
      {
        id: 1,
        name: "a.epub",
        size: 3,
        modified_at: new Date(changedAt).toISOString(),
      },
      { id: 2, name: "b.epub", folder: "Shelf", size: 3 },
    ]);
    const { paired, unpaired } = pairWithUpload(
      upload,
      [
        chosen("a.epub", 3, "", changedAt + 60_000),
        // A file in a hidden folder the server skipped.
        chosen("b.epub", 3, ".trash"),
      ],
      () => false,
    );
    expect(paired).toEqual([]);
    expect(unpaired).toHaveLength(2);

    expect(
      pairWithUpload(
        upload,
        [chosen("a.epub", 3, "", changedAt + 400)],
        () => false,
      ).paired.map((p) => p.uploadFileId),
    ).toEqual([1]);
  });
});
