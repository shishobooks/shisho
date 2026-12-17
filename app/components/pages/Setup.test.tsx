import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { newSetupDraft, saveSetupDraft } from "@/components/setup/setupDraft";
import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";

import Setup from "./Setup";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const renderAccountStep = () => {
  const router = createMemoryRouter(
    [
      { path: "/setup", element: <Setup /> },
      { path: "/setup/library", element: <p>Library step</p> },
      { path: "/", element: <p>The app</p> },
    ],
    { initialEntries: ["/setup"] },
  );
  render(<RouterProvider router={router} />);
  return router;
};

afterEach(() => {
  toast.dismiss();
  vi.restoreAllMocks();
});

it.each([
  ["ab", "password123", "A username needs at least 3 characters"],
  ["testadmin", "short", "Password must be at least 8 characters"],
  ["", "password123", "Username is required"],
  ["testadmin", "", "Password is required"],
])(
  "rejects username %j and password %j",
  async (username, password, message) => {
    setAuth({ user: null, needsSetup: true });
    const request = vi
      .spyOn(API, "request")
      .mockRejectedValue(new Error("unexpected request"));
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const router = renderAccountStep();

    if (username) await user.type(screen.getByLabelText("Username"), username);
    if (password) {
      await user.type(screen.getByLabelText("Password"), password);
      await user.type(screen.getByLabelText("Confirm Password"), password);
    }
    await user.click(
      screen.getByRole("button", { name: "Create Admin Account" }),
    );

    expect(await screen.findByText(message)).toBeVisible();
    expect(request).not.toHaveBeenCalled();
    expect(router.state.location.pathname).toBe("/setup");
  },
);

describe("Setup account step", () => {
  beforeEach(() => {
    window.localStorage.clear();
    setAuth({
      permissions: ["libraries:write"],
      user: { id: 1, username: "admin" },
    });
  });

  afterEach(() => window.localStorage.clear());

  it("sends an admin partway through Setup on to the library step", () => {
    saveSetupDraft({ ...newSetupDraft(1), name: "Books" });

    const router = renderAccountStep();

    expect(router.state.location.pathname).toBe("/setup/library");
    expect(screen.getByText("Library step")).toBeInTheDocument();
  });

  it("sends anyone else into the app", () => {
    // A draft another user on this browser left behind isn't theirs.
    saveSetupDraft({ ...newSetupDraft(2), name: "Theirs" });

    const router = renderAccountStep();

    expect(router.state.location.pathname).toBe("/");
  });
});
