import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";

import { useMobileNav } from "@/contexts/MobileNav";
import { API } from "@/libraries/api";
import { ALL_PERMISSIONS, setAuth } from "@/testing/auth";
import type { UpdateCheckResponse } from "@/types/generated/updatecheck";

import MobileDrawer from "./MobileDrawer";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

vi.mock("@/contexts/MobileNav", () => ({
  useMobileNav: vi.fn(),
}));

const upToDate: UpdateCheckResponse = {
  current_version: "0.8.0",
  latest_version: "0.8.0",
  releases_behind: 0,
  update_available: false,
};

let isOpen = false;
const server = {
  libraries: [] as unknown[],
  lists: [] as unknown[],
  updateCheck: upToDate,
};

beforeAll(() => {
  // The web app's own build, which differs from the server's in development.
  // @ts-expect-error - global defined by Vite
  globalThis.__APP_VERSION__ = "0.12.0";
});

beforeEach(() => {
  isOpen = false;
  server.libraries = [];
  server.lists = [];
  server.updateCheck = upToDate;
  setAuth({
    permissions: ALL_PERMISSIONS,
    user: { username: "admin", role_name: "Admin", server_version: "dev" },
  });
  vi.mocked(useMobileNav).mockImplementation(
    () =>
      ({
        isOpen,
        open: vi.fn(),
        close: vi.fn(),
        toggle: vi.fn(),
      }) as never,
  );
});

afterEach(() => vi.restoreAllMocks());

const stubRequests = () =>
  vi.spyOn(API, "request").mockImplementation(async (_method, path) => {
    if (path === "/user/libraries") return server.libraries;
    if (path === "/update-check") return server.updateCheck;
    if (path === "/lists") {
      return { items: server.lists, total: server.lists.length };
    }
    return {};
  });

const renderDrawer = (path: string, queryClient = new QueryClient()) => {
  const request = stubRequests();
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[path]}>
        <MobileDrawer />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return request;
};

const getDrawer = () =>
  screen.getByRole("complementary", { name: "Mobile navigation" });

const getActiveLabels = () =>
  within(getDrawer())
    .getAllByRole("link")
    .filter((link) => link.classList.contains("bg-primary/10"))
    .map((link) => link.textContent);

describe("MobileDrawer", () => {
  it("casts no shadow while closed", () => {
    renderDrawer("/admin/review-criteria");

    expect(getDrawer()).not.toHaveClass("shadow-2xl");
  });

  it("casts a shadow while open", () => {
    isOpen = true;
    renderDrawer("/admin/review-criteria");

    expect(getDrawer()).toHaveClass("shadow-2xl");
  });

  it.each([
    ["/admin/server", "Server"],
    ["/admin/sharing", "Sharing"],
    ["/admin/users/3", "Users"],
  ])("highlights exactly one item on %s", (path, expected) => {
    isOpen = true;
    renderDrawer(path);

    expect(getActiveLabels()).toEqual([expected]);
  });

  it("highlights Administration when no admin item matches the page", () => {
    // /admin has no page of its own (it redirects to the first permitted
    // one), so no admin item matches it.
    setAuth({
      permissions: ["users:read", "users:write"],
      user: { username: "manager", role_name: "Manager" },
    });
    isOpen = true;
    renderDrawer("/admin");

    expect(getActiveLabels()).toEqual(["Administration"]);
  });

  it("highlights only Lists outside settings pages", () => {
    isOpen = true;
    renderDrawer("/lists");

    expect(getActiveLabels()).toEqual(["Lists"]);
  });

  it("shows the version while the server is up to date", async () => {
    isOpen = true;
    const request = renderDrawer("/lists");

    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        "GET",
        "/update-check",
        null,
        null,
        expect.anything(),
      ),
    );
    expect(within(getDrawer()).getByText("shisho")).toBeInTheDocument();
    // The server's version, which plugins' minimum versions are checked
    // against, not the page's build.
    expect(within(getDrawer()).getByText("dev")).toBeInTheDocument();
    expect(within(getDrawer()).queryByText("0.12.0")).not.toBeInTheDocument();
  });

  it("replaces the version with a newer release's notes link", async () => {
    server.updateCheck = {
      current_version: "0.7.0",
      latest_version: "0.8.0",
      releases_behind: 1,
      update_available: true,
    };
    isOpen = true;
    renderDrawer("/lists");

    const notice = (
      await within(getDrawer()).findByText("Update available")
    ).closest("a");
    expect(notice).toHaveAttribute(
      "href",
      "https://github.com/shishobooks/shisho/releases",
    );
    expect(notice).toHaveTextContent("0.7.0 → 0.8.0");
    expect(notice).toHaveTextContent("1 release behind");
    expect(within(getDrawer()).queryByText("shisho")).not.toBeInTheDocument();
  });
});

