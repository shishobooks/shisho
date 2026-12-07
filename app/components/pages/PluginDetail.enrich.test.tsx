import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeAll, describe, expect, it, vi } from "vitest";

import { ALL_PERMISSIONS, setAuth } from "@/testing/auth";
import { PluginStatusActive } from "@/types";

import { PluginDetail } from "./PluginDetail";

// After installing a metadata enricher, the page offers Scan for new
// metadata, a job that covers every library, so only a user with access to
// every library sees the offer.

beforeAll(() => {
  // @ts-expect-error - global defined by Vite
  globalThis.__APP_VERSION__ = "test";
});

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

vi.mock("@/hooks/useUnsavedChanges", () => ({
  useUnsavedChanges: () => ({
    cancelNavigation: vi.fn(),
    proceedNavigation: vi.fn(),
    showBlockerDialog: false,
  }),
}));

const enricherCapabilities = {
  metadataEnricher: { description: "", fields: ["title"], fileTypes: ["epub"] },
};

vi.mock("@/hooks/queries/plugins", () => ({
  usePluginsInstalled: () => ({ data: [], isLoading: false, isError: false }),
  usePluginsAvailable: () => ({
    data: [
      {
        compatible: true,
        description: "",
        homepage: "",
        id: "example",
        imageUrl: "",
        is_official: false,
        name: "Example Enricher",
        overview: "",
        scope: "shisho",
        versions: [
          {
            capabilities: enricherCapabilities,
            compatible: true,
            version: "1.0.0",
          },
        ],
      },
    ],
    isLoading: false,
    isError: false,
  }),
  useUpdatePlugin: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useUpdatePluginVersion: () => ({
    mutateAsync: vi.fn(),
    isPending: false,
    mutate: vi.fn(),
  }),
  useInstallPlugin: () => ({
    isPending: false,
    mutate: (
      _variables: unknown,
      options: { onSuccess: (installed: unknown) => void },
    ) =>
      options.onSuccess({
        capabilities: enricherCapabilities,
        status: PluginStatusActive,
      }),
  }),
  usePluginRepositories: () => ({ data: [] }),
}));

vi.mock("@/hooks/queries/books", () => ({
  useBooks: () => ({
    data: { items: [], total: 5 },
    isFetching: false,
    isSuccess: true,
  }),
}));

vi.mock("@/hooks/queries/jobs", () => ({
  scanForNewMetadataPayload: () => ({}),
  useCreateJob: () => ({ isPending: false, mutate: vi.fn() }),
}));

const installEnricher = async () => {
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/admin/plugins/shisho/example"]}>
        <Routes>
          <Route element={<PluginDetail />} path="/admin/plugins/:scope/:id" />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  await user.click(screen.getByRole("button", { name: "Install" }));
  await user.click(
    await screen.findByRole("button", { name: "Install Plugin" }),
  );
};

describe("PluginDetail Enrich books offer", () => {
  it("offers it to a user with access to every library", async () => {
    setAuth({ permissions: ALL_PERMISSIONS });

    await installEnricher();

    expect(
      await screen.findByRole("button", { name: "Enrich books" }),
    ).toBeInTheDocument();
  });

  it("doesn't offer it to a user with access to only some libraries", async () => {
    setAuth({ permissions: ALL_PERMISSIONS, user: { library_access: [1] } });

    await installEnricher();

    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Install Plugin" }),
      ).toBeNull(),
    );
    expect(screen.queryByRole("button", { name: "Enrich books" })).toBeNull();
  });
});
