import { describe, expect, it } from "vitest";

import type { AvailablePlugin } from "@/hooks/queries/plugins";
import type { PluginCapabilities as Capabilities } from "@/types";

import {
  countOpenedByPlugins,
  pluginsForUnopenedFiles,
  unopenedFromDetection,
} from "./unopenedFilePlugins";

// Counts by extension, as Setup's detection gives them.
const files = (counts: Record<string, number>) =>
  unopenedFromDetection(counts) ?? [];

interface VersionSpec {
  version?: string;
  compatible?: boolean;
  capabilities?: Partial<Capabilities>;
}

const plugin = (
  id: string,
  versions: VersionSpec[],
  { is_official = true, name = id } = {},
): AvailablePlugin => ({
  scope: is_official ? "shisho" : "community",
  id,
  name,
  overview: "",
  description: "",
  homepage: "",
  imageUrl: "",
  is_official,
  compatible: versions.some((v) => v.compatible ?? true),
  versions: versions.map((v) => ({
    version: v.version ?? "1.0.0",
    compatible: v.compatible ?? true,
    changelog: "",
    downloadUrl: "",
    manifestVersion: 1,
    minShishoVersion: "0.1.0",
    releaseDate: "2026-01-01",
    sha256: "",
    capabilities: { identifierTypes: [], ...v.capabilities },
  })),
});

const converter = (
  sourceTypes: string[],
  targetType: string,
  mimeTypes: string[] = [],
): Partial<Capabilities> => ({
  inputConverter: {
    description: "",
    sourceTypes,
    mimeTypes,
    targetType,
  },
});

const parser = (
  types: string[],
  mimeTypes: string[] = [],
): Partial<Capabilities> => ({
  fileParser: { description: "", types, mimeTypes },
});

const cbrConverter = plugin(
  "cbr-converter",
  [{ capabilities: converter(["cbr", "cbz"], "cbz") }],
  { name: "CBR Converter" },
);

describe("pluginsForUnopenedFiles", () => {
  it("matches extensions against the source types and parser types official plugins list", () => {
    const fb2 = plugin("fb2-parser", [{ capabilities: parser(["fb2"]) }], {
      name: "FB2 Parser",
    });
    const enricher = plugin("goodreads-enricher", [{}]);

    const matches = pluginsForUnopenedFiles(
      files({ cbr: 12, fb2: 3, txt: 40 }),
      [enricher, fb2, cbrConverter],
      new Set(),
    );

    expect(matches.map((m) => [m.plugin.id, m.found])).toEqual([
      ["cbr-converter", [{ extension: "cbr", count: 12 }]],
      ["fb2-parser", [{ extension: "fb2", count: 3 }]],
    ]);
  });

  it("leaves out installed plugins and plugins outside the official repository", () => {
    const community = plugin(
      "cbr-reader",
      [{ capabilities: parser(["cbr"]) }],
      { is_official: false },
    );

    expect(
      pluginsForUnopenedFiles(
        files({ cbr: 12 }),
        [cbrConverter, community],
        new Set(["shisho/cbr-converter"]),
      ),
    ).toEqual([]);
  });

  it("considers only the version this Shisho would install", () => {
    const newerOnly = plugin("cbr-converter", [
      {
        version: "2.0.0",
        compatible: false,
        capabilities: converter(["cbr"], "cbz"),
      },
      {
        version: "1.0.0",
        compatible: true,
        capabilities: converter(["cb7"], "cbz"),
      },
    ]);
    const needsNewerShisho = plugin("cbt-converter", [
      { compatible: false, capabilities: converter(["cbt"], "cbz") },
    ]);

    expect(
      pluginsForUnopenedFiles(
        files({ cbr: 12, cbt: 2 }),
        [newerOnly, needsNewerShisho],
        new Set(),
      ),
    ).toEqual([]);
  });

  it("matches types as the scanner does, exactly as the manifest spells them", () => {
    const shouting = plugin("fb2-parser", [{ capabilities: parser(["FB2"]) }]);

    expect(
      pluginsForUnopenedFiles(files({ fb2: 3 }), [shouting], new Set()),
    ).toEqual([]);
  });

  it("reads a converter's source types as the server does, whatever their case or dot", () => {
    const spelled = plugin("cbr-converter", [
      { capabilities: converter(["CBR", ".cb7"], "cbz") },
    ]);

    expect(
      pluginsForUnopenedFiles(
        files({ cbr: 12, cb7: 1 }),
        [spelled],
        new Set(),
      )[0]?.found,
    ).toEqual([
      { extension: "cbr", count: 12 },
      { extension: "cb7", count: 1 },
    ]);
  });

  it("matches a file whose contents aren't its type only to a converter that reads them", () => {
    const rarConverter = plugin("cbr-converter", [
      {
        capabilities: converter(["cbr", "cbz"], "cbz", [
          "application/vnd.rar; version=5",
          "application/zip",
        ]),
      },
    ]);
    const zipOnly = plugin("cbz-fixer", [
      { capabilities: converter(["cbz"], "cbz", ["application/zip"]) },
    ]);
    const unopened = [
      { extension: "cbz", mime_type: "application/vnd.rar", file_count: 2 },
      { extension: "cbz", mime_type: "text/plain", file_count: 5 },
      { extension: "cbr", file_count: 3 },
    ];

    expect(
      pluginsForUnopenedFiles(unopened, [rarConverter, zipOnly], new Set()).map(
        (m) => [m.plugin.id, m.found],
      ),
    ).toEqual([
      [
        "cbr-converter",
        [
          { extension: "cbr", count: 3 },
          { extension: "cbz", count: 2 },
        ],
      ],
    ]);
  });

  it("doesn't match a file whose contents aren't its type to a parser", () => {
    const parses = plugin("cbz-parser", [
      { capabilities: parser(["cbz"], ["application/vnd.rar"]) },
    ]);

    expect(
      pluginsForUnopenedFiles(
        [{ extension: "cbz", mime_type: "application/vnd.rar", file_count: 2 }],
        [parses],
        new Set(),
      ),
    ).toEqual([]);
  });

  it("finds nothing without counts or plugins", () => {
    expect(
      pluginsForUnopenedFiles(undefined, [cbrConverter], new Set()),
    ).toEqual([]);
    expect(pluginsForUnopenedFiles(files({ cbr: 1 }), [], new Set())).toEqual(
      [],
    );
  });
});

