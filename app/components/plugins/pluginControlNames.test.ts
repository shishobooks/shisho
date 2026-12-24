import { describe, expect, it } from "vitest";

import { pluginControlNames } from "./pluginControlNames";

describe("pluginControlNames", () => {
  it("uses each plugin's name, adding scope and id only where names collide", () => {
    expect(
      pluginControlNames([
        { id: "fixture", name: "Fixture Plugin", scope: "shisho" },
        { id: "fixture", name: "Fixture Plugin", scope: "community" },
        { id: "alpha", name: "Alpha", scope: "shisho" },
      ]),
    ).toEqual([
      "Fixture Plugin (shisho/fixture)",
      "Fixture Plugin (community/fixture)",
      "Alpha",
    ]);
  });
});
