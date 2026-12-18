import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import React from "react";
import { describe, expect, it } from "vitest";

import {
  PluginStatusActive,
  type AvailablePlugin,
  type PluginVersion,
} from "@/hooks/queries/plugins";
import type { Plugin } from "@/types/generated/models";

import { PluginVersionHistory } from "./PluginVersionHistory";

const makeVersion = (
  v: string,
  overrides: Partial<PluginVersion> = {},
): PluginVersion => ({
  capabilities: undefined,
  changelog: "",
  compatible: true,
  downloadUrl: "https://example.com/plugin.zip",
  manifestVersion: 1,
  minShishoVersion: "0.0.0",
  releaseDate: "",
  sha256: "deadbeef",
  version: v,
  ...overrides,
});

const makeAvailable = (versions: PluginVersion[]): AvailablePlugin => ({
  compatible: true,
  description: "",
  homepage: "",
  id: "p",
  imageUrl: "",
  is_official: false,
  name: "Plugin",
  overview: "",
  scope: "shisho",
  versions,
});

const renderWithClient = (ui: React.ReactElement) => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>{ui}</QueryClientProvider>,
  );
};

describe("PluginVersionHistory", () => {
  it("renders a View release link pointing at the version's releaseUrl", () => {
    const available = makeAvailable([
      makeVersion("1.0.0", {
        releaseUrl: "https://github.com/me/repo/releases/tag/v1.0.0",
      }),
    ]);
    renderWithClient(<PluginVersionHistory available={available} />);
    const link = screen.getByRole("link", { name: /view release/i });
    expect(link).toHaveAttribute(
      "href",
      "https://github.com/me/repo/releases/tag/v1.0.0",
    );
  });

  it("renders releaseUrl verbatim regardless of host", () => {
    const available = makeAvailable([
      makeVersion("1.0.0", {
        releaseUrl: "https://gitlab.example.com/me/repo/-/tags/v1.0.0",
      }),
    ]);
    renderWithClient(<PluginVersionHistory available={available} />);
    const link = screen.getByRole("link", { name: /view release/i });
    expect(link).toHaveAttribute(
      "href",
      "https://gitlab.example.com/me/repo/-/tags/v1.0.0",
    );
  });

  it("omits the release link when releaseUrl is absent", () => {
    const available = makeAvailable([makeVersion("1.0.0")]);
    renderWithClient(<PluginVersionHistory available={available} />);
    expect(screen.queryByRole("link", { name: /view release/i })).toBeNull();
  });

  describe("when the installed version isn't in the index", () => {
    const installed: Plugin = {
      auto_update: true,
      delete_originals: false,
      id: "p",
      installed_at: "2026-01-01T00:00:00Z",
      name: "Plugin",
      scope: "shisho",
      status: PluginStatusActive,
      version: "2.0.0",
    };

    it("doesn't offer an older version as an update", () => {
      const available = makeAvailable([makeVersion("1.0.0")]);
      renderWithClient(
        <PluginVersionHistory available={available} installed={installed} />,
      );
      expect(screen.getByText("v1.0.0")).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Update now" })).toBeNull();
    });

    it("offers the server's update target", () => {
      const available = makeAvailable([
        makeVersion("3.0.0"),
        makeVersion("1.0.0"),
      ]);
      renderWithClient(
        <PluginVersionHistory
          available={available}
          installed={{ ...installed, update_available_version: "3.0.0" }}
        />,
      );
      expect(
        screen.getAllByRole("button", { name: "Update now" }),
      ).toHaveLength(1);
    });

    it("doesn't offer an update target this server can't run", () => {
      const available = makeAvailable([
        makeVersion("3.0.0", { compatible: false }),
        makeVersion("1.0.0"),
      ]);
      renderWithClient(
        <PluginVersionHistory
          available={available}
          installed={{ ...installed, update_available_version: "3.0.0" }}
        />,
      );
      expect(screen.queryByRole("button", { name: "Update now" })).toBeNull();
    });
  });
});
