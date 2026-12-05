import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { toast, Toaster } from "sonner";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AuthProvider } from "@/components/contexts/Auth";

import { InstalledTab } from "./InstalledTab";

afterEach(() => {
  toast.dismiss();
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const renderWithScanResponse = (scanResponse: () => Response) => {
  vi.stubGlobal("__APP_VERSION__", "test");
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const path = String(input).split("?")[0];
    if (init?.method === "POST" && path === "/api/plugins/scan")
      return scanResponse();
    if (path === "/api/auth/status")
      return Response.json({ needs_setup: false, demo_mode: true });
    if (path === "/api/auth/me")
      return Response.json({
        id: 1,
        username: "admin",
        permissions: ["config:read", "config:write"],
        role_name: "admin",
      });
    return Response.json([]);
  });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const view = render(
    <QueryClientProvider client={client}>
      <AuthProvider>
        <MemoryRouter>
          <InstalledTab />
          <Toaster />
        </MemoryRouter>
      </AuthProvider>
    </QueryClientProvider>,
  );
  return { client, view };
};

describe("scanning for local plugins", () => {
  it("shows only the Demo Mode toast when the scan is rejected by Demo Mode", async () => {
    const { client, view } = renderWithScanResponse(() =>
      Response.json(
        {
          error: {
            code: "demo_mode",
            message: "This action is unavailable in the demo.",
          },
        },
        { status: 403 },
      ),
    );
    try {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      await user.click(
        await screen.findByRole("button", { name: "Scan for Local Plugins" }),
      );
      expect(
        await screen.findByText("This action is unavailable in the demo."),
      ).toBeInTheDocument();
      expect(
        screen.getAllByText("This action is unavailable in the demo."),
      ).toHaveLength(1);
      expect(screen.queryByText(/Failed to scan/)).not.toBeInTheDocument();
    } finally {
      view.unmount();
      client.clear();
    }
  });

  it("shows the caller's toast for an ordinary failure", async () => {
    const { client, view } = renderWithScanResponse(() =>
      Response.json(
        { error: { code: "internal", message: "disk on fire" } },
        { status: 500 },
      ),
    );
    try {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      await user.click(
        await screen.findByRole("button", { name: "Scan for Local Plugins" }),
      );
      // The toast carries the server's message (requestErrorMessage).
      expect(await screen.findByText("disk on fire")).toBeInTheDocument();
      expect(
        screen.queryByText("This action is unavailable in the demo."),
      ).not.toBeInTheDocument();
    } finally {
      view.unmount();
      client.clear();
    }
  });
});

describe("scan results", () => {
  it("says which local plugin directories were skipped and why", async () => {
    const { client, view } = renderWithScanResponse(() =>
      Response.json({
        discovered: [],
        skipped: [
          {
            directory: "both",
            reason:
              "inputConverter declares both targetType and targetTypes; use one",
          },
          { directory: "empty", reason: "no manifest.json" },
        ],
      }),
    );
    try {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      await user.click(
        await screen.findByRole("button", { name: "Scan for Local Plugins" }),
      );
      expect(
        await screen.findByText("Couldn't add 2 local plugins."),
      ).toBeInTheDocument();
      expect(
        screen.getByText(
          "both: inputConverter declares both targetType and targetTypes; use one",
        ),
      ).toBeInTheDocument();
      expect(screen.getByText("empty: no manifest.json")).toBeInTheDocument();
      expect(
        screen.queryByText("No new local plugins found."),
      ).not.toBeInTheDocument();
    } finally {
      view.unmount();
      client.clear();
    }
  });

  it("lists at most five skipped directories and counts the rest", async () => {
    const skipped = Array.from({ length: 7 }, (_, i) => ({
      directory: `dir${i}`,
      reason: "no manifest.json",
    }));
    const { client, view } = renderWithScanResponse(() =>
      Response.json({ discovered: [], skipped }),
    );
    try {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      await user.click(
        await screen.findByRole("button", { name: "Scan for Local Plugins" }),
      );
      expect(
        await screen.findByText("Couldn't add 7 local plugins."),
      ).toBeInTheDocument();
      expect(screen.getByText("dir4: no manifest.json")).toBeInTheDocument();
      expect(
        screen.queryByText("dir5: no manifest.json"),
      ).not.toBeInTheDocument();
      expect(
        screen.getByText("And 2 more, listed in the server log."),
      ).toBeInTheDocument();
    } finally {
      view.unmount();
      client.clear();
    }
  });

  it("refreshes the installed list when the scan fails", async () => {
    let installedCalls = 0;
    vi.stubGlobal("__APP_VERSION__", "test");
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const path = String(input).split("?")[0];
      if (init?.method === "POST" && path === "/api/plugins/scan")
        return Response.json(
          { error: { code: "internal", message: "disk on fire" } },
          { status: 500 },
        );
      if (path === "/api/plugins/installed") installedCalls += 1;
      if (path === "/api/auth/status")
        return Response.json({ needs_setup: false, demo_mode: false });
      if (path === "/api/auth/me")
        return Response.json({
          id: 1,
          username: "admin",
          permissions: ["config:read", "config:write"],
          role_name: "admin",
        });
      return Response.json([]);
    });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const view = render(
      <QueryClientProvider client={client}>
        <AuthProvider>
          <MemoryRouter>
            <InstalledTab />
            <Toaster />
          </MemoryRouter>
        </AuthProvider>
      </QueryClientProvider>,
    );
    try {
      const user = userEvent.setup();
      await user.click(
        await screen.findByRole("button", { name: "Scan for Local Plugins" }),
      );
      expect(await screen.findByText("disk on fire")).toBeInTheDocument();
      // Plugins saved before the scan failed still show up.
      await vi.waitFor(() => expect(installedCalls).toBe(2));
    } finally {
      view.unmount();
      client.clear();
    }
  });

  it("reports discovered and skipped plugins together", async () => {
    const { client, view } = renderWithScanResponse(() =>
      Response.json({
        discovered: [{ scope: "local", id: "good", name: "Good" }],
        skipped: [{ directory: "empty", reason: "no manifest.json" }],
      }),
    );
    try {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      await user.click(
        await screen.findByRole("button", { name: "Scan for Local Plugins" }),
      );
      expect(
        await screen.findByText("Discovered 1 new local plugin."),
      ).toBeInTheDocument();
      expect(
        await screen.findByText("Couldn't add 1 local plugin."),
      ).toBeInTheDocument();
      expect(screen.getByText("empty: no manifest.json")).toBeInTheDocument();
      expect(
        screen.queryByText("No new local plugins found."),
      ).not.toBeInTheDocument();
    } finally {
      view.unmount();
      client.clear();
    }
  });
});

