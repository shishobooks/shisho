import { describe, expect, it } from "vitest";

import type { PluginCapabilities } from "@/hooks/queries/plugins";

import { CAPABILITY_DEFS } from "./capabilityRows";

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
