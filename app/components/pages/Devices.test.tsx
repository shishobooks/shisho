import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { toast } from "sonner";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  onTestFinished,
  vi,
} from "vitest";

import { API, ShishoAPIError } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import type {
  DeviceResponse,
  UpdateDevicePayload,
} from "@/types/generated/devices";
import { copyText } from "@/utils/clipboard";

import DeviceDetail from "./DeviceDetail";
import Devices from "./Devices";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));
vi.mock("@/components/library/TopNav", () => ({ default: () => null }));
vi.mock("@/utils/clipboard", () => ({ copyText: vi.fn() }));
vi.mock("sonner", () => ({
  toast: { success: vi.fn(), error: vi.fn() },
}));

const kobo = (overrides: Partial<DeviceResponse> = {}): DeviceResponse => ({
  id: "kobo-1",
  user_id: 1,
  name: "Libra 2",
  device_type: "kobo",
  scope_type: "all",
  url_scope_pending: false,
  delivery_rules_mode: "preset",
  delivery_rules: [
    { source_file_type: "epub", delivered_file_type: "kepub" },
    { source_file_type: "cbz", delivered_file_type: "kepub" },
  ],
  delivery_rule_options: [
    { source_file_type: "epub", delivered_file_types: ["epub", "kepub"] },
    { source_file_type: "cbz", delivered_file_types: ["kepub", "epub"] },
  ],
  has_preset: true,
  unlinked_books: 0,
  credential: "abcdefghjkmnpqrs",
  connections: ["kobo_sync", "ereader_browser"],
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
  ...overrides,
});

const koreader = (overrides: Partial<DeviceResponse> = {}): DeviceResponse =>
  kobo({
    id: "koreader-1",
    name: "Libra KOReader",
    device_type: "koreader",
    delivery_rules_mode: "default",
    has_preset: false,
    connections: ["koreader_plugin", "opds", "koreader_sync"],
    ...overrides,
  });

const crosspoint = (overrides: Partial<DeviceResponse> = {}): DeviceResponse =>
  kobo({
    id: "crosspoint-1",
    name: "X4",
    device_type: "crosspoint",
    connections: ["koreader_sync", "opds"],
    ...overrides,
  });

// A Shisho app installation, which signed in from the app. Its credential
// stays in the app, so the web never gets it.
const shishoApp = (overrides: Partial<DeviceResponse> = {}): DeviceResponse =>
  kobo({
    id: "app-1",
    name: "iPhone",
    device_type: "shisho_app",
    delivery_rules_mode: "default",
    has_preset: false,
    credential: "",
    connections: ["shisho_app"],
    app_version: "1.2.0 (34)",
    app_protocol: 2,
    last_accessed_at: "2026-03-04T15:00:00Z",
    ...overrides,
  });

// stubAPI answers the Device routes from an in-memory Device, applying
// each change the page sends, and records every request.
const stubAPI = (initial: DeviceResponse) => {
  let device = initial;
  let devices = [initial];
  return vi
    .spyOn(API, "request")
    .mockImplementation(async (method, path, body) => {
      if (method === "GET" && path === "/user/devices") return devices;
      // The delivery preview never answers: DeviceRulesSection.test.tsx
      // covers it, and a preview landing as a test ends would update the
      // page while vitest.setup.ts clears the timers React's scheduler is
      // waiting on, stalling the next test.
      if (method === "GET" && path.endsWith("/delivery-preview")) {
        return new Promise(() => {});
      }
      if (method === "GET" && path === `/user/devices/${device.id}`)
        return device;
      if (method === "POST" && path === "/user/devices") {
        const payload = body as { name: string; device_type: "kindle" };
        device = kobo({
          id: "new-1",
          name: payload.name,
          device_type: payload.device_type,
          connections: ["ereader_browser"],
        });
        devices = [...devices, device];
        return device;
      }
      if (method === "PATCH" && path === `/user/devices/${device.id}`) {
        const payload = body as UpdateDevicePayload;
        device = {
          ...device,
          ...(payload.name ? { name: payload.name } : {}),
          ...(payload.device_type
            ? {
                device_type: payload.device_type,
                connections:
                  payload.device_type === "opds"
                    ? ["opds" as const]
                    : ["ereader_browser" as const],
                delivery_rules_mode:
                  payload.device_type === "kindle" ? "preset" : "default",
                has_preset: payload.device_type === "kindle",
              }
            : {}),
          ...(payload.scope
            ? {
                scope_type: payload.scope.type,
                scope_library_id: payload.scope.library_id,
                scope_list_id: payload.scope.list_id,
                scope_name:
                  payload.scope.type === "library"
                    ? "Comics"
                    : payload.scope.type === "list"
                      ? "To Read"
                      : undefined,
              }
            : {}),
        };
        return device;
      }
      if (
        method === "POST" &&
        path === `/user/devices/${device.id}/credential`
      ) {
        device = { ...device, credential: "zyxwvutsrqpnmkjh" };
        return device;
      }
      if (method === "DELETE" && path === `/user/devices/${device.id}`) {
        devices = devices.filter((d) => d.id !== device.id);
        return undefined;
      }
      if (
        method === "POST" &&
        path === `/user/devices/${device.id}/short-url`
      ) {
        return {
          id: "short-1",
          device_id: device.id,
          short_code: "abc123",
          expires_at: new Date(Date.now() + 30 * 60 * 1000).toISOString(),
          created_at: new Date().toISOString(),
        };
      }
      if (
        method === "GET" &&
        path === `/user/devices/${device.id}/koreader-unrecognized`
      ) {
        return [
          {
            document: "0123456789abcdef0123456789abcdef",
            title: "Left Hand of Darkness",
            authors: [],
            identifiers: [],
            reading_seconds: 600,
            suggestions: [],
          },
        ];
      }
      if (path === "/user/libraries")
        return [
          { id: 1, name: "Fiction" },
          { id: 2, name: "Comics" },
        ];
      if (path === "/lists")
        return { items: [{ id: 7, name: "To Read" }], total: 1 };
      throw new Error(`unexpected request ${method} ${path}`);
    });
};