describe("MobileDrawer library picker", () => {
  beforeEach(() => {
    server.lists = [{ id: 3, name: "Queue", book_count: 2 }];
  });

  it("offers the role's libraries without Libraries Read", async () => {
    setAuth({
      permissions: ["books:read"],
      user: { username: "reader", role_name: "Reader" },
    });
    server.libraries = [{ id: 1, name: "Fiction" }];
    renderDrawer("/libraries/1/books/7");

    expect(await within(getDrawer()).findByText("Fiction")).toBeInTheDocument();
  });

  it("requests no libraries and shows none for a role without Books Read", async () => {
    setAuth({
      permissions: ["shares:read"],
      user: { username: "reader", role_name: "Shares Only" },
    });
    // A Device's scope picker fills the same cache.
    const queryClient = new QueryClient();
    queryClient.setQueryData(["UserLibraries"], [{ id: 1, name: "Fiction" }]);
    const request = renderDrawer("/lists/3", queryClient);

    await waitFor(() =>
      expect(request.mock.calls.map((call) => call[1])).toContain("/lists"),
    );
    expect(request.mock.calls.map((call) => call[1])).not.toContain(
      "/user/libraries",
    );
    expect(within(getDrawer()).queryByText("Fiction")).not.toBeInTheDocument();
    // Lists stay reachable from the drawer's own nav item.
    expect(
      within(getDrawer()).getByRole("link", { name: "Lists" }),
    ).toBeInTheDocument();
  });

  it("marks the current library, list, and page for screen readers", async () => {
    setAuth({
      permissions: ["books:read"],
      user: { username: "reader", role_name: "Reader" },
    });
    server.libraries = [
      { id: 1, name: "Fiction" },
      { id: 2, name: "Comics" },
    ];
    isOpen = true;
    stubRequests();
    // The drawer reads the library from the route params.
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={["/libraries/1/books/7"]}>
          <Routes>
            <Route element={<MobileDrawer />} path="/libraries/:libraryId/*" />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    const drawer = getDrawer();
    const fiction = await within(drawer).findByRole("button", {
      name: "Fiction",
    });
    expect(fiction).toHaveAttribute("aria-current", "true");
    expect(
      within(drawer).getByRole("button", { name: "Comics" }),
    ).not.toHaveAttribute("aria-current");
    const current = within(drawer)
      .getAllByRole("link")
      .filter((link) => link.getAttribute("aria-current") === "page");
    expect(current.map((link) => link.textContent)).toEqual(getActiveLabels());
    expect(current).toHaveLength(1);
  });

  it("marks the current list as the current page", async () => {
    isOpen = true;
    renderDrawer("/lists/3");

    const link = await within(getDrawer()).findByRole("link", {
      name: /Queue/,
    });
    expect(link).toHaveAttribute("aria-current", "page");
  });

  it("leads the Lists section with To Read, current on its page", async () => {
    setAuth({
      permissions: ["books:read"],
      user: { username: "reader", role_name: "Reader" },
    });
    isOpen = true;
    renderDrawer("/to-read");

    const drawer = getDrawer();
    const toRead = await within(drawer).findByRole("link", {
      name: /^To Read/,
    });
    expect(toRead).toHaveAttribute("href", "/to-read");
    expect(toRead).toHaveAttribute("aria-current", "page");
    expect(
      within(drawer).getByRole("button", { name: /To Read/ }),
    ).toHaveAttribute("aria-expanded");
  });

  it("leaves To Read out for a role without Books Read", async () => {
    setAuth({
      permissions: ["shares:read"],
      user: { username: "reader", role_name: "Shares Only" },
    });
    isOpen = true;
    renderDrawer("/lists/3");

    await within(getDrawer()).findByRole("link", { name: /Queue/ });
    expect(
      within(getDrawer()).queryByRole("link", { name: /^To Read/ }),
    ).not.toBeInTheDocument();
  });
});
