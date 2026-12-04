import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { setAuth } from "@/testing/auth";
import { rejectingMutate, REJECTION_MESSAGE } from "@/testing/mutations";
import type { PluginRepository, SyncRepositoryResponse } from "@/types";

import { AdvancedRepositoriesSection } from "./AdvancedRepositoriesSection";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const add = vi.hoisted(() => ({
  mutate: undefined as unknown as (...args: never[]) => void,
}));
const repos = vi.hoisted(() => ({ data: [] as PluginRepository[] }));
const sync = vi.hoisted(() => ({
  mutate: (() => {}) as (...args: never[]) => void,
}));

vi.mock("@/hooks/queries/plugins", () => ({
  usePluginRepositories: () => ({
    data: repos.data,
    isLoading: false,
    error: null,
  }),
  useAddRepository: () => ({ mutate: add.mutate, isPending: false }),
  useRemoveRepository: () => ({ mutate: vi.fn(), isPending: false }),
  useSyncRepository: () => ({ mutate: sync.mutate, isPending: false }),
}));

beforeEach(() => {
  repos.data = [];
  sync.mutate = () => {};
  setAuth({ permissions: ["config:read", "config:write"] });
});

describe("AdvancedRepositoriesSection", () => {
  it("enables Add only once both URL and scope are filled", async () => {
    add.mutate = vi.fn();
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(<AdvancedRepositoriesSection />);

    const addButton = screen.getByRole("button", { name: /add/i });
    expect(addButton).toBeDisabled();

    const scope = screen.getByPlaceholderText("my-scope");
    await user.type(scope, "mine");
    expect(addButton).toBeDisabled();

    await user.type(
      screen.getByPlaceholderText("https://example.com/plugins/index.json"),
      "https://example.com/index.json",
    );
    expect(addButton).toBeEnabled();

    await user.clear(scope);
    await user.type(scope, "   ");
    expect(addButton).toBeDisabled();
  });

  it("says any https:// host is allowed", () => {
    render(<AdvancedRepositoriesSection />);
    expect(screen.getByLabelText("Repository URL")).toHaveAccessibleDescription(
      "Any https:// URL. The plugin downloads it lists must be on the same host.",
    );
  });

  it("toasts when adding a repository fails", async () => {
    const error = vi.spyOn(toast, "error");
    add.mutate = rejectingMutate();
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(<AdvancedRepositoriesSection />);

    await user.type(
      screen.getByPlaceholderText("https://example.com/plugins/index.json"),
      "https://example.com/index.json",
    );
    await user.type(screen.getByPlaceholderText("my-scope"), "mine");
    await user.click(screen.getByRole("button", { name: /add/i }));

    expect(add.mutate).toHaveBeenCalled();
    expect(error).toHaveBeenCalledWith(REJECTION_MESSAGE, undefined);
  });

  it("warns at sync about versions skipped for a download on another host", async () => {
    const forge: PluginRepository = {
      url: "https://forge.example.com/index.json",
      scope: "mine",
      name: "Forge",
      is_official: false,
      enabled: true,
    };
    repos.data = [forge];
    const reason =
      "invalid download URL: the download is on cdn.example.com, but the repository index is on forge.example.com, and a repository's downloads must be on its index's host";
    sync.mutate = vi.fn(
      (
        _vars: { scope: string },
        opts: { onSuccess: (res: SyncRepositoryResponse) => void },
      ) =>
        opts.onSuccess({
          ...forge,
          skipped_versions: [{ plugin_id: "forged", version: "2.0.0", reason }],
        }),
    ) as never;
    const warning = vi.spyOn(toast, "warning");
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    render(<AdvancedRepositoriesSection />);

    await user.click(screen.getByRole("button", { name: "Sync repository" }));

    expect(warning).toHaveBeenCalledTimes(1);
    const [title, options] = warning.mock.calls[0];
    expect(title).toBe("Synced Forge, but skipped 1 version it can't install.");
    render(<>{(options as { description: React.ReactNode }).description}</>);
    expect(screen.getByText(`forged 2.0.0: ${reason}`)).toBeInTheDocument();
  });
});
