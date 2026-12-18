import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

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
  delete_originals: false,
  id: "my-plugin",
  installed_at: "2024-01-01T00:00:00Z",
  name: "My Plugin",
  scope: "shisho",
  status: PluginStatusActive,
  version: "1.0.0",
};

describe("PluginHookOrderSection", () => {
  beforeEach(() => {
    useAllPluginOrders.mockImplementation((hookTypes: string[]) =>
      hookTypes.map(() => ({ data: [] })),
    );
  });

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
    useAllPluginOrders.mockReturnValue([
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
    useAllPluginOrders.mockReturnValue([
      { data: undefined, error: null },
    ] as never);
    render(
      <MemoryRouter>
        <PluginHookOrderSection installed={installed} />
      </MemoryRouter>,
    );
    expect(screen.queryByText("Not registered")).not.toBeInTheDocument();
    expect(screen.getByRole("status")).toBeInTheDocument();
  });

  it("reports an order that couldn't be loaded, with Retry", () => {
    useAllPluginOrders.mockReturnValue([
      {
        data: undefined,
        error: new Error("boom"),
        isEnabled: true,
        isFetching: false,
        refetch: vi.fn(),
      },
    ] as never);
    render(
      <MemoryRouter>
        <PluginHookOrderSection installed={installed} />
      </MemoryRouter>,
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Failed to load plugin order",
    );
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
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
