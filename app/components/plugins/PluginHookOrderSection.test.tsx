import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import { PluginStatusActive, type PluginResponse } from "@/types";

import { PluginHookOrderSection } from "./PluginHookOrderSection";

const useAllPluginOrders = vi.fn((hookTypes: string[]) =>
  hookTypes.map(() => ({ data: [] })),
);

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
});
