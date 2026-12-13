import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type {
  ListSkippedFilesResponse,
  PluginResponse,
  SkippedFile,
} from "@/types";

import { PluginSkippedFilesSection } from "./PluginSkippedFilesSection";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const converter = {
  scope: "local",
  id: "picky",
  name: "Picky",
  capabilities: {
    inputConverter: { sourceTypes: ["acsm"], targetType: "epub" },
  },
} as unknown as PluginResponse;

const skipped: SkippedFile = {
  id: 7,
  library_id: 2,
  library_name: "Comics",
  path: "Locked/skip-me.acsm",
  scope: "local",
  plugin_id: "picky",
  plugin_name: "Picky",
  outcome: "timed_out",
  reason: "The plugin ran out of time 3 times in a row.",
  attempted_at: new Date().toISOString(),
};

const serve = (items: SkippedFile[]) =>
  vi.spyOn(API, "request").mockImplementation(async () => {
    const response: ListSkippedFilesResponse = { items, total: items.length };
    return response;
  });

const renderSection = (plugin: PluginResponse) => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <PluginSkippedFilesSection installed={plugin} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
};

describe("PluginSkippedFilesSection", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("lists the files the converter skipped, with each library", async () => {
    setAuth({ permissions: ["config:read", "libraries:write"] });
    const request = serve([skipped]);

    renderSection(converter);

    const section = await screen.findByRole("region", {
      name: "Skipped files",
    });
    expect(
      await within(section).findByText("Locked/skip-me.acsm"),
    ).toBeVisible();
    expect(within(section).getByText(/In Comics/)).toBeVisible();
    expect(
      within(section).getByText("The plugin ran out of time 3 times in a row."),
    ).toBeVisible();
    expect(
      within(section).getByRole("button", {
        name: "Try Locked/skip-me.acsm again",
      }),
    ).toBeVisible();
    expect(request).toHaveBeenCalledWith(
      "GET",
      "/plugins/installed/local/picky/skipped-files",
      null,
      { limit: 25, offset: 0 },
      expect.anything(),
    );
  });

  it("hides Try again from a role that can't change libraries", async () => {
    setAuth({ permissions: ["config:read", "books:read"] });
    serve([skipped]);

    renderSection(converter);

    const section = await screen.findByRole("region", {
      name: "Skipped files",
    });
    await within(section).findByText("Locked/skip-me.acsm");
    expect(within(section).queryByRole("button")).not.toBeInTheDocument();
  });

  it("is hidden while the converter has skipped nothing", async () => {
    setAuth({ permissions: ["config:read"] });
    const request = serve([]);

    renderSection(converter);

    await vi.waitFor(() => expect(request).toHaveBeenCalled());
    // Let the response arrive, so the check isn't made before it.
    await act(() => vi.runAllTimersAsync());
    expect(
      screen.queryByRole("region", { name: "Skipped files" }),
    ).not.toBeInTheDocument();
  });

  it("asks nothing for a plugin that isn't an input converter", async () => {
    setAuth({ permissions: ["config:read"] });
    const request = serve([skipped]);

    renderSection({ ...converter, capabilities: {} } as PluginResponse);

    // Give a request time to go out.
    await act(() => vi.runAllTimersAsync());
    expect(request).not.toHaveBeenCalled();
    expect(screen.queryByText("Skipped files")).not.toBeInTheDocument();
  });
});
