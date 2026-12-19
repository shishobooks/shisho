import {
  keepPreviousData,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AvailablePlugin } from "@/hooks/queries/plugins";
import { API, ShishoAPIError } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type { PluginResponse, UnopenedFileCount } from "@/types";

import { UnopenedFilesNotice } from "./UnopenedFilesNotice";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

// Lets the answers render.
const settle = () =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(50);
  });

const createUser = () =>
  userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

const cbrConverter = (compatible = true): AvailablePlugin => ({
  scope: "shisho",
  id: "cbr-converter",
  name: "CBR Converter",
  overview: "",
  description: "",
  homepage: "",
  imageUrl: "",
  is_official: true,
  compatible,
  versions: [
    {
      version: "0.1.0",
      compatible,
      changelog: "",
      downloadUrl: "",
      manifestVersion: 1,
      minShishoVersion: "0.15.0",
      releaseDate: "2026-12-18",
      sha256: "",
      capabilities: {
        identifierTypes: [],
        inputConverter: {
          description: "",
          sourceTypes: ["cbr", "cbz"],
          mimeTypes: ["application/vnd.rar", "application/zip"],
          targetType: "cbz",
          replacesSource: true,
        },
      },
    },
  ],
});

interface Server {
  counts: UnopenedFileCount[];
  available: AvailablePlugin[] | Error;
  installed?: Partial<PluginResponse>[];
}

const serve = (server: Server) =>
  vi.spyOn(API, "request").mockImplementation(async (method, path) => {
    if (method === "POST" && path.endsWith("/dismiss")) {
      const parts = path.split("/");
      const extension = parts[parts.length - 2];
      server.counts = server.counts.filter((c) => c.extension !== extension);
      return undefined;
    }
    if (path === "/libraries/1/unopened-files") return server.counts;
    // Another library's counts never answer.
    if (path === "/libraries/2/unopened-files") return new Promise(() => {});
    if (path === "/plugins/available") {
      if (server.available instanceof Error) throw server.available;
      return server.available;
    }
    if (path === "/plugins/installed") return server.installed ?? [];
    throw new Error(`unexpected request ${method} ${path}`);
  });

const notice = (libraryId: number) => (
  <MemoryRouter>
    <UnopenedFilesNotice libraryId={libraryId} />
  </MemoryRouter>
);

// Keeps the previous answer while the next loads, as the app's client does.
const renderNotice = (libraryId = 1) => {
  const client = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        placeholderData: keepPreviousData,
        refetchOnMount: "always",
        staleTime: Infinity,
      },
    },
  });
  const view = render(
    <QueryClientProvider client={client}>
      {notice(libraryId)}
    </QueryClientProvider>,
  );
  return {
    ...view,
    // Leaves the library page and comes back later.
    comeBack: () => {
      view.unmount();
      render(
        <QueryClientProvider client={client}>
          {notice(libraryId)}
        </QueryClientProvider>,
      );
    },
    showLibrary: (libraryId: number) =>
      view.rerender(
        <QueryClientProvider client={client}>
          {notice(libraryId)}
        </QueryClientProvider>,
      ),
  };
};

const ADMIN = ["config:read", "config:write", "books:read"] as const;

