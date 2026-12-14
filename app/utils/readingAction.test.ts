import { describe, expect, it } from "vitest";

import { getReadingAction } from "./readingAction";

describe("getReadingAction", () => {
  it("returns a Listen action for every audiobook type", () => {
    expect(getReadingAction("m4b")).toBe("listen");
    expect(getReadingAction("mp3")).toBe("listen");
  });

  it("returns a Read action for every ebook type", () => {
    expect(getReadingAction("cbz")).toBe("read");
    expect(getReadingAction("epub")).toBe("read");
    expect(getReadingAction("kepub")).toBe("read");
    expect(getReadingAction("azw3")).toBe("read");
    expect(getReadingAction("mobi")).toBe("read");
    expect(getReadingAction("pdf")).toBe("read");
  });

  it("returns null for file types with no in-app reader", () => {
    expect(getReadingAction("txt")).toBeNull();
    expect(getReadingAction("")).toBeNull();
  });
});
