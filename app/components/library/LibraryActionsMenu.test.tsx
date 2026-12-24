import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";

import { LibraryActionsMenu } from "./LibraryActionsMenu";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

describe("LibraryActionsMenu", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    setAuth({ permissions: ["books:read", "jobs:read", "jobs:write"] });
  });

  // Only Enrich books after an install names a plugin; the library's own
  // Scan for new metadata runs every automatic plugin.
  it("starts Scan for new metadata of the library without naming a plugin", async () => {
    const request = vi
      .spyOn(API, "request")
      .mockImplementation(async (method, path) => {
        if (path === "/user/libraries") return [{ id: 3, name: "Books" }];
        if (path === "/jobs" && method === "POST") {
          return { id: 1, type: "scan", status: "pending", data: {} };
        }
        return undefined;
      });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <LibraryActionsMenu libraryId={3} libraryName="Books" />
      </QueryClientProvider>,
    );

    await user.click(
      await screen.findByRole("button", { name: "Library actions" }),
    );
    await user.click(
      await screen.findByRole("menuitem", { name: "Scan for new metadata" }),
    );
    await user.click(await screen.findByRole("button", { name: "Start scan" }));

    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "POST",
        "/jobs",
        { type: "scan", library_id: 3, data: { scan_for_new_metadata: true } },
        null,
      ),
    );
  });
});
