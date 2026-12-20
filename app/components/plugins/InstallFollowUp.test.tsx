import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { PluginDetail } from "@/components/pages/PluginDetail";
import { QueryKey as LibrariesQueryKey } from "@/hooks/queries/libraries";
import type {
  AvailablePlugin,
  PluginCapabilities,
} from "@/hooks/queries/plugins";
import { API, ShishoAPIError } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import {
  PluginStatusActive,
  PluginStatusMalfunctioned,
  type PluginStatus,
} from "@/types";
import type { Permission } from "@/utils/permissions";

import { DiscoverTab } from "./DiscoverTab";

// After installing a plugin that opens new file types, the plugins page
// offers to scan the libraries so those files come in as books, and the
// install dialog asks first whether Shisho deletes the originals a
// converter replaces.

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

vi.mock("@/hooks/useUnsavedChanges", () => ({
  useUnsavedChanges: () => ({
    cancelNavigation: vi.fn(),
    proceedNavigation: vi.fn(),
    showBlockerDialog: false,
  }),
}));

vi.mock("sonner", () => ({
  toast: Object.assign(vi.fn(), {
    success: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
  }),
}));

const ADMIN: Permission[] = [
  "config:read",
  "config:write",
  "books:read",
  "libraries:read",
  "jobs:read",
  "jobs:write",
];

const cbrConverter: PluginCapabilities = {
  identifierTypes: [],
  inputConverter: {
    description: "",
    mimeTypes: ["application/vnd.rar"],
    sourceTypes: ["cbr"],
    targetType: "cbz",
    replacesSource: true,
  },
};

const mobiConverter: PluginCapabilities = {
  identifierTypes: [],
  inputConverter: {
    description: "",
    mimeTypes: [],
    sourceTypes: ["mobi"],
    targetType: "epub",
  },
};

const fb2Parser: PluginCapabilities = {
  identifierTypes: [],
  fileParser: { description: "", types: ["fb2"], mimeTypes: [] },
};

const enricher: PluginCapabilities = {
  identifierTypes: [],
  metadataEnricher: { description: "", fields: ["title"], fileTypes: [] },
};

const plugin = (capabilities: PluginCapabilities): AvailablePlugin => ({
  compatible: true,
  description: "",
  homepage: "",
  id: "cbr-converter",
  imageUrl: "",
  is_official: true,
  name: "CBR Converter",
  overview: "",
  scope: "shisho",
  versions: [
    {
      capabilities,
      changelog: "",
      compatible: true,
      downloadUrl: "",
      manifestVersion: 1,
      minShishoVersion: "0.1.0",
      releaseDate: "2026-12-01",
      sha256: "",
      version: "1.0.0",
    },
  ],
});

interface Server {
  available: AvailablePlugin;
  libraries?: number;
  installedStatus?: PluginStatus;
  failUpdate?: boolean;
  failInstall?: boolean;
  /** Holds the save of the setting until it resolves. */
  holdUpdate?: Promise<void>;
  /** Hold the install, the library count and the job until they resolve. */
  holdInstall?: Promise<void>;
  holdLibraries?: Promise<void>;
  holdJob?: Promise<void>;
  /** Every write, in order. */
  writes: { method: string; path: string; body: unknown }[];
}

const stubServer = (server: Server) =>
  vi.spyOn(API, "request").mockImplementation(async (method, path, body) => {
    if (method !== "GET") server.writes.push({ method, path, body });
    if (path === "/plugins/available") return [server.available];
    if (path === "/plugins/installed" && method === "GET") return [];
    if (path === "/plugins/installed" && method === "POST") {
      await server.holdInstall;
      if (server.failInstall) {
        throw new ShishoAPIError("The download failed.", "bad_gateway", 502);
      }
      return {
        capabilities: server.available.versions[0]?.capabilities,
        scope: server.available.scope,
        id: server.available.id,
        name: server.available.name,
        status: server.installedStatus ?? PluginStatusActive,
      };
    }
    if (method === "PATCH" && path.startsWith("/plugins/installed/")) {
      await server.holdUpdate;
      if (server.failUpdate) {
        throw new ShishoAPIError("The database is locked.", "conflict", 409);
      }
      return undefined;
    }
    if (path === "/plugins/repositories") return [];
    if (path === "/user/libraries") {
      await server.holdLibraries;
      return Array.from({ length: server.libraries ?? 1 }, (_, i) => ({
        id: i + 1,
      }));
    }
    if (path === "/books") return { items: [], total: 40 };
    if (path === "/jobs" && method === "POST") {
      await server.holdJob;
      return { id: 1, type: "scan", status: "pending", data: {} };
    }
    return undefined;
  });

