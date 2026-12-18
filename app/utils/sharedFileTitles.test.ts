import { describe, expect, it } from "vitest";

import { FileTypeEPUB, FileTypeM4B, type File } from "@/types";

import { distinguishingFilename } from "./sharedFileTitles";

const makeFile = (id: number, file: Partial<File>) =>
  ({
    id,
    display_name: "Tidewater",
    file_type: FileTypeM4B,
    filepath: `/library/Tidewater/Part ${id}.m4b`,
    ...file,
  }) as File;

describe("distinguishingFilename", () => {
  const one = makeFile(1, {});

  it("gives the filename when another file of the type has the title", () => {
    expect(distinguishingFilename(one, [one, makeFile(2, {})])).toBe(
      "Part 1.m4b",
    );
  });

  it("gives nothing when the title or the type is the file's alone", () => {
    const others = [
      makeFile(2, { display_name: "Ebb" }),
      makeFile(3, { file_type: FileTypeEPUB }),
    ];
    expect(distinguishingFilename(one, [one, ...others])).toBeNull();
    expect(distinguishingFilename(one, undefined)).toBeNull();
  });

  it("gives nothing to a Share Link recipient, who gets no paths", () => {
    const blank = makeFile(1, { filepath: "" });
    expect(
      distinguishingFilename(blank, [blank, makeFile(2, { filepath: "" })]),
    ).toBeNull();
  });

  it("gives nothing when the title is already the filename", () => {
    const named = makeFile(1, { display_name: "Part 1.m4b" });
    expect(
      distinguishingFilename(named, [
        named,
        makeFile(2, { display_name: "Part 1.m4b" }),
      ]),
    ).toBeNull();
  });
});
