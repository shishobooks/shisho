import {
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  MemoryRouter,
  Route,
  Routes,
  useLocation,
  useNavigate,
} from "react-router-dom";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { QueryKey } from "@/hooks/queries/plugins";
import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";

import AdminPlugins from "./AdminPlugins";

beforeAll(() => {
  // @ts-expect-error - global defined by Vite
  globalThis.__APP_VERSION__ = "test";
});

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));
vi.mock("@/components/plugins/AdvancedOrderSection", () => ({
  AdvancedOrderSection: () => <div>Order Section Content</div>,
}));
vi.mock("@/components/plugins/AdvancedRepositoriesSection", async () => {
  const { Input } = await import("@/components/ui/input");
  return {
    AdvancedRepositoriesSection: () => (
      <>
        <div>Repositories Section Content</div>
        <Input aria-label="Repository draft" />
      </>
    ),
  };
});

const installed = {
  scope: "local",
  id: "sample",
  name: "Sample Plugin",
  version: "1.0.0",
  status: "active",
  enabled: true,
  capabilities: {},
};

describe("AdminPlugins with Config Read only", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    setAuth({ permissions: ["config:read"] });
  });

  it("lists installed plugins without management controls", async () => {
    const request = vi
      .spyOn(API, "request")
      .mockImplementation(async (_method, path) =>
        path === "/plugins/installed" ? [installed] : [],
      );
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });

    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={["/admin/plugins"]}>
          <AdminPlugins />
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByText("Sample Plugin")).toBeInTheDocument();
    expect(request.mock.calls.map((call) => call[1])).toContain(
      "/plugins/installed",
    );
    expect(
      screen.queryByRole("button", { name: "Scan for Local Plugins" }),
    ).toBeNull();
  });
});

const LocationProbe = () => {
  const location = useLocation();
  const navigate = useNavigate();
  return (
    <>
      <div data-testid="location">{location.pathname + location.search}</div>
      <button onClick={() => navigate(-1)} type="button">
        Browser Back
      </button>
    </>
  );
};

interface PageOptions {
  // What the installed list answers: the plugins, a failure, or a response
  // the test holds back.
  installed: (typeof installed)[] | Error | Promise<(typeof installed)[]>;
  // Installed plugins already cached from an earlier visit.
  cached?: (typeof installed)[];
}

// The last entry is the current URL; earlier ones are history Back reaches.
const renderPage = (
  { installed: response, cached }: PageOptions,
  ...entries: string[]
) => {
  vi.spyOn(API, "request").mockImplementation(async (_method, path) => {
    if (path !== "/plugins/installed") return [];
    if (response instanceof Error) throw response;
    return response;
  });
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  if (cached) queryClient.setQueryData([QueryKey.PluginsInstalled], cached);
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={entries} initialIndex={entries.length - 1}>
        <Routes>
          <Route element={<AdminPlugins />} path="/admin/plugins" />
          <Route element={<AdminPlugins />} path="/admin/plugins/discover" />
          <Route element={null} path="*" />
        </Routes>
        <LocationProbe />
      </MemoryRouter>
    </QueryClientProvider>,
  );
};

// One plugin is installed, so landing on Installed stays there.
const renderAt = (...entries: string[]) => {
  renderPage({ installed: [installed] }, ...entries);
};

const currentURL = () => screen.getByTestId("location").textContent;

