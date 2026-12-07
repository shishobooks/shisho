import { describe, expect, it } from "vitest";

import type { PluginCapabilities } from "@/hooks/queries/plugins";

import { deriveCapabilityLabels } from "./pluginCapabilities";

// The generated Capabilities/cap types mirror Go's parsed-manifest structs,
// so every field is present on the wire. These helpers fill the boilerplate
// so tests can express just the capability mix they care about.
const caps = (
  partial: Partial<PluginCapabilities> = {},
): PluginCapabilities => ({
  identifierTypes: [],
  ...partial,
});
const enricherCap = { description: "", fields: [], fileTypes: [] };
const converterCap = {
  description: "",
  mimeTypes: [],
  sourceTypes: [],
  targetType: "",
};
const parserCap = { description: "", mimeTypes: [], types: [] };

describe("deriveCapabilityLabels", () => {
  it("returns [] for null caps", () => {
    expect(deriveCapabilityLabels(null)).toEqual([]);
  });

  it("returns [] for undefined caps", () => {
    expect(deriveCapabilityLabels(undefined)).toEqual([]);
  });

  it("returns [] for empty caps object", () => {
    expect(deriveCapabilityLabels(caps())).toEqual([]);
  });

  it("returns all three labels when all display-worthy capabilities are set", () => {
    const all = caps({
      metadataEnricher: enricherCap,
      inputConverter: converterCap,
      fileParser: parserCap,
    });
    expect(deriveCapabilityLabels(all)).toEqual([
      "Metadata enricher",
      "Input converter",
      "File parser",
    ]);
  });

  it("returns a single label for a single capability", () => {
    expect(
      deriveCapabilityLabels(caps({ metadataEnricher: enricherCap })),
    ).toEqual(["Metadata enricher"]);
    expect(deriveCapabilityLabels(caps({ fileParser: parserCap }))).toEqual([
      "File parser",
    ]);
  });

  it("ignores capabilities that don't produce display labels (httpAccess, shellAccess, etc.)", () => {
    // Only metadataEnricher/inputConverter/fileParser should
    // produce labels; access-style capabilities should not.
    const accessOnly = caps({
      httpAccess: { description: "", domains: ["example.com"] },
      shellAccess: { commands: ["ls"], description: "" },
      fileAccess: { description: "", level: "read" },
      ffmpegAccess: { description: "" },
    });
    expect(deriveCapabilityLabels(accessOnly)).toEqual([]);
  });
});
