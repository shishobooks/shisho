import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AddBooksButton } from "@/components/uploads/uploadEntry";
import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type { UploadOptionsResponse, UploadResponse } from "@/types";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const off: UploadOptionsResponse = {
  disabled_reason: "Uploading is turned off on this server.",
  destinations: [],
};

const openUpload = {
  id: 3,
  revision: 1,
  library_id: 1,
  library_path_id: 11,
  books: [],
  files: [{ id: 1, status: "waiting" }],
} as unknown as UploadResponse;

const renderButton = (current: UploadResponse | null) => {
  vi.spyOn(API, "request").mockImplementation(async (_method, path) => {
    if (path === "/uploads/options") return off;
    if (path === "/uploads/current") return current ?? undefined;
    return undefined;
  });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <AddBooksButton libraryId={1} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
};

const flush = () =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(50);
  });

describe("AddBooksButton", () => {
  beforeEach(() => {
    vi.stubGlobal("__APP_VERSION__", "test");
    setAuth({ permissions: ["uploads:write"] });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("isn't offered while uploading is off", async () => {
    renderButton(null);
    await flush();
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("still leads back to an open Upload while uploading is off", async () => {
    renderButton(openUpload);
    await flush();
    expect(
      screen.getByRole("link", { name: "Continue upload" }),
    ).toBeInTheDocument();
  });
});
