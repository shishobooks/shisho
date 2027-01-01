import { describe, expect, it } from "vitest";

import type { Book, File } from "@/types";

import {
  booleanSourceIntent,
  computeIdentifyEmptyState,
  pickInitialFile,
  pluginFailureReason,
  resolveIdentifiers,
  scalarSourceIntent,
} from "./identify-utils";

describe("scalarSourceIntent", () => {
  it("is plugin when the final value equals the proposal, ignoring whitespace", () => {
    expect(scalarSourceIntent("Dune", "Dune")).toBe("plugin");
    expect(scalarSourceIntent(" Dune ", "Dune")).toBe("plugin");
  });

  it("is user when the final value differs from or lacks a proposal", () => {
    expect(scalarSourceIntent("Dune Messiah", "Dune")).toBe("user");
    expect(scalarSourceIntent("Dune", undefined)).toBe("user");
    expect(scalarSourceIntent("", "Dune")).toBe("user");
  });
});

describe("booleanSourceIntent", () => {
  it("is plugin only when a non-null final value equals the proposal", () => {
    expect(booleanSourceIntent(true, true)).toBe("plugin");
    expect(booleanSourceIntent(false, false)).toBe("plugin");
  });

  it("keeps false, absence, and an Explicit Clear distinct", () => {
    expect(booleanSourceIntent(false, undefined)).toBe("user");
    expect(booleanSourceIntent(false, true)).toBe("user");
    expect(booleanSourceIntent(null, undefined)).toBe("user");
    expect(booleanSourceIntent(null, null)).toBe("user");
  });
});

describe("computeIdentifyEmptyState", () => {
  const baseInput = {
    hasEnricherPlugins: true,
    totalPlugins: 0,
    skippedCount: 0,
    hasAuthor: false,
    hasIdentifiers: false,
    fileType: "epub",
  };

  it("tells the user to install a plugin when none are installed", () => {
    const result = computeIdentifyEmptyState({
      ...baseInput,
      hasEnricherPlugins: false,
    });
    expect(result).toContain("No metadata enricher plugins are installed");
  });

  it("reports when plugins are installed but none are enabled for this library", () => {
    const result = computeIdentifyEmptyState({
      ...baseInput,
      hasEnricherPlugins: true,
      totalPlugins: 0,
    });
    expect(result).toBe(
      "No metadata enricher plugins are enabled for this library.",
    );
  });

  it.each([
    ["epub", "EPUB files"],
    ["kepub", "KePub files"],
    [undefined, "this file type"],
  ])("explains when no provider supports %s", (fileType, label) => {
    expect(
      computeIdentifyEmptyState({
        ...baseInput,
        fileType,
        totalPlugins: 2,
        skippedCount: 2,
      }),
    ).toBe(`No metadata providers enabled for this library support ${label}.`);
  });

  it.each([
    [true, false, "Try searching without the author."],
    [false, true, "Try removing the identifiers and searching by title."],
    [true, true, "Try searching with just the title."],
  ] as const)(
    "suggests relaxing the submitted filters (author %s, identifiers %s)",
    (hasAuthor, hasIdentifiers, tip) => {
      expect(
        computeIdentifyEmptyState({
          ...baseInput,
          totalPlugins: 1,
          hasAuthor,
          hasIdentifiers,
        }),
      ).toBe(tip);
    },
  );

  it.each([0, 1, 2])(
    "only suggests refining the search when a provider ran and %i were skipped",
    (skippedCount) => {
      expect(
        computeIdentifyEmptyState({
          ...baseInput,
          totalPlugins: 3,
          skippedCount,
        }),
      ).toBe("Check the spelling or try a different search term.");
    },
  );
});

