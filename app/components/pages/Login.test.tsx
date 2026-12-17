import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { auth, setAuth } from "@/testing/auth";

import Login from "./Login";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const renderLogin = (path = "/login") => {
  const router = createMemoryRouter(
    [
      { path: "/login", element: <Login /> },
      { path: "*", element: null },
    ],
    { initialEntries: [path] },
  );
  render(<RouterProvider router={router} />);
  return router;
};

afterEach(() => {
  toast.dismiss();
});

it.each([
  ["Username", "testadmin"],
  ["Password", "password123"],
])("rejects a login with only the %s filled in", async (field, value) => {
  setAuth({ user: null });
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
  const router = renderLogin();

  await user.type(screen.getByLabelText(field), value);
  await user.click(screen.getByRole("button", { name: "Sign in" }));

  expect(
    await screen.findByText("Please enter both username and password"),
  ).toBeVisible();
  expect(auth.login).not.toHaveBeenCalled();
  expect(router.state.location.pathname).toBe("/login");
});

describe("Login Demo Mode", () => {
  beforeEach(() => {
    setAuth({ demoMode: true, user: null });
  });

  it("shows the demo notice and pre-fills the shared credentials", () => {
    renderLogin();

    expect(
      screen.getByText(
        "This is a read-only public demo of Shisho. Sign in with the pre-filled credentials. Changes and downloads are disabled.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Username")).toHaveValue("demo");
    expect(screen.getByLabelText("Password")).toHaveValue("shishodemo");
  });

  it("does not show or pre-fill demo details outside Demo Mode", () => {
    setAuth({ user: null });

    renderLogin();

    expect(
      screen.queryByText(/read-only public demo/i),
    ).not.toBeInTheDocument();
    expect(screen.getByLabelText("Username")).toHaveValue("");
    expect(screen.getByLabelText("Password")).toHaveValue("");
  });
});

describe("Login redirect", () => {
  beforeEach(() => {
    setAuth({ user: { id: 1 } });
  });

  it("sends a signed-in user to the in-app page it names", async () => {
    const router = renderLogin("/login?redirect=%2Flists");

    await waitFor(() => expect(router.state.location.pathname).toBe("/lists"));
  });

  it("sends a signed-in user home instead of to another site", async () => {
    const router = renderLogin("/login?redirect=%2F%2Fevil.example");

    await waitFor(() => expect(router.state.location.pathname).toBe("/"));
  });
});