describe("loading the installed plugins", () => {
  it("shows the fallback for a server fault and retries on request", async () => {
    vi.stubGlobal("__APP_VERSION__", "test");
    let installedCalls = 0;
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const path = String(input).split("?")[0];
      if (path === "/api/auth/status")
        return Response.json({ needs_setup: false, demo_mode: false });
      if (path === "/api/auth/me")
        return Response.json({
          id: 1,
          username: "admin",
          permissions: ["config:read", "config:write"],
          role_name: "admin",
        });
      if (path === "/api/plugins/installed") {
        installedCalls += 1;
        if (installedCalls === 1)
          return Response.json(
            {
              error: {
                code: "internal_server_error",
                message: "Internal Server Error",
              },
            },
            { status: 500 },
          );
      }
      return Response.json([]);
    });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const view = render(
      <QueryClientProvider client={client}>
        <AuthProvider>
          <MemoryRouter>
            <InstalledTab />
          </MemoryRouter>
        </AuthProvider>
      </QueryClientProvider>,
    );
    try {
      const alert = await screen.findByRole("alert");
      expect(alert).toHaveTextContent(/^Failed to load plugins/);
      expect(
        screen.queryByText(/Internal Server Error/),
      ).not.toBeInTheDocument();

      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Retry" }));

      expect(
        await screen.findByRole("heading", { name: "No plugins installed" }),
      ).toBeInTheDocument();
      expect(installedCalls).toBe(2);
    } finally {
      view.unmount();
      client.clear();
    }
  });
});

describe("capability badges", () => {
  it("come from the installed plugin, which no repository lists", async () => {
    vi.stubGlobal("__APP_VERSION__", "test");
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const path = String(input).split("?")[0];
      if (path === "/api/auth/status")
        return Response.json({ needs_setup: false, demo_mode: false });
      if (path === "/api/auth/me")
        return Response.json({
          id: 1,
          username: "admin",
          permissions: ["config:read", "config:write"],
          role_name: "admin",
        });
      if (path === "/api/plugins/installed")
        return Response.json([
          {
            auto_update: false,
            capabilities: {
              identifierTypes: [],
              metadataEnricher: {
                description: "",
                fields: ["title"],
                fileTypes: [],
              },
            },
            id: "direct",
            installed_at: "2024-01-01T00:00:00Z",
            name: "Direct Plugin",
            scope: "local",
            status: 0,
            version: "1.0.0",
          },
        ]);
      return Response.json([]);
    });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const view = render(
      <QueryClientProvider client={client}>
        <AuthProvider>
          <MemoryRouter>
            <InstalledTab />
          </MemoryRouter>
        </AuthProvider>
      </QueryClientProvider>,
    );
    try {
      expect(await screen.findByText("Direct Plugin")).toBeInTheDocument();
      expect(screen.getByText("Metadata enricher")).toBeInTheDocument();
    } finally {
      view.unmount();
      client.clear();
    }
  });
});