const renderAt = (path: string) => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      { path: "/user/devices", element: <Devices /> },
      { path: "/user/devices/:id", element: <DeviceDetail /> },
    ],
    { initialEntries: [path] },
  );
  return render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
};

const setupUser = () =>
  userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

const calls = (request: ReturnType<typeof stubAPI>, method: string) =>
  request.mock.calls.filter((call) => call[0] === method);

// openAdvanced opens the Device page's Advanced section, where its password,
// which books it reaches, and its Delivery Rules are.
const openAdvanced = async (user: ReturnType<typeof setupUser>) =>
  user.click(await screen.findByRole("button", { name: "Advanced" }));

describe("Devices", () => {
  // Devices need no permission: any signed-in user manages their own.
  beforeEach(() => setAuth());
  afterEach(() => vi.restoreAllMocks());

  it("lists the user's Devices", async () => {
    stubAPI(kobo());
    renderAt("/user/devices");

    const link = await screen.findByRole("link", { name: /Libra 2/ });
    expect(link).toHaveAttribute("href", "/user/devices/kobo-1");
    expect(link).toHaveTextContent("All books · Kobo sync · eReader browser");
  });

  it("explains Devices, KOReader included, when there are none, and offers to add one", async () => {
    vi.spyOn(API, "request").mockResolvedValue([]);
    const user = setupUser();
    renderAt("/user/devices");

    const heading = await screen.findByRole("heading", {
      name: "No devices yet",
    });
    const emptyState = heading.parentElement!;
    expect(emptyState).toHaveTextContent(/KOReader/);
    expect(emptyState).toHaveTextContent(/Kobo/);
    expect(emptyState).toHaveTextContent(/web browser/);

    await user.click(
      within(emptyState).getByRole("button", { name: "Connect Device" }),
    );
    expect(
      within(await screen.findByRole("dialog")).getByText(
        "What do you read on?",
      ),
    ).toBeInTheDocument();
  });

  it("says how many books a KOReader Device has waiting to be linked", async () => {
    stubAPI(koreader({ unlinked_books: 3 }));
    renderAt("/user/devices");

    const link = await screen.findByRole("link", { name: /Libra KOReader/ });
    expect(link).toHaveTextContent("3 books to link");
  });

  it("lists a Shisho app Device with its app version, not a scope", async () => {
    stubAPI(shishoApp());
    renderAt("/user/devices");

    const link = await screen.findByRole("link", { name: /iPhone/ });
    expect(link).toHaveTextContent("Shisho app");
    expect(link).toHaveTextContent(/App 1\.2\.0 \(34\) · Last used .*2026/);
    expect(link).not.toHaveTextContent("All books");
  });

  it("names a Shisho app Device's platform when the app reports it", async () => {
    stubAPI(shishoApp({ name: "Galaxy S23+", app_platform: "android" }));
    renderAt("/user/devices");

    const link = await screen.findByRole("link", { name: /Galaxy S23\+/ });
    expect(link).toHaveTextContent("Shisho Android app");
  });

  it("marks a Shisho app Device that signed out", async () => {
    stubAPI(shishoApp({ signed_out_at: "2026-03-05T09:00:00Z" }));
    renderAt("/user/devices");

    const link = await screen.findByRole("link", { name: /iPhone/ });
    expect(within(link).getByText("Signed out")).toBeInTheDocument();
  });

  it("says nothing of books to link when none are waiting", async () => {
    stubAPI(koreader());
    renderAt("/user/devices");

    const link = await screen.findByRole("link", { name: /Libra KOReader/ });
    expect(link).not.toHaveTextContent("to link");
  });
});