const flush = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 50));
  });

const client = () =>
  new QueryClient({ defaultOptions: { queries: { retry: false } } });

const renderDiscover = (queryClient = client()) =>
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <DiscoverTab canWrite />
      </MemoryRouter>
    </QueryClientProvider>,
  );

const renderPluginPage = () =>
  render(
    <QueryClientProvider client={client()}>
      <MemoryRouter initialEntries={["/admin/plugins/shisho/cbr-converter"]}>
        <Routes>
          <Route element={<PluginDetail />} path="/admin/plugins/:scope/:id" />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );

const openInstallDialog = async (user: ReturnType<typeof userEvent.setup>) => {
  await user.click(await screen.findByRole("button", { name: "Install" }));
  return screen.findByRole("dialog", { name: "Install CBR Converter?" });
};

const confirmInstall = async (user: ReturnType<typeof userEvent.setup>) => {
  await user.click(screen.getByRole("button", { name: "Install Plugin" }));
  await flush();
};

/** A promise and the function that resolves it. */
const held = () => {
  let release = () => {};
  const promise = new Promise<void>((resolve) => (release = resolve));
  return { promise, release };
};

const newUser = () =>
  userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

const scanPrompt = () =>
  screen.queryByRole("dialog", { name: "Scan your libraries now?" });