describe("UnopenedFilesNotice", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    setAuth({ permissions: [...ADMIN] });
  });

  it("says how many files need a plugin and links to it", async () => {
    serve({
      counts: [
        { extension: "cbr", file_count: 12 },
        { extension: "txt", file_count: 3 },
      ],
      available: [cbrConverter()],
    });

    renderNotice();

    const notice = await screen.findByRole("region", {
      name: "12 CBR files need a plugin to read",
    });
    expect(notice).toHaveTextContent("CBR Converter can open them.");
    expect(
      within(notice).getByRole("link", { name: "View CBR Converter" }),
    ).toHaveAttribute("href", "/admin/plugins/shisho/cbr-converter");
    expect(screen.queryByText(/TXT/)).toBeNull();
  });

  it("counts only the files a converter reads, for files whose contents aren't their type", async () => {
    serve({
      counts: [
        { extension: "cbz", mime_type: "application/vnd.rar", file_count: 2 },
        // A damaged CBZ no plugin reads.
        { extension: "cbz", mime_type: "text/plain", file_count: 5 },
      ],
      available: [cbrConverter()],
    });

    renderNotice();

    expect(
      await screen.findByRole("region", {
        name: "2 CBZ files need a plugin to read",
      }),
    ).toHaveTextContent("CBR Converter can open them.");
  });

  it("names one file in the singular", async () => {
    serve({
      counts: [{ extension: "cbr", file_count: 1 }],
      available: [cbrConverter()],
    });

    renderNotice();

    expect(
      await screen.findByRole("region", {
        name: "1 CBR file needs a plugin to read",
      }),
    ).toHaveTextContent("CBR Converter can open it.");
  });

  it("goes away once the plugin is installed", async () => {
    const request = serve({
      counts: [{ extension: "cbr", file_count: 12 }],
      available: [cbrConverter()],
      installed: [{ scope: "shisho", id: "cbr-converter" }],
    });

    renderNotice();

    // The counts, the index, and the installed plugins have all answered.
    await vi.waitFor(() => expect(request).toHaveBeenCalledTimes(3));
    await settle();
    expect(screen.queryByRole("region")).toBeNull();
  });

  it("doesn't ask the plugin repositories when the library has no files Shisho can't open", async () => {
    const request = serve({ counts: [], available: [cbrConverter()] });

    renderNotice();

    await vi.waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "GET",
        "/libraries/1/unopened-files",
        null,
        null,
        expect.anything(),
      ),
    );
    await settle();
    expect(
      request.mock.calls.filter(([, path]) => path === "/plugins/available"),
    ).toEqual([]);
  });

  it("doesn't show another library's notices while this one's load", async () => {
    serve({
      counts: [{ extension: "cbr", file_count: 12 }],
      available: [cbrConverter()],
    });
    const { showLibrary } = renderNotice();
    await screen.findByRole("region", {
      name: "12 CBR files need a plugin to read",
    });

    showLibrary(2);
    await settle();

    expect(screen.queryByRole("region")).toBeNull();
  });

  it("shows nothing when the plugin index can't be reached", async () => {
    const request = serve({
      counts: [{ extension: "cbr", file_count: 12 }],
      available: new ShishoAPIError("Bad gateway", "upstream_error", 502),
    });

    renderNotice();

    // The counts, the index, and the installed plugins have all answered.
    await vi.waitFor(() => expect(request).toHaveBeenCalledTimes(3));
    await settle();
    expect(screen.queryByRole("region")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("shows the notice once the plugin repository answers again", async () => {
    // An unreachable repository leaves its plugins out of the index.
    const server: Server = {
      counts: [{ extension: "cbr", file_count: 12 }],
      available: [],
    };
    serve(server);
    const { comeBack } = renderNotice();
    await settle();
    expect(screen.queryByRole("region")).toBeNull();

    server.available = [cbrConverter()];
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15 * 60 * 1000);
    });
    comeBack();

    expect(
      await screen.findByRole("region", {
        name: "12 CBR files need a plugin to read",
      }),
    ).toBeInTheDocument();
  });

  it("shows nothing for a plugin this version of Shisho can't install", async () => {
    const request = serve({
      counts: [{ extension: "cbr", file_count: 12 }],
      available: [cbrConverter(false)],
    });

    renderNotice();

    await vi.waitFor(() => expect(request).toHaveBeenCalledTimes(3));
    await settle();
    expect(screen.queryByRole("region")).toBeNull();
  });

  it("gives one notice for every type a plugin opens, dismissed together", async () => {
    const request = serve({
      counts: [
        { extension: "cbr", file_count: 12 },
        { extension: "cbz", mime_type: "application/vnd.rar", file_count: 2 },
      ],
      available: [cbrConverter()],
    });
    const user = createUser();
    renderNotice();

    const notice = await screen.findByRole("region", {
      name: "12 CBR files and 2 CBZ files need a plugin to read",
    });
    expect(notice).toHaveTextContent("CBR Converter can open them.");
    expect(screen.getAllByRole("region")).toHaveLength(1);
    expect(screen.getAllByRole("link")).toHaveLength(1);

    await user.click(
      within(notice).getByRole("button", {
        name: "Dismiss the notice about CBR and CBZ files",
      }),
    );

    await vi.waitFor(() => expect(screen.queryByRole("region")).toBeNull());
    for (const extension of ["cbr", "cbz"]) {
      expect(request).toHaveBeenCalledWith(
        "POST",
        `/libraries/1/unopened-files/${extension}/dismiss`,
      );
    }
  });

  it("is dismissed for that extension", async () => {
    const request = serve({
      counts: [
        { extension: "cb7", file_count: 2 },
        { extension: "cbr", file_count: 12 },
      ],
      available: [
        cbrConverter(),
        {
          ...cbrConverter(),
          id: "cb7-converter",
          name: "CB7 Converter",
          versions: cbrConverter().versions.map((v) => ({
            ...v,
            capabilities: {
              identifierTypes: [],
              inputConverter: {
                description: "",
                sourceTypes: ["cb7"],
                mimeTypes: [],
                targetType: "cbz",
              },
            },
          })),
        },
      ],
    });
    const user = createUser();
    renderNotice();
    const notice = await screen.findByRole("region", {
      name: "12 CBR files need a plugin to read",
    });

    await user.click(
      within(notice).getByRole("button", {
        name: "Dismiss the notice about CBR files",
      }),
    );

    expect(request).toHaveBeenCalledWith(
      "POST",
      "/libraries/1/unopened-files/cbr/dismiss",
    );
    await vi.waitFor(() =>
      expect(
        screen.queryByRole("region", {
          name: "12 CBR files need a plugin to read",
        }),
      ).toBeNull(),
    );
    expect(
      screen.getByRole("region", { name: "2 CB7 files need a plugin to read" }),
    ).toBeInTheDocument();
  });

  it("asks nothing of a user who can't install plugins", async () => {
    setAuth({ permissions: ["config:read", "books:read"] });
    const request = serve({
      counts: [{ extension: "cbr", file_count: 12 }],
      available: [cbrConverter()],
    });

    renderNotice();

    expect(
      request.mock.calls.filter(([, path]) => path.includes("unopened-files")),
    ).toEqual([]);
    expect(screen.queryByRole("region")).toBeNull();
  });

  it("asks nothing in Demo Mode, where the routes don't exist", async () => {
    setAuth({ permissions: [...ADMIN], demoMode: true });
    const request = serve({
      counts: [{ extension: "cbr", file_count: 12 }],
      available: [cbrConverter()],
    });

    renderNotice();

    expect(request).not.toHaveBeenCalled();
    expect(screen.queryByRole("region")).toBeNull();
  });
});
