import { describe, expect, it } from "vitest";

import { timeZoneOptions } from "./timeZone";

describe("timeZoneOptions", () => {
  it("lists the browser's zones with UTC, sorted", () => {
    const zones = timeZoneOptions();
    expect(zones).toContain("UTC");
    expect(zones).toContain("America/Chicago");
    expect(zones).toEqual([...zones].sort((a, b) => a.localeCompare(b)));
  });

  it("includes the chosen zone even when the browser leaves it out", () => {
    expect(timeZoneOptions("Not/AZone")).toContain("Not/AZone");
  });
});