describe("Scan after installing a plugin that opens new file types", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.mocked(toast.success).mockClear();
    vi.mocked(toast.error).mockClear();
    setAuth({ permissions: ADMIN });
  });

  it("offers a scan of every library, and starts a regular one", async () => {
    const server: Server = { available: plugin(mobiConverter), writes: [] };
    stubServer(server);
    const user = newUser();
    renderDiscover();
    await openInstallDialog(user);
    await confirmInstall(user);

    const prompt = await screen.findByRole("dialog", {
      name: "Scan your libraries now?",
    });
    expect(prompt).toHaveTextContent(
      "CBR Converter opens files Shisho can't open on its own.",
    );
    await user.click(within(prompt).getByRole("button", { name: "Scan now" }));
    await flush();

    expect(server.writes).toContainEqual({
      method: "POST",
      path: "/jobs",
      body: { type: "scan", data: {} },
    });
    expect(scanPrompt()).toBeNull();
  });

  it("starts nothing when the admin declines", async () => {
    const server: Server = { available: plugin(fb2Parser), writes: [] };
    stubServer(server);
    const user = newUser();
    renderDiscover();
    await openInstallDialog(user);
    await confirmInstall(user);

    const prompt = await screen.findByRole("dialog", {
      name: "Scan your libraries now?",
    });
    await user.click(within(prompt).getByRole("button", { name: "Not now" }));
    await flush();

    expect(server.writes.some((w) => w.path === "/jobs")).toBe(false);
    expect(scanPrompt()).toBeNull();
  });

  it("doesn't offer a scan without a library, for a metadata enricher, or when the plugin couldn't start", async () => {
    for (const server of [
      { available: plugin(mobiConverter), libraries: 0, writes: [] },
      { available: plugin(enricher), writes: [] },
      {
        available: plugin(mobiConverter),
        installedStatus: PluginStatusMalfunctioned,
        writes: [],
      },
    ] satisfies Server[]) {
      vi.restoreAllMocks();
      stubServer(server);
      const user = newUser();
      const { unmount } = renderDiscover();
      await openInstallDialog(user);
      await confirmInstall(user);

      expect(scanPrompt()).toBeNull();
      unmount();
    }
  });

  it("doesn't offer a scan to a role that can't start one", async () => {
    setAuth({ permissions: ["config:read", "config:write", "books:read"] });
    stubServer({ available: plugin(mobiConverter), writes: [] });
    const user = newUser();
    renderDiscover();
    await openInstallDialog(user);
    await confirmInstall(user);

    expect(scanPrompt()).toBeNull();
  });

  it("counts the libraries for a role that can't list them in admin", async () => {
    const jobsOnly: Permission[] = [
      "config:read",
      "config:write",
      "jobs:read",
      "jobs:write",
    ];
    for (const libraries of [0, 1]) {
      vi.restoreAllMocks();
      setAuth({ permissions: jobsOnly });
      stubServer({ available: plugin(mobiConverter), libraries, writes: [] });
      const user = newUser();
      const { unmount } = renderDiscover();
      await openInstallDialog(user);
      await confirmInstall(user);

      expect(scanPrompt() !== null).toBe(libraries > 0);
      unmount();
    }
  });

  it("decides from a fresh count, not a cached failure", async () => {
    const libraries = held();
    stubServer({
      available: plugin(mobiConverter),
      holdLibraries: libraries.promise,
      libraries: 0,
      writes: [],
    });
    const queryClient = client();
    // The libraries were listed empty, then a refresh failed.
    queryClient.setQueryData([LibrariesQueryKey.UserLibraries], []);
    await queryClient.prefetchQuery({
      queryKey: [LibrariesQueryKey.UserLibraries],
      queryFn: () => Promise.reject(new Error("offline")),
    });
    const user = newUser();
    renderDiscover(queryClient);
    await openInstallDialog(user);
    await confirmInstall(user);
    expect(scanPrompt()).toBeNull();

    await act(async () => libraries.release());
    await flush();
    expect(scanPrompt()).toBeNull();
  });

  it("stays open while the scan starts", async () => {
    const job = held();
    stubServer({
      available: plugin(mobiConverter),
      holdJob: job.promise,
      writes: [],
    });
    const user = newUser();
    renderDiscover();
    await openInstallDialog(user);
    await confirmInstall(user);
    const prompt = await screen.findByRole("dialog", {
      name: "Scan your libraries now?",
    });
    await user.click(within(prompt).getByRole("button", { name: "Scan now" }));
    await user.keyboard("{Escape}");
    expect(scanPrompt()).not.toBeNull();

    await act(async () => job.release());
    await flush();
    expect(scanPrompt()).toBeNull();
  });

  it("also offers it after installing from the plugin's page", async () => {
    stubServer({ available: plugin(mobiConverter), writes: [] });
    const user = newUser();
    renderPluginPage();
    await openInstallDialog(user);
    await confirmInstall(user);

    expect(
      await screen.findByRole("dialog", { name: "Scan your libraries now?" }),
    ).toBeInTheDocument();
  });
});

