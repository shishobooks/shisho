import { describe, expect, it } from "vitest";

import { pathTails } from "@/utils/pathTails";

describe("pathTails", () => {
  it("drops the folders every path shares", () => {
    const tails = pathTails([
      "/srv/media/books/Shelf A",
      "/srv/media/books/Shelf B/Comics",
    ]);
    expect(tails.get("/srv/media/books/Shelf A")).toBe("…/Shelf A");
    expect(tails.get("/srv/media/books/Shelf B/Comics")).toBe(
      "…/Shelf B/Comics",
    );
  });

  it("keeps the last folder of a path that holds another", () => {
    const tails = pathTails(["/srv/books", "/srv/books/Comics"]);
    expect(tails.get("/srv/books")).toBe("…/books");
    expect(tails.get("/srv/books/Comics")).toBe("…/books/Comics");
  });

  it("keeps a short path whole and shortens a long tail from the start", () => {
    expect(pathTails(["/books"]).get("/books")).toBe("/books");
    const long = `/a/${"x".repeat(60)}`;
    const tail = pathTails([long, "/a/y"]).get(long) ?? "";
    expect(tail.startsWith("…")).toBe(true);
    expect(tail.length).toBeLessThanOrEqual(40);
    expect(long.endsWith(tail.slice(1))).toBe(true);
  });

  it("keeps long tails apart when they end the same", () => {
    const name = "x".repeat(60);
    const tails = pathTails([`/mnt/a/${name}`, `/mnt/b/${name}`]);
    const a = tails.get(`/mnt/a/${name}`) ?? "";
    const b = tails.get(`/mnt/b/${name}`) ?? "";
    expect(a).not.toBe(b);
  });

  it("shows tails whole when shortening can't keep them apart", () => {
    const name = "y".repeat(60);
    const a = `/mnt/collection-prefix-A/${name}`;
    const b = `/mnt/collection-prefix-B/${name}`;
    const tails = pathTails([a, b]);
    expect(tails.get(a)).not.toBe(tails.get(b));
  });
});
