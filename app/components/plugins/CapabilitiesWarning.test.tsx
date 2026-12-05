import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type {
  AvailablePlugin,
  PluginCapabilities,
} from "@/hooks/queries/plugins";

import { CapabilitiesWarning } from "./CapabilitiesWarning";

const plugin = (capabilities: PluginCapabilities): AvailablePlugin => ({
  compatible: true,
  description: "",
  homepage: "",
  id: "link-follower",
  imageUrl: "",
  is_official: false,
  name: "Link Follower",
  overview: "",
  scope: "community",
  versions: [
    {
      capabilities,
      changelog: "",
      compatible: true,
      downloadUrl: "",
      manifestVersion: 1,
      minShishoVersion: "0.13.0",
      releaseDate: "2026-12-01",
      sha256: "",
      version: "1.0.0",
    },
  ],
});

const renderReview = (capabilities: PluginCapabilities) =>
  render(
    <CapabilitiesWarning
      isPending={false}
      onConfirm={vi.fn()}
      onOpenChange={vi.fn()}
      open
      plugin={plugin(capabilities)}
    />,
  );

const network = (domains: string[]): PluginCapabilities => ({
  httpAccess: { description: "", domains },
  identifierTypes: [],
});

describe("CapabilitiesWarning", () => {
  it('shows "*" as any website in the install review', () => {
    renderReview(network(["*"]));
    expect(screen.getByText("Network Access")).toBeInTheDocument();
    expect(screen.getByText("any website")).toBeInTheDocument();
    expect(screen.queryByText("*")).not.toBeInTheDocument();
  });

  it("lists named domains beside any website", () => {
    renderReview(network(["forge.example.lan", "*"]));
    expect(
      screen.getByText("forge.example.lan, any website"),
    ).toBeInTheDocument();
  });

  it("shows the fields an enricher sets and the identifier types it adds", () => {
    renderReview({
      identifierTypes: [
        {
          id: "example_id",
          name: "Example ID",
          pattern: "",
          urlTemplate: "https://example.com/{value}",
        },
      ],
      metadataEnricher: {
        description: "",
        fields: ["title", "releaseDate"],
        fileTypes: ["epub"],
      },
    });
    expect(screen.getByText("Metadata Enrichment")).toBeInTheDocument();
    expect(screen.getByText("Fields: Title, Release Date")).toBeInTheDocument();
    expect(screen.getByText("File types: epub")).toBeInTheDocument();
    expect(screen.getByText("Identifier Types")).toBeInTheDocument();
    expect(screen.getByText("Example ID")).toBeInTheDocument();
  });
});