describe("AdminPlugins advanced dialog deep link", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    setAuth({ permissions: ["config:read", "config:write"] });
  });

  it("opens on Repositories when the URL has ?advanced=repositories", async () => {
    renderAt("/admin/plugins?advanced=repositories");

    expect(
      await screen.findByRole("dialog", { name: "Advanced plugin settings" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Repositories" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(currentURL()).toBe("/admin/plugins?advanced=repositories");
  });

  it("falls back to the Order tab for an invalid section", async () => {
    renderAt("/admin/plugins?advanced=bogus");

    expect(
      await screen.findByRole("dialog", { name: "Advanced plugin settings" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Order" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  it("updates the URL param when switching tabs, keeping other params", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderAt("/admin/plugins?advanced=repositories&foo=bar");

    await user.click(await screen.findByRole("tab", { name: "Order" }));

    expect(screen.getByRole("tab", { name: "Order" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(currentURL()).toBe("/admin/plugins?advanced=order&foo=bar");
  });

  it("sets the param when opened from the gear button", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderAt("/admin/plugins/discover");

    await user.click(
      screen.getByRole("button", { name: "Advanced plugin settings" }),
    );

    expect(
      await screen.findByRole("dialog", { name: "Advanced plugin settings" }),
    ).toBeInTheDocument();
    expect(currentURL()).toBe("/admin/plugins/discover?advanced=order");
  });

  it("removes the param when the dialog closes, keeping other params", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderAt("/admin/plugins?foo=bar&advanced=order");

    await screen.findByRole("dialog", { name: "Advanced plugin settings" });
    await user.keyboard("{Escape}");

    expect(
      screen.queryByRole("dialog", { name: "Advanced plugin settings" }),
    ).not.toBeInTheDocument();
    expect(currentURL()).toBe("/admin/plugins?foo=bar");
  });

  it("switching tabs and closing replace the entry, so Back after closing does not reopen the dialog", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderAt("/admin", "/admin/plugins");

    await user.click(
      screen.getByRole("button", { name: "Advanced plugin settings" }),
    );
    await user.click(await screen.findByRole("tab", { name: "Repositories" }));
    expect(currentURL()).toBe("/admin/plugins?advanced=repositories");
    await user.keyboard("{Escape}");
    expect(currentURL()).toBe("/admin/plugins");

    await user.click(screen.getByRole("button", { name: "Browser Back" }));

    expect(currentURL()).toBe("/admin/plugins");
    expect(
      screen.queryByRole("dialog", { name: "Advanced plugin settings" }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Browser Back" }));

    expect(currentURL()).toBe("/admin");
  });

  it("closing a deep-linked dialog replaces its entry, so Back does not reopen it", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderAt("/admin", "/admin/plugins?advanced=repositories");

    await screen.findByRole("dialog", { name: "Advanced plugin settings" });
    await user.keyboard("{Escape}");
    expect(currentURL()).toBe("/admin/plugins");

    await user.click(screen.getByRole("button", { name: "Browser Back" }));

    expect(currentURL()).toBe("/admin");
  });
});

describe("AdminPlugins with nothing installed", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    setAuth({ permissions: ["config:read", "config:write"] });
  });

  it("sends a visit to Installed on to Discover, replacing the entry", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderPage({ installed: [] }, "/admin", "/admin/plugins");

    await waitFor(() => expect(currentURL()).toBe("/admin/plugins/discover"));
    expect(screen.getByRole("tab", { name: "Discover" })).toHaveAttribute(
      "aria-selected",
      "true",
    );

    await user.click(screen.getByRole("button", { name: "Browser Back" }));
    expect(currentURL()).toBe("/admin");
  });

  it("keeps the Advanced dialog open across the redirect", async () => {
    renderPage({ installed: [] }, "/admin/plugins?advanced=repositories");

    await waitFor(() =>
      expect(currentURL()).toBe(
        "/admin/plugins/discover?advanced=repositories",
      ),
    );
    expect(
      screen.getByRole("dialog", { name: "Advanced plugin settings" }),
    ).toBeInTheDocument();
  });

  it("shows the empty state when the admin picks the Installed tab", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderPage({ installed: [] }, "/admin/plugins/discover");

    await user.click(screen.getByRole("tab", { name: /Installed/ }));

    expect(
      await screen.findByRole("heading", { name: "No plugins installed" }),
    ).toBeInTheDocument();
    expect(currentURL()).toBe("/admin/plugins");

    // Opening the Advanced dialog from there does not bounce to Discover.
    await user.click(
      screen.getByRole("button", { name: "Advanced plugin settings" }),
    );
    await screen.findByRole("dialog", { name: "Advanced plugin settings" });
    await user.keyboard("{Escape}");
    expect(currentURL()).toBe("/admin/plugins");
    expect(
      screen.getByRole("heading", { name: "No plugins installed" }),
    ).toBeInTheDocument();
  });

  it("stays on Installed when the list fails to load", async () => {
    renderPage({ installed: new Error("boom") }, "/admin/plugins");

    expect(
      await screen.findByText("Failed to load plugins"),
    ).toBeInTheDocument();
    expect(currentURL()).toBe("/admin/plugins");
  });

  it("waits for a refetch before acting on an empty list cached earlier", async () => {
    renderPage({ cached: [], installed: [installed] }, "/admin/plugins");

    expect(await screen.findByText("Sample Plugin")).toBeInTheDocument();
    expect(currentURL()).toBe("/admin/plugins");
  });

  it("waits for a refetch paused while offline", async () => {
    onlineManager.setOnline(false);
    try {
      renderPage({ cached: [], installed: [installed] }, "/admin/plugins");
      await act(async () => {
        await vi.advanceTimersByTimeAsync(100);
      });
      expect(currentURL()).toBe("/admin/plugins");

      onlineManager.setOnline(true);
      expect(await screen.findByText("Sample Plugin")).toBeInTheDocument();
      expect(currentURL()).toBe("/admin/plugins");
    } finally {
      onlineManager.setOnline(true);
    }
  });

  it("shows a spinner, not the empty state, while it checks an empty list cached earlier", async () => {
    let answer!: (plugins: (typeof installed)[]) => void;
    renderPage(
      {
        cached: [],
        installed: new Promise((resolve) => (answer = resolve)),
      },
      "/admin/plugins",
    );

    expect(screen.getByRole("status")).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "No plugins installed" }),
    ).toBeNull();

    answer([]);
    await waitFor(() => expect(currentURL()).toBe("/admin/plugins/discover"));
  });

  it("keeps the Advanced dialog's draft across the redirect", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    let answer!: (plugins: (typeof installed)[]) => void;
    renderPage(
      { installed: new Promise((resolve) => (answer = resolve)) },
      "/admin/plugins?advanced=repositories",
    );

    await user.type(
      await screen.findByLabelText("Repository draft"),
      "https://example.com",
    );
    answer([]);

    await waitFor(() =>
      expect(currentURL()).toBe(
        "/admin/plugins/discover?advanced=repositories",
      ),
    );
    expect(screen.getByLabelText("Repository draft")).toHaveValue(
      "https://example.com",
    );
  });
});
