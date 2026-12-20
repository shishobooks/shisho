import { describe, expect, it } from "vitest";

import {
  FileRoleMain,
  FileRoleSupplement,
  FileTypeEPUB,
  FileTypeM4B,
  FileTypeMP3,
  type File,
  type FileTrack,
} from "@/types";

import { canSplitFile, combinableFileGroups } from "./audioGrouping";

const track = (id: number): FileTrack => ({ id }) as FileTrack;

const file = (
  id: number,
  file_type: string,
  file_role: string = FileRoleMain,
  tracks: FileTrack[] = [track(id * 10)],
): File => ({ id, file_type, file_role, tracks }) as File;

describe("canSplitFile", () => {
  it("allows a main audiobook File of several Tracks", () => {
    expect(
      canSplitFile(file(1, FileTypeMP3, FileRoleMain, [track(1), track(2)])),
    ).toBe(true);
  });

  it("refuses a File of one Track, a supplement, and an ebook", () => {
    expect(canSplitFile(file(1, FileTypeM4B))).toBe(false);
    expect(
      canSplitFile(
        file(2, FileTypeMP3, FileRoleSupplement, [track(1), track(2)]),
      ),
    ).toBe(false);
    expect(
      canSplitFile(file(3, FileTypeEPUB, FileRoleMain, [track(1), track(2)])),
    ).toBe(false);
  });
});

describe("combinableFileGroups", () => {
  it("groups main audiobook Files by File Type, keeping groups of two or more", () => {
    const groups = combinableFileGroups([
      file(1, FileTypeM4B),
      file(2, FileTypeMP3),
      file(3, FileTypeM4B),
      file(4, FileTypeEPUB),
      file(5, FileTypeEPUB),
      file(6, FileTypeM4B, FileRoleSupplement),
    ]);
    expect(groups).toEqual([
      {
        fileType: FileTypeM4B,
        files: [file(1, FileTypeM4B), file(3, FileTypeM4B)],
      },
    ]);
  });

  it("lists each group's Files in natural order of their paths", () => {
    const at = (id: number, filepath: string): File =>
      ({ ...file(id, FileTypeM4B), filepath }) as File;
    const groups = combinableFileGroups([
      at(1, "/lib/Saga Part 2/Saga Part 2.m4b"),
      at(2, "/lib/saga part 10/Saga Part 10.m4b"),
      at(3, "/lib/Saga Part 1/Saga Part 1.m4b"),
    ]);
    expect(groups[0].files.map((f) => f.id)).toEqual([3, 1, 2]);
  });

  it("is empty when no File Type has two audiobook Files", () => {
    expect(
      combinableFileGroups([file(1, FileTypeM4B), file(2, FileTypeMP3)]),
    ).toEqual([]);
    expect(combinableFileGroups(undefined)).toEqual([]);
  });
});
