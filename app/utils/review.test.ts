import { describe, expect, it } from "vitest";

import type { Book, File } from "@/types";

import { missingReviewFields } from "./review";

const book = { id: 1, title: "Book" } as Book;
const fileOf = (fileType: string) =>
  ({ id: 2, file_type: fileType }) as unknown as File;

describe("missingReviewFields", () => {
  it("checks the audio fields for every audiobook type", () => {
    for (const fileType of ["m4b", "mp3"]) {
      expect(
        missingReviewFields(fileOf(fileType), book, [], ["narrators"]),
      ).toEqual(["narrators"]);
    }
  });

  it("leaves the audio fields out for an ebook", () => {
    expect(
      missingReviewFields(fileOf("epub"), book, [], ["narrators"]),
    ).toEqual([]);
  });
});
