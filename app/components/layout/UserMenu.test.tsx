import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  createMemoryRouter,
  MemoryRouter,
  RouterProvider,
} from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { GettingStartedPanelProvider } from "@/contexts/GettingStarted";
import { auth, setAuth } from "@/testing/auth";

import UserMenu from "./UserMenu";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

// The menu's Getting Started entry restores the list and opens its panel.
const renderWithProviders = (ui: React.ReactNode) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <GettingStartedPanelProvider>{ui}</GettingStartedPanelProvider>
    </QueryClientProvider>,
  );

const openMenu = async () => {
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
  renderWithProviders(
    <MemoryRouter>
      <UserMenu />
    </MemoryRouter>,
  );
  await user.click(screen.getByRole("button", { name: "Account menu" }));
};

const administration = () =>
  screen.queryByRole("menuitem", { name: "Administration" });

describe("UserMenu", () => {
  beforeEach(() => setAuth());
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("links to Administration when an administration page is permitted", async () => {
    setAuth({ permissions: ["books:read", "libraries:read"] });
    await openMenu();

    expect(administration()).toHaveAttribute("href", "/admin");
  });

  it("hides Administration when no administration page is permitted", async () => {
    setAuth({ permissions: ["books:read", "series:read", "people:read"] });
    await openMenu();

    expect(
      screen.getByRole("menuitem", { name: "Preferences" }),
    ).toBeInTheDocument();
    expect(administration()).toBeNull();
  });

  it("hides Administration in Demo Mode", async () => {
    setAuth({ permissions: ["books:read", "libraries:read"], demoMode: true });
    await openMenu();

    expect(
      screen.getByRole("menuitem", { name: "Preferences" }),
    ).toBeInTheDocument();
    expect(administration()).toBeNull();
  });

  it("counts Unlinked Read-throughs with a suggested book on Reading History", async () => {
    vi.stubGlobal("__APP_VERSION__", "test");
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) =>
      String(input).startsWith("/api/reading/history/suggestions/count")
        ? Response.json({ count: 2 })
        : Response.json({}),
    );
    setAuth({ permissions: ["books:read"] });
    await openMenu();

    const item = await screen.findByRole("menuitem", {
      name: "Reading History, 2 with a suggested book",
    });
    expect(item).toHaveAttribute("href", "/reading-history");
    expect(item).toHaveTextContent("2");
    // Nothing shows on the menu button itself.
    expect(
      screen.getByRole("button", { name: "Account menu", hidden: true }),
    ).not.toHaveTextContent("2");
  });

  it("shows no count when nothing is suggested", async () => {
    vi.stubGlobal("__APP_VERSION__", "test");
    vi.spyOn(globalThis, "fetch").mockImplementation(async () =>
      Response.json({ count: 0 }),
    );
    setAuth({ permissions: ["books:read"] });
    await openMenu();

    await waitFor(() => expect(globalThis.fetch).toHaveBeenCalled());
    expect(
      screen.getByRole("menuitem", { name: "Reading History" }),
    ).toHaveTextContent(/^Reading History$/);
  });

  // Signing out re-renders the signed-in page as signed out, and its route
  // guard sends it to /login?redirect=... in place. The menu's own move to
  // /login replaces that entry, so Back skips the sign-in page.
  it("leaves a single sign-in page in history on Sign out", async () => {
    const router = createMemoryRouter(
      [
        { path: "/", element: <p>Home</p> },
        { path: "/books", element: <UserMenu /> },
        { path: "/login", element: <p>Sign in</p> },
      ],
      { initialEntries: ["/", "/books"], initialIndex: 1 },
    );
    auth.logout.mockImplementation(async () => {
      await router.navigate("/login?redirect=%2Fbooks", { replace: true });
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderWithProviders(<RouterProvider router={router} />);
    await user.click(screen.getByRole("button", { name: "Account menu" }));
    await user.click(screen.getByRole("menuitem", { name: "Sign out" }));
    await waitFor(() => expect(router.state.location.search).toBe(""));
    expect(router.state.location.pathname).toBe("/login");

    await act(() => router.navigate(-1));
    expect(router.state.location.pathname).toBe("/");
  });
});
