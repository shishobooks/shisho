import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
} from "@testing-library/react";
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
  pending: true,
  complete: false,
} as unknown as UploadResponse;

const doneUpload = {
  ...openUpload,
  books: [{ id: 5, status: "added" }],
  files: [{ id: 1, status: "added", upload_book_id: 5 }],
  pending: false,
  complete: true,
} as unknown as UploadResponse;

const renderButton = (
  current: UploadResponse | null,
  options: UploadOptionsResponse = off,
) => {
  const request = vi
    .spyOn(API, "request")
    .mockImplementation(async (_method, path) => {
      if (path === "/uploads/options") return options;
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
  return request;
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

  it("isn't offered before Shisho says uploading is on", async () => {
    vi.spyOn(API, "request").mockImplementation((_method, path) =>
      path === "/uploads/current"
        ? Promise.resolve(undefined)
        : new Promise(() => {}),
    );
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

  it("leads back to an Upload whose files were all taken out, not finishing it", async () => {
    const request = renderButton(
      {
        ...doneUpload,
        files: [{ id: 1, status: "removed", upload_book_id: 5 }],
        books: [{ id: 5, status: "removed" }],
        complete: false,
      } as unknown as UploadResponse,
      { disabled_reason: null, destinations: [] },
    );
    await flush();
    fireEvent.click(screen.getByRole("link", { name: "Continue upload" }));
    await flush();
    expect(request).not.toHaveBeenCalledWith(
      "POST",
      "/uploads/current/finish",
      expect.anything(),
    );
  });

  it("finishes an Upload that's done, so the page starts a new one", async () => {
    const request = renderButton(doneUpload, {
      disabled_reason: null,
      destinations: [],
    });
    await flush();
    fireEvent.click(screen.getByRole("link", { name: "Add books" }));
    await flush();
    expect(request).toHaveBeenCalledWith(
      "POST",
      "/uploads/current/finish",
      expect.objectContaining({ upload_id: 3 }),
    );
  });
});
