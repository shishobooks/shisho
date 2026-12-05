import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { AvailablePlugin } from "@/hooks/queries/plugins";

import { CapabilitiesWarning } from "./CapabilitiesWarning";

const plugin = (domains: string[]): AvailablePlugin => ({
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
      capabilities: {
        httpAccess: { description: "", domains },
        identifierTypes: [],
      },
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

const renderReview = (domains: string[]) =>
  render(
    <CapabilitiesWarning
      isPending={false}
      onConfirm={vi.fn()}
      onOpenChange={vi.fn()}
      open
      plugin={plugin(domains)}
    />,
  );

describe("CapabilitiesWarning", () => {
  it('shows "*" as any website in the install review', () => {
    renderReview(["*"]);
    expect(screen.getByText("Network Access")).toBeInTheDocument();
    expect(screen.getByText("any website")).toBeInTheDocument();
    expect(screen.queryByText("*")).not.toBeInTheDocument();
  });

  it("lists named domains beside any website", () => {
    renderReview(["forge.example.lan", "*"]);
    expect(
      screen.getByText("forge.example.lan, any website"),
    ).toBeInTheDocument();
  });
});

describe("CapabilitiesWarning for an enricher", () => {
  it("shows the fields it sets and the identifier types it adds", () => {
    const enricher = plugin([]);
    enricher.versions[0].capabilities = {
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
    };
    render(
      <CapabilitiesWarning
        isPending={false}
        onConfirm={vi.fn()}
        onOpenChange={vi.fn()}
        open
        plugin={enricher}
      />,
    );
    expect(screen.getByText("Metadata Enrichment")).toBeInTheDocument();
    expect(screen.getByText("Fields: Title, Release Date")).toBeInTheDocument();
    expect(screen.getByText("File types: epub")).toBeInTheDocument();
    expect(screen.getByText("Identifier Types")).toBeInTheDocument();
    expect(screen.getByText("Example ID")).toBeInTheDocument();
  });
});
