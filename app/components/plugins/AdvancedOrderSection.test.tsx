import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { API, ShishoAPIError } from "@/libraries/api";
import { setAuth } from "@/testing/auth";

import { AdvancedOrderSection } from "./AdvancedOrderSection";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const renderSection = () => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <AdvancedOrderSection />
    </QueryClientProvider>,
  );
};

describe("AdvancedOrderSection", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("loads the order for a role with only Config Read", async () => {
    setAuth({ permissions: ["config:read"] });
    const request = vi.spyOn(API, "request").mockResolvedValue([]);

    renderSection();

    expect(await screen.findByText("Hook Type")).toBeInTheDocument();
    expect(request.mock.calls.map((call) => call[1])).toContain(
      "/plugins/order/metadataEnricher",
    );
  });

  it("shows a role that can't change the order each plugin's mode, disabled", async () => {
    setAuth({ permissions: ["config:read"] });
    vi.spyOn(API, "request").mockImplementation(async (_method, path) =>
      path === "/plugins/order/metadataEnricher"
        ? [
            { scope: "shisho", plugin_id: "first", mode: "enabled" },
            { scope: "shisho", plugin_id: "second", mode: "manual_only" },
          ]
        : [],
    );

    renderSection();

    // The inputs stay, disabled, so the order reads the same as for a writer.
    const first = await screen.findByRole("combobox", {
      name: "When shisho/first runs",
    });
    const second = screen.getByRole("combobox", {
      name: "When shisho/second runs",
    });
    expect(first).toBeDisabled();
    expect(first).toHaveTextContent("For every new file");
    expect(second).toBeDisabled();
    expect(second).toHaveTextContent("Only when manually identifying");
    expect(
      screen.queryByRole("button", { name: /^Move / }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("note")).toHaveTextContent(
      "You can view these settings but not change them.",
    );
  });

  it("names each plugin's controls after the plugin", async () => {
    setAuth({ permissions: ["config:read", "config:write", "books:read"] });
    vi.spyOn(API, "request").mockImplementation(async (_method, path) =>
      path === "/plugins/order/metadataEnricher"
        ? [
            { scope: "shisho", plugin_id: "first", mode: "enabled" },
            { scope: "shisho", plugin_id: "second", mode: "enabled" },
          ]
        : [],
    );

    renderSection();

    expect(
      await screen.findByRole("combobox", { name: "When shisho/first runs" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "When shisho/second runs" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Move shisho/second up" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("note")).not.toBeInTheDocument();
  });
});

describe("AdvancedOrderSection save", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("enables Save Order only while the order differs from the saved one", async () => {
    setAuth({ permissions: ["config:read", "config:write", "books:read"] });
    vi.spyOn(API, "request").mockImplementation(async (_method, path) =>
      path === "/plugins/order/metadataEnricher"
        ? [
            { scope: "shisho", plugin_id: "first", mode: "enabled" },
            { scope: "shisho", plugin_id: "second", mode: "enabled" },
          ]
        : [],
    );
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

    renderSection();

    const save = await screen.findByRole("button", { name: "Save Order" });
    expect(save).toBeDisabled();

    const [firstMode] = screen.getAllByRole("combobox", {
      name: /^When .+ runs$/,
    });
    await user.click(firstMode);
    await user.click(screen.getByRole("option", { name: /^Never/ }));
    expect(save).toBeEnabled();

    // Setting the mode back matches the saved order again.
    await user.click(firstMode);
    await user.click(
      screen.getByRole("option", { name: /^For every new file/ }),
    );
    expect(save).toBeDisabled();
  });

  it("mentions manual identification only for metadata enrichers", async () => {
    setAuth({ permissions: ["config:read", "config:write", "books:read"] });
    vi.spyOn(API, "request").mockImplementation(async (_method, path) =>
      path === "/plugins/order/fileParser"
        ? [{ scope: "shisho", plugin_id: "parser", mode: "enabled" }]
        : [],
    );
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

    renderSection();

    await user.click(
      await screen.findByRole("combobox", { name: "When shisho/parser runs" }),
    );
    const options = screen.getAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual([
      "For every new file",
      "NeverPlugin is inactive for this hook",
    ]);
  });

  it("shows a stored manual-only mode on a non-enricher hook as Never", async () => {
    setAuth({ permissions: ["config:read", "config:write", "books:read"] });
    vi.spyOn(API, "request").mockImplementation(async (_method, path) =>
      path === "/plugins/order/fileParser"
        ? [{ scope: "shisho", plugin_id: "parser", mode: "manual_only" }]
        : [],
    );

    renderSection();

    expect(
      await screen.findByRole("combobox", { name: "When shisho/parser runs" }),
    ).toHaveTextContent("Never");
  });

  it("shows only the mode's name in its select, not the description", async () => {
    setAuth({ permissions: ["config:read", "config:write", "books:read"] });
    vi.spyOn(API, "request").mockImplementation(async (_method, path) =>
      path === "/plugins/order/metadataEnricher"
        ? [
            { scope: "shisho", plugin_id: "first", mode: "enabled" },
            { scope: "shisho", plugin_id: "second", mode: "manual_only" },
          ]
        : [],
    );
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

    renderSection();

    const [first, second] = await screen.findAllByRole("combobox", {
      name: /^When .+ runs$/,
    });
    // The description under each option would set the trigger's width and
    // push the row past a phone's screen.
    expect(first).toHaveTextContent("For every new file");
    expect(first).not.toHaveTextContent(/manual identification/);
    expect(second).toHaveTextContent("Only when manually identifying");
    expect(second).not.toHaveTextContent(/Skipped/);

    await user.click(first);
    await user.click(screen.getByRole("option", { name: /^Never/ }));
    expect(first).toHaveTextContent("Never");
    expect(first).not.toHaveTextContent(/inactive/);
  });

  it("names the move buttons and enables Save Order after a move", async () => {
    setAuth({ permissions: ["config:read", "config:write", "books:read"] });
    vi.spyOn(API, "request").mockImplementation(async (_method, path) =>
      path === "/plugins/order/metadataEnricher"
        ? [
            { scope: "shisho", plugin_id: "first", mode: "enabled" },
            { scope: "shisho", plugin_id: "second", mode: "enabled" },
          ]
        : [],
    );
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

    renderSection();

    const save = await screen.findByRole("button", { name: "Save Order" });
    const up = screen.getAllByRole("button", { name: /^Move .+ up$/ });
    const down = screen.getAllByRole("button", { name: /^Move .+ down$/ });
    expect(up).toHaveLength(2);
    expect(up[0]).toBeDisabled();
    expect(down[1]).toBeDisabled();

    await user.click(down[0]);
    expect(save).toBeEnabled();
  });
});

describe("AdvancedOrderSection load failure", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("shows the fallback for a server fault and retries on request", async () => {
    setAuth({ permissions: ["config:read", "books:read"] });
    let orderCalls = 0;
    vi.spyOn(API, "request").mockImplementation(async (_method, path) => {
      if (path === "/plugins/order/metadataEnricher") {
        orderCalls += 1;
        if (orderCalls === 1)
          throw new ShishoAPIError(
            "Internal Server Error",
            "internal_server_error",
            500,
          );
      }
      return [];
    });

    renderSection();

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/^Failed to load plugin order/);
    expect(screen.queryByText(/Internal Server Error/)).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(await screen.findByText("Hook Type")).toBeInTheDocument();
    expect(orderCalls).toBe(2);
  });
});