describe("Delete originals after converting, when installing", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.mocked(toast.error).mockClear();
    setAuth({ permissions: ADMIN });
  });

  const deleteOriginals = (dialog: HTMLElement) =>
    within(dialog).queryByRole("checkbox", {
      name: "Delete originals after converting",
    });

  it("is offered, unticked, only for a converter whose copies can replace the originals", async () => {
    stubServer({ available: plugin(cbrConverter), writes: [] });
    const user = newUser();
    const { unmount } = renderDiscover();
    const dialog = await openInstallDialog(user);
    expect(deleteOriginals(dialog)).not.toBeChecked();
    expect(dialog).toHaveTextContent(/deleted originals can't be recovered/i);
    unmount();

    vi.restoreAllMocks();
    stubServer({ available: plugin(mobiConverter), writes: [] });
    renderDiscover();
    expect(deleteOriginals(await openInstallDialog(user))).toBeNull();
  });

  it("is saved after the install and before the scan is offered", async () => {
    const save = held();
    const server: Server = {
      available: plugin(cbrConverter),
      holdUpdate: save.promise,
      writes: [],
    };
    stubServer(server);
    const user = newUser();
    renderPluginPage();
    const dialog = await openInstallDialog(user);
    await user.click(deleteOriginals(dialog)!);
    await confirmInstall(user);

    // While the setting saves, the choice is locked and no scan is offered.
    expect(deleteOriginals(dialog)).toBeDisabled();
    expect(scanPrompt()).toBeNull();
    await act(async () => save.release());
    await flush();

    const prompt = await screen.findByRole("dialog", {
      name: "Scan your libraries now?",
    });
    await user.click(within(prompt).getByRole("button", { name: "Scan now" }));
    await flush();

    expect(server.writes.map((w) => [w.method, w.path, w.body])).toEqual([
      [
        "POST",
        "/plugins/installed",
        expect.objectContaining({ id: "cbr-converter" }),
      ],
      [
        "PATCH",
        "/plugins/installed/shisho/cbr-converter",
        { delete_originals: true },
      ],
      ["POST", "/jobs", { type: "scan", data: {} }],
    ]);
  });

  it("says the scan deletes originals once it's turned on", async () => {
    stubServer({ available: plugin(cbrConverter), writes: [] });
    const user = newUser();
    renderDiscover();
    await user.click(deleteOriginals(await openInstallDialog(user))!);
    await confirmInstall(user);

    expect(
      await screen.findByRole("dialog", { name: "Scan your libraries now?" }),
    ).toHaveTextContent(
      "Otherwise they come in with the next scan. Either way, each original is deleted once its copy is imported.",
    );
  });

  it("keeps the dialog open while installing", async () => {
    const install = held();
    stubServer({
      available: plugin(cbrConverter),
      holdInstall: install.promise,
      writes: [],
    });
    const user = newUser();
    renderDiscover();
    const dialog = await openInstallDialog(user);
    await confirmInstall(user);
    await user.keyboard("{Escape}");
    expect(dialog).toBeInTheDocument();

    await act(async () => install.release());
    await flush();
    expect(
      screen.queryByRole("dialog", { name: "Install CBR Converter?" }),
    ).toBeNull();
  });

  it("isn't saved when the install fails, and the dialog stays open", async () => {
    const server: Server = {
      available: plugin(cbrConverter),
      failInstall: true,
      writes: [],
    };
    stubServer(server);
    const user = newUser();
    renderDiscover();
    const dialog = await openInstallDialog(user);
    await user.click(deleteOriginals(dialog)!);
    await confirmInstall(user);

    expect(server.writes.map((w) => w.method)).toEqual(["POST"]);
    expect(dialog).toBeInTheDocument();
    expect(deleteOriginals(dialog)).toBeChecked();
    expect(scanPrompt()).toBeNull();
  });

  it("isn't saved when left unticked", async () => {
    const server: Server = { available: plugin(cbrConverter), writes: [] };
    stubServer(server);
    const user = newUser();
    renderDiscover();
    await openInstallDialog(user);
    await confirmInstall(user);

    expect(server.writes.some((w) => w.method === "PATCH")).toBe(false);
    expect(
      await screen.findByRole("dialog", { name: "Scan your libraries now?" }),
    ).not.toHaveTextContent(/deleted/);
  });

  it("reports a failed save and still offers the scan", async () => {
    stubServer({
      available: plugin(cbrConverter),
      failUpdate: true,
      writes: [],
    });
    const user = newUser();
    renderDiscover();
    const dialog = await openInstallDialog(user);
    await user.click(deleteOriginals(dialog)!);
    await confirmInstall(user);

    expect(toast.error).toHaveBeenCalledWith(
      'Couldn\'t turn on "Delete originals after converting" for CBR Converter',
      {
        description:
          "The database is locked. Turn it on from CBR Converter's page under Administration > Plugins.",
      },
    );
    expect(
      await screen.findByRole("dialog", { name: "Scan your libraries now?" }),
    ).not.toHaveTextContent(/deleted/);
  });

  it("starts unticked each time the dialog opens", async () => {
    stubServer({ available: plugin(cbrConverter), writes: [] });
    const user = newUser();
    renderDiscover();
    const dialog = await openInstallDialog(user);
    await user.click(deleteOriginals(dialog)!);
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await flush();

    expect(deleteOriginals(await openInstallDialog(user))).not.toBeChecked();
  });
});