describe("resolveIdentifiers", () => {
  it("returns unchanged when current and incoming are identical by type and value", () => {
    const current = [
      { type: "isbn_13", value: "9780316769488" },
      { type: "asin", value: "B01ABC1234" },
    ];
    const incoming = [
      { type: "asin", value: "B01ABC1234" },
      { type: "isbn_13", value: "9780316769488" },
    ];
    const result = resolveIdentifiers(current, incoming);
    expect(result.status).toBe("unchanged");
  });

  it("returns unchanged with empty value when both current and incoming are empty", () => {
    const result = resolveIdentifiers([], []);
    expect(result.status).toBe("unchanged");
    expect(result.value).toEqual([]);
  });

  it("returns new with deduped value when current is empty", () => {
    const incoming = [
      { type: "asin", value: "B01ABC1234" },
      { type: "asin", value: "B02DEF5678" }, // intra-incoming duplicate type
      { type: "isbn_13", value: "9780316769488" },
    ];
    const result = resolveIdentifiers([], incoming);
    expect(result.status).toBe("new");
    expect(result.value).toEqual([
      { type: "asin", value: "B02DEF5678" }, // last-wins
      { type: "isbn_13", value: "9780316769488" },
    ]);
  });

  it("returns unchanged when incoming is empty", () => {
    const current = [{ type: "asin", value: "B01ABC1234" }];
    const result = resolveIdentifiers(current, []);
    expect(result.status).toBe("unchanged");
    expect(result.value).toEqual(current);
  });

  it("returns changed and replaces existing value when incoming has same type with different value", () => {
    const current = [{ type: "asin", value: "B01ABC1234" }];
    const incoming = [{ type: "asin", value: "B02DEF5678" }];
    const result = resolveIdentifiers(current, incoming);
    expect(result.status).toBe("changed");
    expect(result.value).toEqual([{ type: "asin", value: "B02DEF5678" }]);
  });

  it("returns changed and keeps the current types the incoming lacks", () => {
    const current = [{ type: "isbn_13", value: "9780316769488" }];
    const incoming = [{ type: "asin", value: "B01ABC1234" }];
    const result = resolveIdentifiers(current, incoming);
    expect(result.status).toBe("changed");
    expect(result.value).toEqual([
      { type: "asin", value: "B01ABC1234" },
      { type: "isbn_13", value: "9780316769488" },
    ]);
  });

  it("proposes the incoming value of a shared type and keeps the other current types", () => {
    const current = [
      { type: "isbn_13", value: "9780316769488" },
      { type: "asin", value: "B01ABC1234" },
    ];
    const incoming = [
      { type: "asin", value: "B02DEF5678" },
      { type: "goodreads", value: "12345" },
    ];
    const result = resolveIdentifiers(current, incoming);
    expect(result.status).toBe("changed");
    expect(result.value).toEqual([
      { type: "asin", value: "B02DEF5678" },
      { type: "goodreads", value: "12345" },
      { type: "isbn_13", value: "9780316769488" },
    ]);
  });

  it("dedupes intra-incoming duplicates with last-wins before merging", () => {
    const current: { type: string; value: string }[] = [];
    const incoming = [
      { type: "asin", value: "OLD" },
      { type: "asin", value: "NEW" },
    ];
    const result = resolveIdentifiers(current, incoming);
    expect(result.value).toEqual([{ type: "asin", value: "NEW" }]);
  });

  // A Scan stores the winning result's identifiers beside the file's own of
  // other types, so Identify on that result shows no change.
  it("returns unchanged when incoming is a subset of current", () => {
    const current = [
      { type: "isbn_13", value: "9780316769488" },
      { type: "asin", value: "B01ABC1234" },
    ];
    const incoming = [{ type: "isbn_13", value: "9780316769488" }];
    const result = resolveIdentifiers(current, incoming);
    expect(result.status).toBe("unchanged");
    expect(result.value).toEqual([
      { type: "isbn_13", value: "9780316769488" },
      { type: "asin", value: "B01ABC1234" },
    ]);
  });
});

describe("pickInitialFile", () => {
  function file(id: number, opts: Partial<File> = {}): File {
    return {
      id,
      file_role: "main",
      ...opts,
    } as File;
  }

  it("returns undefined when there are no main files", () => {
    const result = pickInitialFile({
      files: [file(1, { file_role: "supplement" })],
    } as unknown as Book);
    expect(result).toBeUndefined();
  });

  it("prefers a non-reviewed file when some are reviewed", () => {
    const files = [
      file(1, { reviewed: true }),
      file(2, { reviewed: false }),
      file(3, { reviewed: true }),
    ];
    expect(pickInitialFile({ files } as unknown as Book)?.id).toBe(2);
  });

  it("treats reviewed=undefined as non-reviewed", () => {
    const files = [file(1, { reviewed: true }), file(2)];
    expect(pickInitialFile({ files } as unknown as Book)?.id).toBe(2);
  });

  it("falls back to first when all reviewed equal", () => {
    const files = [file(1), file(2), file(3)];
    expect(pickInitialFile({ files } as unknown as Book)?.id).toBe(1);
  });

  it("picks the older of two files of one type, in any order", () => {
    const files = [
      file(7, { file_type: "epub" }),
      file(4, { file_type: "epub" }),
    ];
    expect(pickInitialFile({ files } as unknown as Book)?.id).toBe(4);
  });

  it("orders files by type first, as Books load them", () => {
    const files = [
      file(1, { file_type: "m4b" }),
      file(2, { file_type: "epub" }),
    ];
    expect(pickInitialFile({ files } as unknown as Book)?.id).toBe(2);
  });

  it("falls back to first when all are reviewed", () => {
    const files = [file(10, { reviewed: true }), file(20, { reviewed: true })];
    expect(pickInitialFile({ files } as unknown as Book)?.id).toBe(10);
  });
});

describe("pluginFailureReason", () => {
  it("leaves out the hook, the Error prefix, and the plugin's stack", () => {
    expect(
      pluginFailureReason(
        "metadataEnricher.search failed: Error: QA Beta is broken on purpose at search (<eval>:250:15(3))",
      ),
    ).toBe("QA Beta is broken on purpose");
    expect(
      pluginFailureReason(
        "QA Beta failed: metadataEnricher.search failed: Error: boom at search (<eval>:2:9(3))\n\tat <eval>:5:1(4)",
      ),
    ).toBe("QA Beta failed: boom");
  });

  it("keeps a message with nothing to leave out", () => {
    expect(pluginFailureReason("the service is down")).toBe(
      "the service is down",
    );
    expect(
      pluginFailureReason(
        "metadataEnricher.search failed: Request to openlibrary.org failed: 503",
      ),
    ).toBe("Request to openlibrary.org failed: 503");
  });
});
