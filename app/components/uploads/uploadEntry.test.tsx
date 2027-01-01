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

import {
  AddBooksButton,
  UploadDropTarget,
  UploadTracker,
} from "@/components/uploads/uploadEntry";
import { API } from "@/libraries/api";
import type { Transfer } from "@/libraries/uploadTransfers";
import { setAuth } from "@/testing/auth";
import type { UploadOptionsResponse, UploadResponse } from "@/types";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

// This tab's transfers, as the tracker sees them.
let sending: Transfer[] = [];
vi.mock("@/libraries/uploadTransfers", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/libraries/uploadTransfers")>()),
  useTransfers: () => sending,
}));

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

const renderWithUploads = (
  ui: React.ReactElement,
  options: UploadOptionsResponse = { disabled_reason: null, destinations: [] },
) => {
  vi.spyOn(API, "request").mockImplementation(async (_method, path) => {
    if (path === "/uploads/options") return options;
    return undefined;
  });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
};

// A drag of files from outside the page, as the browser sends it.
const fileDrag = (type: "dragover" | "drop") => {
  const event = new Event(type, { bubbles: true, cancelable: true });
  Object.defineProperty(event, "dataTransfer", {
    value: { types: ["Files"], items: [], dropEffect: "copy" },
  });
  return event;
};

describe("UploadDropTarget", () => {
  beforeEach(() => {
    vi.stubGlobal("__APP_VERSION__", "test");
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("ignores files dropped by a user who can't upload, so the browser doesn't open them", async () => {
    setAuth({ permissions: ["books:read"] });
    renderWithUploads(<UploadDropTarget libraryId={1} />);
    await flush();

    const over = fileDrag("dragover");
    window.dispatchEvent(over);
    expect(over.defaultPrevented).toBe(true);
    expect(
      (over as unknown as { dataTransfer: DataTransfer }).dataTransfer
        .dropEffect,
    ).toBe("none");
    const drop = fileDrag("drop");
    window.dispatchEvent(drop);
    expect(drop.defaultPrevented).toBe(true);
    expect(screen.queryByText("Drop to add books")).not.toBeInTheDocument();
  });

  it("ignores files dropped while uploading is off", async () => {
    setAuth({ permissions: ["uploads:write"] });
    renderWithUploads(<UploadDropTarget libraryId={1} />, off);
    await flush();

    const drop = fileDrag("drop");
    window.dispatchEvent(drop);
    expect(drop.defaultPrevented).toBe(true);
  });
});

describe("UploadTracker", () => {
  const transfer = (status: Transfer["status"]): Transfer => ({
    uploadFileId: 1,
    size: 100,
    sent: 40,
    status,
  });

  // Whether leaving the tab now asks the user first.
  const leavingWarns = () => {
    const event = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(event);
    return event.defaultPrevented;
  };

  beforeEach(() => {
    vi.stubGlobal("__APP_VERSION__", "test");
    setAuth({ permissions: ["uploads:write"] });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    sending = [];
  });

  it("warns before the tab is left only while files are being sent", async () => {
    sending = [transfer("sending"), transfer("queued")];
    renderWithUploads(<UploadTracker />);
    await flush();
    expect(leavingWarns()).toBe(true);
  });

  it.each(["sent", "failed", "out"] as const)(
    "doesn't warn once nothing would be lost (%s)",
    async (status) => {
      sending = [transfer(status)];
      renderWithUploads(<UploadTracker />);
      await flush();
      expect(leavingWarns()).toBe(false);
    },
  );
});
