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
    })),
  }) as unknown as UploadResponse;

const chosen = (name: string, size: number, folder = ""): ChosenFile => ({
  file: new File([new Uint8Array(size)], name),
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
});
