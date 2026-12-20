import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Toaster } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { API, ShishoAPIError } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type { ListSkippedFilesResponse, SkippedFile } from "@/types";

import { SkippedFilesNotice } from "./SkippedFilesNotice";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const skipped = (overrides: Partial<SkippedFile> = {}): SkippedFile => ({
  id: 7,
  library_id: 1,
  library_name: "Comics",
  path: "Locked/skip-me.acsm",
  scope: "local",
  plugin_id: "picky",
  plugin_name: "Picky",
  outcome: "declined",
  reason: "It needs a key. Fill in the key in the plugin's settings.",
  attempted_at: new Date().toISOString(),
  ...overrides,
});

// Serves the library's skipped files from `files`, which a retry empties, as
// the server stops listing a file once it's tried again.
const serve = (files: SkippedFile[]) => {
  const current = [...files];
  return vi
    .spyOn(API, "request")
    .mockImplementation(async (method, path, _body, query) => {
      if (method === "POST" && String(path).endsWith("/retry")) {
        current.splice(0);
        return undefined;
      }
      const { limit = 50, offset = 0 } = (query ?? {}) as {
        limit?: number;
        offset?: number;
      };
      const response: ListSkippedFilesResponse = {
        items: current.slice(offset, offset + limit),
        total: current.length,
      };
      return response;
    });
};

const renderNotice = () => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <SkippedFilesNotice libraryId={1} />
      <Toaster />
    </QueryClientProvider>,
  );
};

describe("SkippedFilesNotice", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("shows nothing while no file is skipped", async () => {
    setAuth({ permissions: ["books:read"] });
    const request = serve([]);

    renderNotice();

    await vi.waitFor(() => expect(request).toHaveBeenCalled());
    expect(request).toHaveBeenCalledWith(
      "GET",
      "/libraries/1/skipped-files",
      null,
      { limit: 1 },
      expect.anything(),
    );
    // Let the response arrive, so the check isn't made before it.
    await act(() => vi.runAllTimersAsync());
    expect(screen.queryByText(/skipped/)).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "See why" }),
    ).not.toBeInTheDocument();
  });

  it("opens the list with each file's plugin and reason", async () => {
    setAuth({ permissions: ["books:read"] });
    const threeHoursAgo = new Date(
      Date.now() - 3 * 60 * 60 * 1000,
    ).toISOString();
    serve([
      skipped({ attempted_at: threeHoursAgo }),
      skipped({ id: 8, path: "quiet.acsm", reason: null }),
    ]);
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

    renderNotice();

    expect(
      await screen.findByText("2 files were skipped by plugins"),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "See why" }));

    const dialog = await screen.findByRole("dialog");
    expect(
      await within(dialog).findByText("Locked/skip-me.acsm"),
    ).toBeVisible();
    expect(
      within(dialog).getByText(
        "It needs a key. Fill in the key in the plugin's settings.",
      ),
    ).toBeVisible();
    expect(within(dialog).getAllByText(/Skipped by Picky/)).toHaveLength(2);
    // When the scan tried the file, to the hour.
    expect(
      within(dialog).getByText("Skipped by Picky · about 3 hours ago"),
    ).toBeVisible();
    // A plugin that gave no reason still gets a line.
    expect(
      within(dialog).getByText(
        "The plugin skipped this file without saying why.",
      ),
    ).toBeVisible();
  });

  it("says one file in the singular", async () => {
    setAuth({ permissions: ["books:read"] });
    serve([skipped()]);

    renderNotice();

    expect(
      await screen.findByText("1 file was skipped by a plugin"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("See which plugin skipped it and any reason it gave."),
    ).toBeInTheDocument();
  });

  it("offers Try again only to a role that can change libraries", async () => {
    setAuth({ permissions: ["books:read"] });
    serve([skipped()]);
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

    renderNotice();

    await user.click(await screen.findByRole("button", { name: "See why" }));
    const dialog = await screen.findByRole("dialog");
    await within(dialog).findByText("Locked/skip-me.acsm");
    expect(
      within(dialog).queryByRole("button", { name: /Try .* again/ }),
    ).not.toBeInTheDocument();
  });

  it("tries a file again and drops it from the list", async () => {
    setAuth({ permissions: ["books:read", "libraries:write"] });
    const request = serve([skipped()]);
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

    renderNotice();

    await user.click(await screen.findByRole("button", { name: "See why" }));
    const dialog = await screen.findByRole("dialog");
    await user.click(
      await within(dialog).findByRole("button", {
        name: "Try Locked/skip-me.acsm again",
      }),
    );

    expect(request).toHaveBeenCalledWith(
      "POST",
      "/libraries/1/skipped-files/7/retry",
    );
    expect(
      await screen.findByText(
        "skip-me.acsm will be offered to Picky the next time a scan runs it.",
      ),
    ).toBeInTheDocument();
    expect(
      await within(dialog).findByText("No files are skipped now."),
    ).toBeVisible();
    // The notice goes, as the library has no skipped files left.
    expect(
      screen.queryByRole("region", { name: /skipped by/ }),
    ).not.toBeInTheDocument();
  });

  it("drops a file the server no longer skips when trying it again finds that", async () => {
    setAuth({ permissions: ["books:read", "libraries:write"] });
    const request = serve([skipped()]);
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

    renderNotice();

    await user.click(await screen.findByRole("button", { name: "See why" }));
    const dialog = await screen.findByRole("dialog");
    const retry = await within(dialog).findByRole("button", {
      name: "Try Locked/skip-me.acsm again",
    });
    // The file was replaced since the list loaded: the server stops listing
    // it, and has nothing to try again.
    const listed = request.getMockImplementation()!;
    await listed("POST", "/libraries/1/skipped-files/7/retry");
    request.mockImplementation(async (method, path, body, query) => {
      if (method === "POST") {
        throw new ShishoAPIError("Skipped file not found.", "not_found", 404);
      }
      return listed(method, path, body, query);
    });
    await user.click(retry);

    expect(
      await within(dialog).findByText("No files are skipped now."),
    ).toBeVisible();
  });

  it("keeps each file pending until its own retry ends", async () => {
    setAuth({ permissions: ["books:read", "libraries:write"] });
    const files = [
      skipped({ id: 7, path: "a.acsm" }),
      skipped({ id: 8, path: "b.acsm" }),
    ];
    const finish = new Map<string, () => void>();
    vi.spyOn(API, "request").mockImplementation(async (method, path) => {
      if (method === "POST") {
        return new Promise<undefined>((resolve) => {
          finish.set(String(path), () => resolve(undefined));
        });
      }
      const response: ListSkippedFilesResponse = {
        items: files,
        total: files.length,
      };
      return response;
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

    renderNotice();

    await user.click(await screen.findByRole("button", { name: "See why" }));
    const dialog = await screen.findByRole("dialog");
    const retryA = await within(dialog).findByRole("button", {
      name: "Try a.acsm again",
    });
    const retryB = within(dialog).getByRole("button", {
      name: "Try b.acsm again",
    });
    await user.click(retryA);
    await user.click(retryB);
    expect(retryA).toBeDisabled();
    expect(retryB).toBeDisabled();

    await act(async () => {
      finish.get("/libraries/1/skipped-files/7/retry")?.();
    });
    expect(
      await screen.findByText(
        "a.acsm will be offered to Picky the next time a scan runs it.",
      ),
    ).toBeInTheDocument();
    expect(
      within(dialog).getByRole("button", { name: "Try a.acsm again" }),
    ).toBeEnabled();
    expect(
      within(dialog).getByRole("button", { name: "Try b.acsm again" }),
    ).toBeDisabled();
  });
});