describe("countOpenedByPlugins", () => {
  const detected = {
    ebooks: 1,
    audiobooks: 0,
    comics: 2,
    stopped_early: false,
    unopened: { cbr: 12, aax: 2, fb2: 3, cbt: 4, txt: 9 },
  };

  it("counts each file a recommended plugin opens as the kind of book it becomes", () => {
    const matches = pluginsForUnopenedFiles(
      files(detected.unopened),
      [
        cbrConverter,
        plugin("aax-converter", [{ capabilities: converter(["aax"], "m4b") }]),
        plugin("fb2-parser", [{ capabilities: parser(["fb2"]) }]),
        plugin("cbt-parser", [
          { capabilities: parser(["cbt"], ["application/x-tar"]) },
        ]),
      ],
      new Set(),
    );

    expect(countOpenedByPlugins(detected, matches)).toEqual({
      ...detected,
      ebooks: 4,
      audiobooks: 2,
      comics: 18,
    });
  });

  it("counts a type two plugins open once", () => {
    const matches = pluginsForUnopenedFiles(
      files({ cbr: 12 }),
      [
        cbrConverter,
        plugin("cbr-parser", [
          {
            capabilities: parser(["cbr"], ["application/vnd.comicbook-rar"]),
          },
        ]),
      ],
      new Set(),
    );

    expect(
      countOpenedByPlugins(
        { ebooks: 0, audiobooks: 0, comics: 0, stopped_early: false },
        matches,
      )?.comics,
    ).toBe(12);
  });

  it("sorts a type a plugin both converts and parses by its parser, as the server does", () => {
    const both = plugin("xyz-plugin", [
      {
        capabilities: {
          ...converter(["xyz"], "epub"),
          ...parser(["xyz"], ["audio/x-xyz"]),
        },
      },
    ]);
    const matches = pluginsForUnopenedFiles(
      files({ xyz: 5 }),
      [both],
      new Set(),
    );

    expect(
      countOpenedByPlugins(
        { ebooks: 0, audiobooks: 0, comics: 0, stopped_early: false },
        matches,
      ),
    ).toMatchObject({ ebooks: 0, audiobooks: 5 });
  });

  it("sorts a type one plugin converts and another parses by the parser, whichever comes first", () => {
    const converts = plugin("xyz-converter", [
      { capabilities: converter(["xyz"], "epub") },
    ]);
    const parses = plugin("xyz-parser", [
      { capabilities: parser(["xyz"], ["audio/x-xyz"]) },
    ]);
    const empty = {
      ebooks: 0,
      audiobooks: 0,
      comics: 0,
      stopped_early: false,
    };

    for (const available of [
      [converts, parses],
      [parses, converts],
    ]) {
      const matches = pluginsForUnopenedFiles(
        files({ xyz: 5 }),
        available,
        new Set(),
      );
      expect(countOpenedByPlugins(empty, matches)).toMatchObject({
        ebooks: 0,
        audiobooks: 5,
      });
    }
  });

  it("leaves detection that failed alone", () => {
    expect(countOpenedByPlugins(undefined, [])).toBeUndefined();
  });
});
