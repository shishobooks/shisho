import { describe, expect, it } from "vitest";

import {
  fieldGroupMembers,
  fieldSettingRows,
  isFieldGroupEnabled,
  setFieldGroup,
} from "./pluginFieldGroups";

describe("fieldSettingRows", () => {
  it("gives the series members one Series and Number row", () => {
    expect(
      fieldSettingRows(["title", "series", "seriesNumber", "releaseDate"]),
    ).toEqual([
      { key: "title", label: "Title", fields: ["title"] },
      {
        key: "series",
        label: "Series and Number",
        fields: ["series", "seriesNumber"],
      },
      { key: "releaseDate", label: "Release Date", fields: ["releaseDate"] },
    ]);
  });

  it("keeps a group row to the members the enricher declares", () => {
    expect(fieldSettingRows(["seriesNumber"])).toEqual([
      {
        key: "series",
        label: "Series and Number",
        fields: ["seriesNumber"],
      },
    ]);
  });
});

describe("isFieldGroupEnabled", () => {
  it("treats a field with no setting as on", () => {
    expect(isFieldGroupEnabled(["title"], {})).toBe(true);
  });

  it("turns the group off when saved members disagree", () => {
    expect(
      isFieldGroupEnabled(["series", "seriesNumber"], {
        series: true,
        seriesNumber: false,
      }),
    ).toBe(false);
    expect(
      isFieldGroupEnabled(["series", "seriesNumber"], { series: false }),
    ).toBe(false);
  });

  it("is on when every member is on", () => {
    expect(
      isFieldGroupEnabled(["series", "seriesNumber"], {
        series: true,
        seriesNumber: true,
      }),
    ).toBe(true);
  });
});

describe("setFieldGroup", () => {
  it("writes every member of the group", () => {
    expect(
      setFieldGroup(
        { title: false, seriesNumber: false },
        ["series", "seriesNumber"],
        true,
      ),
    ).toEqual({ title: false, series: true, seriesNumber: true });
  });
});

describe("fieldGroupMembers", () => {
  it("names both series members for either one", () => {
    expect(fieldGroupMembers("seriesNumber")).toEqual([
      "series",
      "seriesNumber",
    ]);
    expect(fieldGroupMembers("title")).toEqual(["title"]);
  });
});
