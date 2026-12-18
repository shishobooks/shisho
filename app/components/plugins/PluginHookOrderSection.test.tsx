import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import { setAuth } from "@/testing/auth";
import { PluginStatusActive, type PluginResponse } from "@/types";

import { PluginHookOrderSection } from "./PluginHookOrderSection";

const useAllPluginOrders = vi.fn((hookTypes: string[]) =>
  hookTypes.map(() => ({ data: [] })),
);

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

vi.mock("@/hooks/queries/plugins", () => ({
  useAllPluginOrders: (hookTypes: string[]) => useAllPluginOrders(hookTypes),
}));

const installed: PluginResponse = {
  auto_update: false,
  capabilities: {
    identifierTypes: [],
    metadataEnricher: { description: "", fields: ["title"], fileTypes: [] },
  },
  id: "my-plugin",
  installed_at: "2024-01-01T00:00:00Z",
  name: "My Plugin",
  scope: "shisho",
  status: PluginStatusActive,
  version: "1.0.0",
};

describe("PluginHookOrderSection", () => {
  it("lists the hooks the installed plugin's own manifest declares", () => {
    render(
      <MemoryRouter>
        <PluginHookOrderSection installed={installed} />
      </MemoryRouter>,
    );
    expect(screen.getByText("Metadata enricher")).toBeInTheDocument();
    expect(screen.queryByText("File parser")).not.toBeInTheDocument();
    expect(useAllPluginOrders).toHaveBeenLastCalledWith(["metadataEnricher"]);
  });

  it("shows the plugin's place and mode once the order loads", () => {
    useAllPluginOrders.mockReturnValueOnce([
      {
        data: [
          { mode: "enabled", plugin_id: "other", scope: "shisho" },
          { mode: "enabled", plugin_id: "my-plugin", scope: "shisho" },
        ],
      },
    ] as never);
    render(
      <MemoryRouter>
        <PluginHookOrderSection installed={installed} />
      </MemoryRouter>,
    );
    expect(screen.getByText("#2 of 2")).toBeInTheDocument();
    expect(screen.getByText("Runs for every new file")).toBeInTheDocument();
  });

  it("doesn't say Not registered before the order loads", () => {
    useAllPluginOrders.mockReturnValueOnce([{ data: undefined }] as never);
    render(
      <MemoryRouter>
        <PluginHookOrderSection installed={installed} />
      </MemoryRouter>,
    );
    expect(screen.queryByText("Not registered")).not.toBeInTheDocument();
    expect(screen.getByText("Loading...")).toBeInTheDocument();
  });

  it("says when the order couldn't be loaded", () => {
    useAllPluginOrders.mockReturnValueOnce([
      { data: undefined, isError: true },
    ] as never);
    render(
      <MemoryRouter>
        <PluginHookOrderSection installed={installed} />
      </MemoryRouter>,
    );
    expect(screen.getByText("Couldn't load the order")).toBeInTheDocument();
  });

  it("offers to edit the order to a role that can change it", () => {
    setAuth({ permissions: ["config:read", "config:write"] });
    render(
      <MemoryRouter>
        <PluginHookOrderSection installed={installed} />
      </MemoryRouter>,
    );
    expect(
      screen.getByRole("link", { name: "Edit in advanced settings" }),
    ).toBeInTheDocument();
  });

  it("offers to view the order to a role that can't change it", () => {
    setAuth({ permissions: ["config:read"] });
    render(
      <MemoryRouter>
        <PluginHookOrderSection installed={installed} />
      </MemoryRouter>,
    );
    expect(
      screen.getByRole("link", { name: "View advanced settings" }),
    ).toBeInTheDocument();
  });
});
