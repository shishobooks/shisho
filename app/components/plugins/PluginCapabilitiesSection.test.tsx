import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type {
  AvailablePlugin,
  PluginCapabilities,
  PluginVersion,
} from "@/hooks/queries/plugins";
import { PluginStatusActive, type PluginResponse } from "@/types";

import { PluginCapabilitiesSection } from "./PluginCapabilitiesSection";

const enricher: PluginCapabilities = {
  identifierTypes: [],
  metadataEnricher: {
    description: "",
    fields: ["title"],
    fileTypes: ["epub"],
  },
};

const parser: PluginCapabilities = {
  fileParser: { description: "", mimeTypes: [], types: ["lcx"] },
  identifierTypes: [],
};

const makeInstalled = (
  version: string,
  capabilities?: PluginCapabilities,
): PluginResponse => ({
  auto_update: false,
  capabilities,
  delete_originals: false,
  id: "my-plugin",
  installed_at: "2024-01-01T00:00:00Z",
  name: "My Plugin",
  scope: "shisho",
  status: PluginStatusActive,
  version,
});

const makeVersion = (
  version: string,
  capabilities?: PluginCapabilities,
): PluginVersion => ({
  capabilities,
  changelog: "",
  compatible: true,
  downloadUrl: "",
  manifestVersion: 1,
  minShishoVersion: "0.0.0",
  releaseDate: "2024-01-01T00:00:00Z",
  sha256: "",
  version,
});

const makeAvailable = (versions: PluginVersion[]): AvailablePlugin => ({
  compatible: true,
  description: "",
  homepage: "",
  id: "my-plugin",
  imageUrl: "",
  is_official: false,
  name: "My Plugin",
  overview: "",
  scope: "shisho",
  versions,
});

describe("PluginCapabilitiesSection", () => {
  it("shows an installed plugin's own capabilities when no repository lists it", () => {
    render(
      <PluginCapabilitiesSection
        installed={makeInstalled("1.0.0", enricher)}
      />,
    );
    expect(screen.getByText("Metadata Enrichment")).toBeInTheDocument();
    expect(screen.getByText("File types: epub")).toBeInTheDocument();
  });

  it("shows the installed version's capabilities, not another version's from the repository", () => {
    render(
      <PluginCapabilitiesSection
        available={makeAvailable([makeVersion("2.0.0", parser)])}
        installed={makeInstalled("1.0.0", enricher)}
      />,
    );
    expect(screen.getByText("Metadata Enrichment")).toBeInTheDocument();
    expect(screen.queryByText("File Parsing")).not.toBeInTheDocument();
  });

  it("does not fall back to the repository when the installed manifest declares nothing", () => {
    render(
      <PluginCapabilitiesSection
        available={makeAvailable([makeVersion("1.0.0", parser)])}
        installed={makeInstalled("1.0.0", undefined)}
      />,
    );
    expect(screen.queryByText("Capabilities")).not.toBeInTheDocument();
  });

  it("shows the repository's newest version for a plugin that isn't installed", () => {
    render(
      <PluginCapabilitiesSection
        available={makeAvailable([
          makeVersion("2.0.0", parser),
          makeVersion("1.0.0", enricher),
        ])}
      />,
    );
    expect(screen.getByText("File Parsing")).toBeInTheDocument();
    expect(screen.queryByText("Metadata Enrichment")).not.toBeInTheDocument();
  });
});
