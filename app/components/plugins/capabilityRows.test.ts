import { describe, expect, it } from "vitest";

import type { PluginCapabilities } from "@/hooks/queries/plugins";

import { CAPABILITY_DEFS, filterDefsByCapabilities } from "./capabilityRows";

const converterDetail = (
  inputConverter: PluginCapabilities["inputConverter"],
) => {
  const def = CAPABILITY_DEFS.find((d) => d.key === "inputConverter");
  return def?.detail({ identifierTypes: [], inputConverter });
};

const converter = {
  description: "",
  mimeTypes: [],
  sourceTypes: ["mobi", "azw"],
  targetType: "",
};

describe("input converter capability detail", () => {
  it("shows a single targetType", () => {
    expect(converterDetail({ ...converter, targetType: "epub" })).toBe(
      "mobi, azw → epub",
    );
  });

  it("shows every targetTypes entry", () => {
    expect(
      converterDetail({ ...converter, targetTypes: ["epub", "pdf"] }),
    ).toBe("mobi, azw → epub, pdf");
  });

  it("shows nothing without a target", () => {
    expect(converterDetail(converter)).toBeUndefined();
  });
});

const enricherDetail = (
  metadataEnricher: PluginCapabilities["metadataEnricher"],
) => {
  const def = CAPABILITY_DEFS.find((d) => d.key === "metadataEnricher");
  return def?.detail({ identifierTypes: [], metadataEnricher });
};

describe("metadata enricher capability detail", () => {
  it("names the fields it can set, then its file types", () => {
    expect(
      enricherDetail({
        description: "",
        fields: ["title", "releaseDate", "identifiers"],
        fileTypes: ["epub", "cbz"],
      }),
    ).toEqual([
      "Fields: Title, Release Date, Identifiers",
      "File types: epub, cbz",
    ]);
  });

  it("leaves out file types when it runs on every file type", () => {
    expect(
      enricherDetail({ description: "", fields: ["title"], fileTypes: [] }),
    ).toEqual(["Fields: Title"]);
  });
});

const identifierTypesCap = [
  {
    id: "example_id",
    name: "Example ID",
    pattern: "",
    urlTemplate: "https://example.com/{value}",
  },
  { id: "other_slug", name: "Other Slug", pattern: "", urlTemplate: "" },
];

describe("identifier types capability", () => {
  it("is listed when the plugin adds identifier types", () => {
    const rows = filterDefsByCapabilities(CAPABILITY_DEFS, {
      identifierTypes: identifierTypesCap,
    });
    expect(rows.map((d) => d.label)).toEqual(["Identifier Types"]);
    expect(rows[0].detail({ identifierTypes: identifierTypesCap })).toBe(
      "Example ID, Other Slug",
    );
  });

  it("is not listed when the plugin adds none", () => {
    expect(
      filterDefsByCapabilities(CAPABILITY_DEFS, { identifierTypes: [] }),
    ).toEqual([]);
  });

  it("is not listed when the list is missing", () => {
    // Go marshals a nil slice as null.
    expect(
      filterDefsByCapabilities(CAPABILITY_DEFS, {
        identifierTypes: null as unknown as [],
      }),
    ).toEqual([]);
  });
});
