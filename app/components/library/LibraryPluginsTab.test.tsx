import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { LibraryPluginOrderPlugin } from "@/hooks/queries/plugins";

import LibraryPluginsTab from "./LibraryPluginsTab";

const plugins: LibraryPluginOrderPlugin[] = [
  { scope: "shisho", id: "alpha", name: "Alpha", mode: "enabled" },
  { scope: "shisho", id: "beta", name: "Beta", mode: "enabled" },
];

let savePending = false;

vi.mock("@/hooks/queries/plugins", () => ({
  useLibraryPluginOrder: () => ({
    data: { customized: true, plugins },
    error: null,
    isLoading: false,
  }),
  useSetLibraryPluginOrder: () => ({ mutate: vi.fn(), isPending: savePending }),
  useResetLibraryPluginOrder: () => ({ mutate: vi.fn(), isPending: false }),
}));

const createUser = () =>
  userEvent.setup({ advanceTimers: vi.advanceTimersByTime });

const moveAlphaDown = async (user: ReturnType<typeof createUser>) => {
  await user.click(screen.getByRole("button", { name: "Move Alpha down" }));
};

describe("LibraryPluginsTab Save button", () => {
  beforeEach(() => {
    savePending = false;
  });

  it("is disabled until the order changes", async () => {
    const user = createUser();
    render(<LibraryPluginsTab libraryId="1" />);
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();

    await moveAlphaDown(user);

    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
  });

  it("is disabled while the save is pending", async () => {
    const user = createUser();
    const { rerender } = render(<LibraryPluginsTab libraryId="1" />);
    await moveAlphaDown(user);
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();

    savePending = true;
    rerender(<LibraryPluginsTab libraryId="1" />);

    expect(screen.getByRole("button", { name: "Saving..." })).toBeDisabled();
  });
});

describe("LibraryPluginsTab control names", () => {
  it("names each plugin's controls after the plugin", () => {
    render(<LibraryPluginsTab libraryId="1" />);

    expect(
      screen.getByRole("combobox", { name: "When Alpha runs" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("combobox", { name: "When Beta runs" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Move Beta up" }),
    ).toBeInTheDocument();
  });
});
