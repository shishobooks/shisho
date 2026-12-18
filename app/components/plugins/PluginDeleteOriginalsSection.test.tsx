import {
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import { PluginStatusActive, type PluginResponse } from "@/types";

import { PluginDeleteOriginalsSection } from "./PluginDeleteOriginalsSection";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const COUNT_PATH =
  "/plugins/installed/shisho/cbr-converter/deletable-originals";
const PLUGIN_PATH = "/plugins/installed/shisho/cbr-converter";

const converter = (
  overrides: Partial<PluginResponse> = {},
  replacesSource = true,
): PluginResponse => ({
  auto_update: true,
  capabilities: {
    identifierTypes: [],
    inputConverter: {
      description: "",
      mimeTypes: [],
      replacesSource,
      sourceTypes: ["cbr"],
      targetType: "cbz",
    },
  },
  delete_originals: false,
  id: "cbr-converter",
  installed_at: "2026-12-01T00:00:00Z",
  name: "CBR Converter",
  scope: "shisho",
  status: PluginStatusActive,
  version: "1.0.0",
  ...overrides,
});

const renderSection = (installed: PluginResponse, canWrite = true) => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <PluginDeleteOriginalsSection canWrite={canWrite} installed={installed} />
    </QueryClientProvider>,
  );
};

// Answers the count and the PATCH, and records the requests.
const mockServer = (count: number) =>
  vi.spyOn(API, "request").mockImplementation(async (method, path) => {
    if (method === "GET" && path === COUNT_PATH) return { count };
    if (method === "PATCH" && path === PLUGIN_PATH) return {};
    return {};
  });

const patches = (spy: ReturnType<typeof mockServer>) =>
  spy.mock.calls
    .filter(([method, path]) => method === "PATCH" && path === PLUGIN_PATH)
    .map(([, , body]) => body);

const toggle = () =>
  screen.getByRole("switch", { name: "Delete originals after converting" });

describe("PluginDeleteOriginalsSection", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    setAuth({ permissions: ["config:read", "config:write"] });
  });

  it("isn't there for a converter whose copies can't replace its originals", () => {
    const { container } = renderSection(converter({}, false));
    expect(container).toBeEmptyDOMElement();
  });

  it("can still be turned off after an update stops declaring it", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const spy = mockServer(5);
    renderSection(converter({ delete_originals: true }, false));
    expect(toggle()).toBeChecked();
    expect(
      screen.getByText(/nothing is deleted while it's installed/),
    ).toBeVisible();

    await user.click(toggle());

    await vi.waitFor(() =>
      expect(patches(spy)).toEqual([{ delete_originals: false }]),
    );
  });

  it("can't be turned back on once off while undeclared", () => {
    renderSection(converter({ delete_originals: false }, false));
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
  });

  it("starts off", () => {
    renderSection(converter());
    expect(toggle()).not.toBeChecked();
    expect(toggle()).toBeEnabled();
  });

  it("asks first, with the count, and cancelling leaves it off", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const spy = mockServer(12);
    renderSection(converter());

    await user.click(toggle());

    const dialog = await screen.findByRole("dialog", {
      name: "Delete originals after converting?",
    });
    expect(dialog).toHaveTextContent(
      "The next scan permanently deletes 12 originals this plugin converted earlier",
    );
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(patches(spy)).toEqual([]);
    // The switch was disabled while counting, but focus still comes back.
    await vi.waitFor(() => expect(toggle()).toHaveFocus());
  });

  it("turns on once confirmed", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const spy = mockServer(1);
    renderSection(converter());

    await user.click(toggle());
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent(
      "deletes 1 original this plugin converted earlier, whose copy is already in your library.",
    );
    await user.click(
      within(dialog).getByRole("button", { name: "Delete originals" }),
    );

    expect(patches(spy)).toEqual([{ delete_originals: true }]);
  });

  it("says earlier originals go too once it's on, and that they're kept once it's off", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    mockServer(0);
    const success = vi.spyOn(toast, "success");
    const { rerender } = renderSection(converter());

    await user.click(toggle());
    await vi.waitFor(() =>
      expect(success).toHaveBeenCalledWith(
        "Originals will be deleted, including ones converted earlier, once their copies are imported",
      ),
    );

    rerender(
      <QueryClientProvider client={new QueryClient()}>
        <PluginDeleteOriginalsSection
          canWrite
          installed={converter({ delete_originals: true })}
        />
      </QueryClientProvider>,
    );
    await user.click(toggle());
    await vi.waitFor(() =>
      expect(success).toHaveBeenLastCalledWith("Originals will be kept"),
    );
  });

  it("stays open while turning on saves, then gives focus back to the switch", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    let finishSave: (value: unknown) => void = () => {};
    vi.spyOn(API, "request").mockImplementation(async (method, path) => {
      if (method === "GET" && path === COUNT_PATH) return { count: 3 };
      if (method === "PATCH" && path === PLUGIN_PATH) {
        return new Promise((resolve) => {
          finishSave = resolve;
        });
      }
      return {};
    });
    renderSection(converter());

    await user.click(toggle());
    const dialog = await screen.findByRole("dialog");
    await user.click(
      within(dialog).getByRole("button", { name: "Delete originals" }),
    );
    await user.keyboard("{Escape}");
    expect(screen.getByRole("dialog")).toBeInTheDocument();

    finishSave({});
    await vi.waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    await vi.waitFor(() => expect(toggle()).toHaveFocus());
  });

  // An offline save isn't queued for later, which would leave the dialog
  // stuck open; it's sent, and fails or not, now.
  it("sends the save even while offline", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const spy = mockServer(2);
    renderSection(converter());
    await user.click(toggle());
    const dialog = await screen.findByRole("dialog");

    onlineManager.setOnline(false);
    try {
      await user.click(
        within(dialog).getByRole("button", { name: "Delete originals" }),
      );
      await vi.waitFor(() =>
        expect(patches(spy)).toEqual([{ delete_originals: true }]),
      );
    } finally {
      onlineManager.setOnline(true);
    }
  });

  it("just turns on when nothing would be deleted", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const spy = mockServer(0);
    renderSection(converter());

    await user.click(toggle());

    await vi.waitFor(() =>
      expect(patches(spy)).toEqual([{ delete_originals: true }]),
    );
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("turns off without asking", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const spy = mockServer(5);
    renderSection(converter({ delete_originals: true }));
    expect(toggle()).toBeChecked();

    await user.click(toggle());

    await vi.waitFor(() =>
      expect(patches(spy)).toEqual([{ delete_originals: false }]),
    );
    expect(spy.mock.calls.some(([, path]) => path === COUNT_PATH)).toBeFalsy();
  });

  it("is read-only without Config Write", () => {
    setAuth({ permissions: ["config:read"] });
    renderSection(converter({ delete_originals: true }), false);
    expect(toggle()).toBeChecked();
    expect(toggle()).toBeDisabled();
    expect(screen.getByRole("note")).toBeInTheDocument();
  });
});
