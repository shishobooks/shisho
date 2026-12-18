import { describe, expect, it } from "vitest";

import type { PluginCapabilities } from "@/hooks/queries/plugins";

import {
  CAPABILITY_DEFS,
  capabilityRowProps,
  filterDefsByCapabilities,
} from "./capabilityRows";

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

  // An enricher that declares no file types runs on every file type.
  it("says it runs on any file type when the manifest leaves them out", () => {
    // Go sends an omitted list as null; a repository index may leave it out.
    for (const fileTypes of [null, undefined]) {
      expect(
        enricherDetail({
          description: "",
          fields: ["title"],
          fileTypes: fileTypes as unknown as string[],
        }),
      ).toEqual(["Fields: Title", "File types: any"]);
    }
  });

  it("says it runs on no file type when the manifest lists none", () => {
    expect(
      enricherDetail({ description: "", fields: ["title"], fileTypes: [] }),
    ).toEqual(["Fields: Title", "File types: none"]);
  });

  // The server treats series and seriesNumber as one group: declaring either
  // lets the enricher set the series name and its numbering.
  it("names the series group once, whichever series field it declares", () => {
    for (const fields of [
      ["title", "series"],
      ["title", "seriesNumber"],
      ["title", "series", "seriesNumber"],
      ["title", "seriesNumber", "series"],
    ]) {
      expect(
        enricherDetail({ description: "", fields, fileTypes: ["epub"] }),
      ).toEqual(["Fields: Title, Series and Number", "File types: epub"]);
    }
  });

  it("shows an unknown field by its name", () => {
    expect(
      enricherDetail({
        description: "",
        fields: ["constructor", "rating"],
        fileTypes: ["epub"],
      }),
    ).toEqual(["Fields: constructor, rating", "File types: epub"]);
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

  it("names a type by its id when it has no name", () => {
    const caps = {
      identifierTypes: [
        { id: "bare_id", name: "", pattern: "", urlTemplate: "" },
        { id: "other_slug", name: "Other Slug", pattern: "", urlTemplate: "" },
      ],
    };
    const [row] = filterDefsByCapabilities(CAPABILITY_DEFS, caps);
    expect(row.detail(caps)).toBe("bare_id, Other Slug");
  });

  it("names a type by its id when its name is only spaces", () => {
    const caps = {
      identifierTypes: [
        { id: "bare_id", name: "  ", pattern: "", urlTemplate: "" },
      ],
    };
    const [row] = filterDefsByCapabilities(CAPABILITY_DEFS, caps);
    expect(row.detail(caps)).toBe("bare_id");
  });

  it("is not listed when no type has a name or an id", () => {
    expect(
      filterDefsByCapabilities(CAPABILITY_DEFS, {
        identifierTypes: [{ id: " ", name: "", pattern: "", urlTemplate: "" }],
      }),
    ).toEqual([]);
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

describe("input converter capability row", () => {
  const def = CAPABILITY_DEFS.find((d) => d.key === "inputConverter")!;
  const props = (inputConverter: PluginCapabilities["inputConverter"]) =>
    capabilityRowProps(def, { identifierTypes: [], inputConverter });

  it("keeps Shisho's description and adds the converter's own words", () => {
    const row = props({
      ...converter,
      description: "Converts each CBR into a CBZ.",
      targetType: "cbz",
    });
    expect(row.description).toBe("Converts files between formats");
    expect(row.note).toEqual(["Converts each CBR into a CBZ."]);
  });

  it("adds nothing when the converter gives no description", () => {
    expect(
      props({ ...converter, description: "  ", targetType: "epub" }).note,
    ).toEqual([]);
  });

  it("says when its copies can replace the originals", () => {
    expect(
      props({
        ...converter,
        description: "Converts each CBR into a CBZ.",
        replacesSource: true,
        targetType: "cbz",
      }).note,
    ).toEqual([
      "Converts each CBR into a CBZ.",
      'Its copies can replace the originals. Originals are kept unless "Delete originals after converting" is turned on for this plugin.',
    ]);
  });
});