describe("DeviceDetail", () => {
  beforeEach(() => {
    setAuth();
    vi.mocked(copyText).mockReset();
    vi.mocked(toast.success).mockReset();
  });
  afterEach(() => vi.restoreAllMocks());

  it("leads with status and setup, and keeps the password, which books, and Delivery Rules under Advanced", async () => {
    stubAPI(kobo());
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    const headings = (await screen.findAllByRole("heading")).map(
      (h) => h.textContent,
    );
    expect(headings.indexOf("Status")).toBeLessThan(headings.indexOf("Setup"));
    expect(headings.indexOf("Setup")).toBeLessThan(
      headings.indexOf("Advanced"),
    );
    const advanced = screen.getByRole("button", { name: "Advanced" });
    expect(advanced).toHaveAttribute("aria-expanded", "false");
    expect(
      screen.queryByRole("heading", { name: "Device password" }),
    ).not.toBeInTheDocument();

    await user.click(advanced);
    for (const name of ["Device password", "Which books", "Delivery Rules"]) {
      expect(screen.getByRole("heading", { name })).toBeVisible();
    }
  });

  it("says a Device that never connected isn't connected yet, and where to get help", async () => {
    stubAPI(kobo());
    renderAt("/user/devices/kobo-1");

    expect(await screen.findByTestId("device-status")).toHaveTextContent(
      "Not connected yet.",
    );
    expect(screen.getByRole("link", { name: "Not working?" })).toHaveAttribute(
      "href",
      "https://www.shishobooks.com/docs/kobo-sync#troubleshooting",
    );
  });

  it("shows an app's version alone until it reports its protocol", async () => {
    stubAPI(shishoApp({ app_protocol: undefined }));
    renderAt("/user/devices/app-1");

    expect(await screen.findByTestId("app-version")).toHaveTextContent(
      /^Shisho app 1\.2\.0 \(34\)$/,
    );
  });

  it("shows a Shisho app Device's version and protocol, with nothing to set up or change", async () => {
    stubAPI(shishoApp());
    const user = setupUser();
    renderAt("/user/devices/app-1");

    expect(await screen.findByTestId("device-status")).toHaveTextContent(
      /^Connected\. Last used .*2026/,
    );
    expect(screen.getByTestId("app-version")).toHaveTextContent(
      "Shisho app 1.2.0 (34) · App protocol 2",
    );
    // The app owns its type, credential, and reach (ADR 0022).
    for (const name of ["Change Type", "Advanced"]) {
      expect(screen.queryByRole("button", { name })).not.toBeInTheDocument();
    }
    expect(
      screen.queryByRole("heading", { name: "Setup" }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Delete" }));
    expect(await screen.findByRole("dialog")).toHaveTextContent(
      /signs the Shisho app on "iPhone" out of your account and deletes this Device/,
    );
  });

  it("says a Shisho app Device signed out, and that its history stays when it's deleted", async () => {
    stubAPI(shishoApp({ signed_out_at: "2026-03-05T09:00:00Z" }));
    const user = setupUser();
    renderAt("/user/devices/app-1");

    expect(await screen.findByTestId("device-status")).toHaveTextContent(
      /^Signed out .*2026.*\. Signing in again from the Shisho app on “iPhone” picks this Device back up\.$/,
    );

    await user.click(screen.getByRole("button", { name: "Delete" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent(/already signed out/);
    expect(dialog).toHaveTextContent(
      /reading history stays, and moves to a new Device if the app on it signs in again/,
    );
  });

  it("doesn't fetch a Device again once it's deleted", async () => {
    const request = stubAPI(kobo());
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await user.click(await screen.findByRole("button", { name: "Delete" }));
    await user.click(
      within(await screen.findByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );
    expect(
      await screen.findByRole("heading", { name: "No devices yet" }),
    ).toBeInTheDocument();

    const deletedAt = request.mock.calls.findIndex(
      (call) => call[0] === "DELETE",
    );
    const after = request.mock.calls
      .slice(deletedAt + 1)
      .map((call) => `${call[0]} ${call[1]}`);
    expect(after).not.toContain("GET /user/devices/kobo-1");
  });

  it("says when a connected Device was last used", async () => {
    stubAPI(kobo({ last_accessed_at: "2026-03-04T15:00:00Z" }));
    renderAt("/user/devices/kobo-1");

    expect(await screen.findByTestId("device-status")).toHaveTextContent(
      /^Connected\. Last used .*2026/,
    );
    expect(
      screen.queryByRole("link", { name: "Not working?" }),
    ).not.toBeInTheDocument();
  });

  it("keeps unsaved Delivery Rules edits when Advanced closes", async () => {
    stubAPI(kobo());
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await openAdvanced(user);
    const rules = screen.getByRole("group", { name: "Delivery Rules" });
    await user.click(within(rules).getByRole("button", { name: "Custom" }));
    expect(screen.queryByText("Unsaved changes")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Advanced" }));
    // Closed, it still says it holds edits that aren't saved.
    expect(screen.getByText("Unsaved changes")).toBeVisible();
    await openAdvanced(user);
    expect(screen.queryByText("Unsaved changes")).not.toBeInTheDocument();

    expect(
      within(screen.getByRole("group", { name: "Delivery Rules" })).getByRole(
        "button",
        { name: "Custom" },
      ),
    ).toHaveAttribute("aria-pressed", "true");
  });

  it("speaks plainly: no credential, scope, or earliest rule matching", async () => {
    stubAPI(kobo({ url_scope_pending: true }));
    const user = setupUser();
    const { container } = renderAt("/user/devices/kobo-1");

    await openAdvanced(user);
    expect(container).not.toHaveTextContent(/credential/i);
    expect(container).not.toHaveTextContent(/\bscope/i);
    expect(container).not.toHaveTextContent(/earliest rule/i);
    expect(container).not.toHaveTextContent(/connections/i);
  });

  it("shows the Device password unbroken, copies it, and gives a Kobo sync URL with no scope segment", async () => {
    stubAPI(kobo());
    vi.mocked(copyText).mockResolvedValue(true);
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    expect(await screen.findByLabelText("Kobo sync URL")).toHaveTextContent(
      `${window.location.origin}/kobo/abcdefghjkmnpqrs`,
    );
    await openAdvanced(user);
    expect(screen.getByLabelText("Device password")).toHaveTextContent(
      "abcdefghjkmnpqrs",
    );

    await user.click(
      screen.getByRole("button", { name: "Copy device password" }),
    );
    expect(copyText).toHaveBeenCalledWith("abcdefghjkmnpqrs");
  });

  it("tells every Kobo to drop its cover lines, and links to troubleshooting", async () => {
    stubAPI(kobo());
    renderAt("/user/devices/kobo-1");

    const steps = await screen.findByRole("list", {
      name: "Kobo sync setup",
    });
    for (const key of [
      "image_host",
      "image_url_template",
      "image_url_quality_template",
    ]) {
      expect(steps).toHaveTextContent(key);
    }
    const help = screen.getByRole("link", {
      name: /Kobo sync troubleshooting/,
    });
    expect(help).toHaveAttribute(
      "href",
      "https://www.shishobooks.com/docs/kobo-sync#troubleshooting",
    );
    expect(help).toHaveAttribute("target", "_blank");
  });

  it("gives a KOReader Device what to enter for OPDS and progress sync", async () => {
    setAuth({ user: { username: "robin" } });
    stubAPI(koreader());
    const user = setupUser();
    renderAt("/user/devices/koreader-1");

    await user.click(
      await screen.findByRole("button", { name: "Without the plugin" }),
    );
    expect(
      await screen.findByRole("heading", { name: "KOReader progress sync" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "OPDS" })).toBeInTheDocument();
    expect(screen.getByLabelText("Custom sync server")).toHaveTextContent(
      `${window.location.origin}/koreader`,
    );
    expect(screen.getByLabelText("Sync username")).toHaveTextContent("robin");
    expect(screen.getByLabelText("Sync password")).toHaveTextContent(
      "abcdefghjkmnpqrs",
    );
    expect(screen.getByText(/Register doesn't work here/)).toBeInTheDocument();

    // The steps follow KOReader's Progress sync menu, top to bottom.
    const steps = within(
      screen.getByRole("list", { name: "KOReader progress sync setup" }),
    ).getAllByRole("listitem");
    expect(steps.map((step) => step.textContent)).toEqual([
      expect.stringContaining("Custom sync server"),
      expect.stringContaining("Register / Login"),
      expect.stringContaining("Automatically keep documents in sync"),
      expect.stringContaining("Document matching method"),
    ]);
    expect(steps[2]).toHaveTextContent(/Wi-Fi/);
    expect(steps[2]).toHaveTextContent(/battery/);

    expect(
      screen.getByRole("link", { name: "KOReader setup guide" }),
    ).toHaveAttribute("href", "https://www.shishobooks.com/docs/koreader");
  });

  it("gives a CrossPoint Device its steps in its screen order, with one password for both", async () => {
    setAuth({ user: { username: "robin" } });
    stubAPI(crosspoint());
    renderAt("/user/devices/crosspoint-1");

    const opds = await screen.findByRole("list", {
      name: "CrossPoint OPDS setup",
    });
    expect(opds).toHaveTextContent("Settings > Connectivity > OPDS Servers");
    expect(opds).not.toHaveTextContent("System");
    const sync = screen.getByRole("list", { name: "CrossPoint sync setup" });
    expect(sync).toHaveTextContent("Settings > Connectivity > CrossPoint Sync");
    expect(sync).not.toHaveTextContent("System > Sync Server");
    expect(sync).toHaveTextContent("Sync Clippings");
    expect(sync).toHaveTextContent("Sign Up doesn't work here");
    expect(screen.getByText(/choose Sync Progress/)).toBeInTheDocument();
    expect(
      screen.getByText(/CrossPoint sends only your position/),
    ).toBeInTheDocument();
    // Authenticate is the last step, as on CrossPoint's screen.
    const steps = within(sync).getAllByRole("listitem");
    expect(steps[steps.length - 1]).toHaveTextContent("Choose Authenticate");

    expect(screen.getByLabelText("OPDS Server URL")).toHaveTextContent(
      `${window.location.origin}/opds/v1/catalog`,
    );
    expect(screen.getByLabelText("Sync Server URL")).toHaveTextContent(
      `${window.location.origin}/koreader`,
    );
    const passwords = screen.getAllByLabelText("Password");
    expect(passwords).toHaveLength(2);
    for (const password of passwords) {
      expect(password).toHaveTextContent("abcdefghjkmnpqrs");
    }
    // Not KOReader's steps or name, which these readers don't have.
    expect(
      screen.queryByRole("list", { name: "KOReader progress sync setup" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Progress sync" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "KOReader progress sync" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "OPDS setup" })).toBeNull();
  });

  it("gives a CrossInk Device its own steps in its screen order", async () => {
    stubAPI(
      crosspoint({ id: "crossink-1", name: "A4", device_type: "crossink" }),
    );
    renderAt("/user/devices/crossink-1");

    const opds = await screen.findByRole("list", {
      name: "CrossInk OPDS setup",
    });
    expect(opds).toHaveTextContent("Settings > System > OPDS Servers");
    expect(opds).toHaveTextContent("File Transfer > OPDS Browser");
    expect(opds).not.toHaveTextContent("Connectivity");
    const sync = screen.getByRole("list", { name: "CrossInk sync setup" });
    expect(sync).toHaveTextContent("Settings > System > Sync Server");
    expect(sync).not.toHaveTextContent("Connectivity");
    expect(sync).toHaveTextContent("turn on Reading Stats");
    expect(sync).not.toHaveTextContent("syncs progress only");
    expect(
      screen.getByText(/CrossInk sends the reading time it measures/),
    ).toBeInTheDocument();
    expect(screen.getByText(/choose Sync Book/)).toBeInTheDocument();
    // CrossInk's screen has Authenticate above the other settings, so the
    // steps skip it there and come back to it last.
    const steps = within(sync).getAllByRole("listitem");
    expect(steps[3]).toHaveTextContent("Skip Authenticate for now");
    expect(steps[steps.length - 1]).toHaveTextContent(
      "Go back to Authenticate",
    );
    expect(
      screen.getByRole("heading", { name: "Progress sync" }),
    ).toBeInTheDocument();
  });

  it("keeps a reader's Delivery Rules when it moves between CrossPoint and CrossInk", async () => {
    stubAPI(crosspoint());
    const user = setupUser();
    renderAt("/user/devices/crosspoint-1");

    await user.click(
      await screen.findByRole("button", { name: "Change Type" }),
    );
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("radio", { name: /^CrossInk/ }));
    expect(
      within(dialog).getByText(/It keeps its Delivery Rules/),
    ).toBeInTheDocument();
    expect(
      within(dialog).queryByText(/Its Delivery Rules go back/),
    ).not.toBeInTheDocument();
  });

  it("says whether a CrossPoint Device's sync server has signed in", async () => {
    stubAPI(crosspoint({ last_accessed_at: "2026-01-02T00:00:00Z" }));
    renderAt("/user/devices/crosspoint-1");
    expect(
      await screen.findByText(/sync server hasn't connected yet/),
    ).toBeInTheDocument();
  });

  it("says when a CrossPoint Device's sync server last signed in", async () => {
    stubAPI(
      crosspoint({
        last_accessed_at: "2026-01-02T00:00:00Z",
        sync_last_connected_at: "2026-01-02T00:00:00Z",
      }),
    );
    renderAt("/user/devices/crosspoint-1");
    expect(
      await screen.findByText(/Last connected through the sync server/),
    ).toBeInTheDocument();
  });

  it("says whether a CrossInk Device's OPDS Browser has connected", async () => {
    stubAPI(
      crosspoint({
        id: "crossink-1",
        device_type: "crossink",
        last_accessed_at: "2026-01-02T00:00:00Z",
        sync_last_connected_at: "2026-01-02T00:00:00Z",
      }),
    );
    renderAt("/user/devices/crossink-1");
    expect(
      await screen.findByText(/OPDS Browser hasn't connected yet/),
    ).toBeInTheDocument();
  });

  it("says when a CrossInk Device's OPDS Browser last connected", async () => {
    stubAPI(
      crosspoint({
        id: "crossink-1",
        device_type: "crossink",
        last_accessed_at: "2026-01-02T00:00:00Z",
        opds_last_connected_at: "2026-01-02T00:00:00Z",
      }),
    );
    renderAt("/user/devices/crossink-1");
    expect(
      await screen.findByText(/Last connected through the OPDS Browser/),
    ).toBeInTheDocument();
  });

  it("leads a KOReader Device with the KOReader plugin", async () => {
    stubAPI(koreader());
    const user = setupUser();
    renderAt("/user/devices/koreader-1");

    expect(
      await screen.findByRole("heading", { name: "KOReader plugin" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Download Plugin" }),
    ).toBeInTheDocument();
    // The download signs itself in, so pairing waits behind a question.
    expect(
      screen.getByRole("button", {
        name: "KOReader asking for a pairing code?",
      }),
    ).toHaveAttribute("aria-expanded", "false");
    expect(
      screen.queryByRole("button", { name: "Pair" }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByText("Not connected through the plugin yet."),
    ).toBeInTheDocument();
    // Before the plugin first connects, the install steps are open.
    expect(
      screen.getByRole("button", { name: "Install steps" }),
    ).toHaveAttribute("aria-expanded", "true");
    // Which plugins folder depends on where KOReader runs, so it asks.
    expect(
      screen.queryByLabelText("KOReader plugins folder"),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("radio", { name: "Kobo" }));
    expect(screen.getByLabelText("KOReader plugins folder")).toHaveTextContent(
      ".adds/koreader/plugins",
    );
    // Kobo's folder starts with a dot, which computers hide.
    expect(
      screen.getByText(/Folders whose names start with a dot are hidden/),
    ).toHaveTextContent(/Cmd\+Shift\+\..*View > Show > Hidden items/);

    // Why the plugin beats progress sync is there for anyone who asks.
    const why = screen.getByRole("button", { name: "Why use the plugin?" });
    expect(why).toHaveAttribute("aria-expanded", "false");
    expect(
      screen.queryByText(/reading time comes from KOReader's own statistics/),
    ).not.toBeInTheDocument();
    await user.click(why);
    expect(
      screen.getByText(/reading time comes from KOReader's own statistics/),
    ).toHaveTextContent(
      /Finishing, pausing, and rating a book in KOReader carry over to Shisho/,
    );

    // Progress sync and OPDS sit in a collapsed section.
    const toggle = screen.getByRole("button", { name: "Without the plugin" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(
      screen.queryByRole("heading", { name: "KOReader progress sync" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "OPDS" }),
    ).not.toBeInTheDocument();

    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(
      screen.getByRole("heading", { name: "KOReader progress sync" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "OPDS" })).toBeInTheDocument();
  });

  it("hides the KOReader plugin download in Demo Mode", async () => {
    setAuth({ demoMode: true });
    stubAPI(koreader());
    const user = setupUser();
    renderAt("/user/devices/koreader-1");

    expect(
      screen.queryByRole("button", { name: "Download Plugin" }),
    ).not.toBeInTheDocument();
    // Pairing stays reachable without the download.
    await user.click(
      await screen.findByRole("button", {
        name: "KOReader asking for a pairing code?",
      }),
    );
    expect(screen.getByRole("button", { name: "Pair" })).toBeInTheDocument();
  });

  it("shows when a KOReader Device last connected through the plugin, before it syncs", async () => {
    stubAPI(
      koreader({
        plugin_last_connected_at: "2026-11-10T15:30:00Z",
        plugin_version: "0.8.0",
      }),
    );
    renderAt("/user/devices/koreader-1");

    const status = await screen.findByTestId("plugin-status");
    expect(status).toHaveTextContent(
      /^Last connected through the plugin .+, version 0\.8\.0\.$/,
    );
    expect(
      screen.queryByText(/Turn off progress sync in KOReader/),
    ).not.toBeInTheDocument();
    // Once installed, the steps tuck away.
    expect(
      screen.getByRole("button", { name: "Install steps" }),
    ).toHaveAttribute("aria-expanded", "false");
    expect(
      screen.queryByText("Kobo", { selector: "dt" }),
    ).not.toBeInTheDocument();
  });

  it("shows when a KOReader Device last synced through the plugin, and says to turn off progress sync", async () => {
    stubAPI(
      koreader({
        plugin_last_connected_at: "2026-11-11T15:30:00Z",
        plugin_last_synced_at: "2026-11-10T15:30:00Z",
        plugin_version: "0.8.0",
      }),
    );
    renderAt("/user/devices/koreader-1");

    const status = await screen.findByTestId("plugin-status");
    expect(status).toHaveTextContent(
      /^Last synced through the plugin .+, version 0\.8\.0\.$/,
    );
    expect(status).not.toHaveTextContent(/connected/);
    expect(
      screen.getByText(/Turn off progress sync in KOReader/),
    ).toBeInTheDocument();
  });

  it("pairs the KOReader plugin with a code that counts down", async () => {
    const request = stubAPI(koreader());
    const user = setupUser();
    renderAt("/user/devices/koreader-1");

    await user.click(
      await screen.findByRole("button", {
        name: "KOReader asking for a pairing code?",
      }),
    );
    expect(
      screen.getByText(/a code is only for signing in later/i),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Pair" }));

    expect(calls(request, "POST")).toContainEqual([
      "POST",
      "/user/devices/koreader-1/short-url",
    ]);
    expect(await screen.findByLabelText("Pairing code")).toHaveTextContent(
      "abc123",
    );
    expect(screen.getByText(/expires in (30:00|29:5\d)/)).toBeInTheDocument();

    act(() => vi.advanceTimersByTime(30 * 60 * 1000 + 1000));
    expect(
      await screen.findByText(
        "That code has expired. Press Pair for a new one.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Pairing code")).not.toBeInTheDocument();
  });

  it("downloads the KOReader plugin for the Device", async () => {
    stubAPI(koreader());
    const fetchSpy = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(new Blob(["zip"]), {
        status: 200,
        headers: {
          "content-type": "application/zip",
          "x-shisho-sign-in-expires": new Date(
            2026,
            10,
            15,
            15,
            47,
          ).toISOString(),
        },
      }),
    );
    // jsdom has no object URLs.
    const createObjectURL = vi.fn(() => "blob:plugin");
    const saved = {
      createObjectURL: URL.createObjectURL,
      revokeObjectURL: URL.revokeObjectURL,
    };
    URL.createObjectURL = createObjectURL;
    URL.revokeObjectURL = vi.fn();
    onTestFinished(() => {
      Object.assign(URL, saved);
    });
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    vi.setSystemTime(new Date(2026, 10, 15, 15, 12));
    onTestFinished(() => {
      vi.setSystemTime(vi.getRealSystemTime());
    });
    const user = setupUser();
    renderAt("/user/devices/koreader-1");

    await user.click(
      await screen.findByRole("button", { name: "Download Plugin" }),
    );

    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(fetchSpy).toHaveBeenCalledWith(
      "/api/user/devices/koreader-1/koreader-plugin",
      expect.objectContaining({ method: "POST" }),
    );
    expect(createObjectURL).toHaveBeenCalled();
    const link = click.mock.contexts[0] as HTMLAnchorElement;
    expect(link.download).toBe("shisho.koplugin.zip");

    // It says until when the download signs itself in, as the server says.
    expect(
      await screen.findByText(
        "This download signs itself in until 3:47 PM, no pairing code needed.",
      ),
    ).toBeInTheDocument();

    // A pairing code replaces the download's, so the note goes.
    await user.click(
      screen.getByRole("button", {
        name: "KOReader asking for a pairing code?",
      }),
    );
    await user.click(screen.getByRole("button", { name: "Pair" }));
    expect(await screen.findByLabelText("Pairing code")).toBeInTheDocument();
    expect(
      screen.queryByText(/This download signs itself in/),
    ).not.toBeInTheDocument();
  });

  it("lists a KOReader Device's unrecognized books", async () => {
    setAuth({ permissions: ["books:read"] });
    stubAPI(koreader());
    renderAt("/user/devices/koreader-1");

    expect(
      await screen.findByRole("heading", { name: "Unrecognized Books" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("listitem", { name: "Left Hand of Darkness" }),
    ).toBeInTheDocument();
  });

  it("puts unrecognized books first while some wait to be linked", async () => {
    setAuth({ permissions: ["books:read"] });
    const before = (a: HTMLElement, b: HTMLElement) =>
      Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

    stubAPI(koreader({ unlinked_books: 1 }));
    const waiting = renderAt("/user/devices/koreader-1");
    expect(
      before(
        await screen.findByRole("heading", { name: "Unrecognized Books" }),
        screen.getByRole("heading", { name: "Status" }),
      ),
    ).toBe(true);
    waiting.unmount();
    vi.restoreAllMocks();

    stubAPI(koreader({ unlinked_books: 0 }));
    renderAt("/user/devices/koreader-1");
    expect(
      before(
        await screen.findByRole("heading", { name: "Unrecognized Books" }),
        screen.getByRole("heading", { name: "Status" }),
      ),
    ).toBe(false);
  });

  it("never asks for unrecognized books on a Device without the KOReader plugin", async () => {
    setAuth({ permissions: ["books:read"] });
    const request = stubAPI(kobo());
    renderAt("/user/devices/kobo-1");

    expect(
      await screen.findByRole("heading", { name: "Setup" }),
    ).toBeInTheDocument();
    expect(
      request.mock.calls.filter(([, path]) =>
        path.includes("koreader-unrecognized"),
      ),
    ).toEqual([]);
  });

  it("toasts an error when copying fails", async () => {
    stubAPI(kobo());
    vi.mocked(copyText).mockResolvedValue(false);
    vi.mocked(toast.error).mockReset();
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await openAdvanced(user);
    await user.click(
      screen.getByRole("button", { name: "Copy device password" }),
    );

    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("Could not copy"),
    );
    expect(toast.success).not.toHaveBeenCalled();
  });

  it("lets a migrated Kobo waiting on its old sync URL save All Books", async () => {
    const request = stubAPI(kobo({ url_scope_pending: true }));
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await openAdvanced(user);
    expect(
      await screen.findByText(/Its next sync picks its books/),
    ).toBeInTheDocument();
    const scope = screen.getByRole("group", { name: "Which books" });
    await user.click(within(scope).getByRole("button", { name: "All Books" }));

    await waitFor(() =>
      expect(calls(request, "PATCH")).toContainEqual([
        "PATCH",
        "/user/devices/kobo-1",
        { scope: { type: "all" } },
      ]),
    );
  });

  it("regenerates the Device password after confirming", async () => {
    const request = stubAPI(kobo());
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await openAdvanced(user);
    await user.click(screen.getByRole("button", { name: "Regenerate" }));
    const dialog = await screen.findByRole("dialog");
    expect(calls(request, "POST")).toHaveLength(0);
    await user.click(
      within(dialog).getByRole("button", { name: "Regenerate" }),
    );

    await waitFor(() =>
      expect(screen.getByLabelText("Device password")).toHaveTextContent(
        "zyxwvutsrqpnmkjh",
      ),
    );
    expect(calls(request, "POST")).toContainEqual([
      "POST",
      "/user/devices/kobo-1/credential",
    ]);
    expect(screen.getByLabelText("Kobo sync URL")).toHaveTextContent(
      `${window.location.origin}/kobo/zyxwvutsrqpnmkjh`,
    );
  });

  it("sets the scope to a library, and loads libraries only once asked", async () => {
    const request = stubAPI(kobo());
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await openAdvanced(user);
    expect(request.mock.calls.map((call) => call[1])).not.toContain(
      "/user/libraries",
    );
    expect(request.mock.calls.map((call) => call[1])).not.toContain("/lists");

    const scope = screen.getByRole("group", { name: "Which books" });
    await user.click(within(scope).getByRole("button", { name: "Library" }));
    expect(calls(request, "PATCH")).toHaveLength(0);

    expect(
      screen.getByText("Nothing is saved until you choose a library."),
    ).toBeInTheDocument();
    await user.click(await screen.findByRole("combobox", { name: "Library" }));
    await user.click(await screen.findByRole("option", { name: "Comics" }));

    await waitFor(() =>
      expect(calls(request, "PATCH")).toContainEqual([
        "PATCH",
        "/user/devices/kobo-1",
        { scope: { type: "library", library_id: 2 } },
      ]),
    );
    expect(
      within(scope).getByRole("button", { name: "Library" }),
    ).toHaveAttribute("aria-pressed", "true");
  });

  it("sets the scope back to all books in one click", async () => {
    const request = stubAPI(kobo({ scope_type: "list", scope_list_id: 7 }));
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await openAdvanced(user);
    const scope = screen.getByRole("group", { name: "Which books" });
    await user.click(within(scope).getByRole("button", { name: "All Books" }));

    await waitFor(() =>
      expect(calls(request, "PATCH")).toContainEqual([
        "PATCH",
        "/user/devices/kobo-1",
        { scope: { type: "all" } },
      ]),
    );
  });

  it("shows setup for every connection the Device's type uses", async () => {
    stubAPI(kobo());
    renderAt("/user/devices/kobo-1");

    expect(
      await screen.findByRole("heading", { name: "Kobo sync" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "eReader browser" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("eReader browser URL")).toHaveTextContent(
      `${window.location.origin}/ereader/key/abcdefghjkmnpqrs/`,
    );
    expect(screen.queryByRole("switch")).toBeNull();
  });

  it("shows OPDS setup with the URL, username, and credential for an OPDS app Device", async () => {
    stubAPI(
      kobo({
        id: "opds-1",
        device_type: "opds",
        connections: ["opds"],
        delivery_rules_mode: "default",
        has_preset: false,
      }),
    );
    renderAt("/user/devices/opds-1");

    expect(
      await screen.findByRole("heading", { name: "OPDS" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("OPDS URL")).toHaveTextContent(
      `${window.location.origin}/opds/v1/catalog`,
    );
    expect(screen.getByLabelText("Username")).toHaveTextContent("reader");
    expect(screen.getByLabelText("Password")).toHaveTextContent(
      "abcdefghjkmnpqrs",
    );
    expect(
      screen.queryByRole("heading", { name: "eReader browser" }),
    ).toBeNull();
  });

  it("changes the Device's type", async () => {
    const request = stubAPI(
      kobo({
        device_type: "browser",
        connections: ["ereader_browser"],
        delivery_rules_mode: "default",
        has_preset: false,
      }),
    );
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await user.click(
      await screen.findByRole("button", { name: "Change Type" }),
    );
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("radio", { name: /Kindle/ }));
    expect(
      within(dialog).getByText(/Its Delivery Rules go back to what a Kindle/),
    ).toBeInTheDocument();
    await user.click(
      within(dialog).getByRole("button", { name: "Change Type" }),
    );

    await waitFor(() =>
      expect(calls(request, "PATCH")).toContainEqual([
        "PATCH",
        "/user/devices/kobo-1",
        { device_type: "kindle" },
      ]),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("won't change the type while Delivery Rules edits are unsaved", async () => {
    stubAPI(kobo());
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await openAdvanced(user);
    const rules = screen.getByRole("group", { name: "Delivery Rules" });
    await user.click(within(rules).getByRole("button", { name: "Custom" }));
    await user.click(screen.getByRole("button", { name: "Change Type" }));
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("radio", { name: /Browser/ }));

    expect(within(dialog).getByRole("alert")).toHaveTextContent(
      "Save or discard your Delivery Rules changes",
    );
    expect(
      within(dialog).getByRole("button", { name: "Change Type" }),
    ).toBeDisabled();
  });

  it("gets a new setup URL in place of the shown one", async () => {
    const request = stubAPI(kobo());
    const stubbed = request.getMockImplementation()!;
    let code = 0;
    request.mockImplementation(async (method, path, ...rest) => {
      if (method === "POST" && path === "/user/devices/kobo-1/short-url") {
        code += 1;
        return { short_code: `code${code}` };
      }
      return stubbed(method, path, ...rest);
    });
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await user.click(
      await screen.findByRole("button", { name: "Get Setup URL" }),
    );
    expect(await screen.findByLabelText("Setup URL")).toHaveTextContent(
      `${window.location.origin}/e/code1`,
    );

    await user.click(screen.getByRole("button", { name: "Get New Setup URL" }));
    await waitFor(() =>
      expect(screen.getByLabelText("Setup URL")).toHaveTextContent(
        `${window.location.origin}/e/code2`,
      ),
    );
  });

  it("closes the regenerate confirmation when Demo Mode rejects it", async () => {
    const request = stubAPI(kobo());
    const stubbed = request.getMockImplementation()!;
    request.mockImplementation(async (method, path, ...rest) => {
      if (method === "POST" && path === "/user/devices/kobo-1/credential") {
        throw new ShishoAPIError(
          "This action is unavailable in the demo.",
          "demo_mode",
          403,
        );
      }
      return stubbed(method, path, ...rest);
    });
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await openAdvanced(user);
    await user.click(screen.getByRole("button", { name: "Regenerate" }));
    const dialog = await screen.findByRole("dialog");
    await user.click(
      within(dialog).getByRole("button", { name: "Regenerate" }),
    );

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.getByLabelText("Device password")).toHaveTextContent(
      "abcdefghjkmnpqrs",
    );
  });

  it("deletes the Device after confirming and returns to the list", async () => {
    const request = stubAPI(kobo());
    const user = setupUser();
    renderAt("/user/devices/kobo-1");

    await user.click(await screen.findByRole("button", { name: "Delete" }));
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Delete" }));

    await waitFor(() =>
      expect(calls(request, "DELETE")).toContainEqual([
        "DELETE",
        "/user/devices/kobo-1",
      ]),
    );
    expect(
      await screen.findByRole("heading", { name: "Devices" }),
    ).toBeInTheDocument();
    expect(await screen.findByText(/No devices yet/)).toBeInTheDocument();
  });
});
