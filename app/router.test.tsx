import { render, screen } from "@testing-library/react";
import {
  createMemoryRouter,
  Outlet,
  RouterProvider,
  type RouteObject,
} from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { setAuth } from "@/testing/auth";
import type { Permission } from "@/utils/permissions";

import { routes } from "./router";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

// Stand in for the layouts and pages so only the route guards run.
vi.mock("@/components/pages/Root", () => ({ default: () => <Outlet /> }));
vi.mock("@/components/pages/AdminLayout", () => ({
  default: () => (
    <div data-testid="admin-layout">
      <Outlet />
    </div>
  ),
}));
vi.mock("@/components/library/TopNav", () => ({
  default: () => <div>top nav</div>,
}));
vi.mock("@/components/pages/AdminSettings", () => ({
  default: () => <div>server settings page</div>,
}));
vi.mock("@/components/pages/AdminLibraries", () => ({
  default: () => <div>libraries settings page</div>,
}));
vi.mock("@/components/pages/AdminUsers", () => ({
  default: () => <div>users settings page</div>,
}));
vi.mock("@/components/pages/Login", () => ({
  default: () => <div>login page</div>,
}));
vi.mock("@/components/pages/Home", () => ({
  default: () => <div>library home page</div>,
}));
vi.mock("@/components/pages/SeriesList", () => ({
  default: () => <div>series list page</div>,
}));
vi.mock("@/components/pages/PersonList", () => ({
  default: () => <div>people list page</div>,
}));
vi.mock("@/components/pages/GenresList", () => ({
  default: () => <div>genres list page</div>,
}));
vi.mock("@/components/pages/BookDetail", () => ({
  default: () => <div>book detail page</div>,
}));
vi.mock("@/components/pages/Preferences", () => ({
  default: () => <div>preferences page</div>,
}));
vi.mock("@/components/pages/LibrarySettings", () => ({
  default: () => <div>library settings page</div>,
}));

const renderAt = (path: string) => {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return router;
};

describe("router permission guards", () => {
  beforeEach(() => {
    setAuth();
  });

  describe("/admin index", () => {
    it("opens the first permitted administration page for a role without Config Read", async () => {
      setAuth({ permissions: ["books:read", "libraries:read"] });
      const router = renderAt("/admin");

      expect(
        await screen.findByText("libraries settings page"),
      ).toBeInTheDocument();
      expect(router.state.location.pathname).toBe("/admin/libraries");
    });

    it("opens server settings for a role with Config Read", async () => {
      setAuth({ permissions: ["config:read", "libraries:read"] });
      const router = renderAt("/admin");

      expect(
        await screen.findByText("server settings page"),
      ).toBeInTheDocument();
      expect(router.state.location.pathname).toBe("/admin/server");
    });

    it("denies access when no administration page is permitted", async () => {
      setAuth({ permissions: ["books:read"] });
      renderAt("/admin");

      expect(await screen.findByText("Access Denied")).toBeInTheDocument();
    });
  });

  describe("legacy /settings URLs", () => {
    it("redirects the index to the first permitted administration page", async () => {
      setAuth({ permissions: ["books:read", "libraries:read"] });
      const router = renderAt("/settings");

      expect(
        await screen.findByText("libraries settings page"),
      ).toBeInTheDocument();
      expect(router.state.location.pathname).toBe("/admin/libraries");
    });

    it("keeps the rest of the path and the query", async () => {
      setAuth({ permissions: ["users:read"] });
      const router = renderAt("/settings/users?page=2#top");

      expect(
        await screen.findByText("users settings page"),
      ).toBeInTheDocument();
      expect(router.state.location.pathname).toBe("/admin/users");
      expect(router.state.location.search).toBe("?page=2");
      expect(router.state.location.hash).toBe("#top");
    });
  });

  describe("Preferences", () => {
    it("redirects the old User Settings URL, keeping the hash", async () => {
      const router = renderAt("/user/settings#delivery-rules");

      expect(await screen.findByText("preferences page")).toBeInTheDocument();
      expect(router.state.location.pathname).toBe("/user/preferences");
      expect(router.state.location.hash).toBe("#delivery-rules");
    });

    it("redirects the old Security URL to the Password section", async () => {
      const router = renderAt("/user/security?redirect=%2Flists");

      expect(await screen.findByText("preferences page")).toBeInTheDocument();
      expect(router.state.location.pathname).toBe("/user/preferences");
      expect(router.state.location.search).toBe("?redirect=%2Flists");
      expect(router.state.location.hash).toBe("#password");
    });

    it("sends a user who must change their password to Preferences", async () => {
      setAuth({
        permissions: ["books:read"],
        user: { must_change_password: true },
      });
      const router = renderAt("/libraries/1");

      expect(await screen.findByText("preferences page")).toBeInTheDocument();
      expect(router.state.location.pathname).toBe("/user/preferences");
      expect(router.state.location.search).toBe("?redirect=%2Flibraries%2F1");
    });
  });

  describe("library pages", () => {
    it.each([
      ["/libraries/1", "library home page"],
      ["/libraries/1/genres", "genres list page"],
      ["/libraries/1/books/2", "book detail page"],
    ])("requires Books Read for %s", async (path, page) => {
      setAuth({ permissions: ["shares:write"] });
      renderAt(path);
      expect(await screen.findByText("Access Denied")).toBeInTheDocument();

      setAuth({ permissions: ["books:read"] });
      renderAt(path);
      expect(await screen.findByText(page)).toBeInTheDocument();
    });

    it.each<[string, Permission, string]>([
      ["/libraries/1/series", "series:read", "series list page"],
      ["/libraries/1/people", "people:read", "people list page"],
    ])("requires its own Read permission for %s", async (path, perm, page) => {
      setAuth({ permissions: ["books:read"] });
      renderAt(path);
      expect(await screen.findByText("Access Denied")).toBeInTheDocument();

      setAuth({ permissions: ["books:read", perm] });
      renderAt(path);
      expect(await screen.findByText(page)).toBeInTheDocument();
    });

    it("requires Libraries Read and Write for library settings", async () => {
      setAuth({ permissions: ["books:read", "libraries:write"] });
      renderAt("/libraries/1/settings");
      expect(await screen.findByText("Access Denied")).toBeInTheDocument();

      setAuth({
        permissions: ["books:read", "libraries:read", "libraries:write"],
      });
      renderAt("/libraries/1/settings");
      expect(
        await screen.findByText("library settings page"),
      ).toBeInTheDocument();
    });
  });
});

describe("unknown URLs", () => {
  beforeEach(() => {
    setAuth({ permissions: ["books:read"] });
  });

  it.each(["/stats", "/libraries/1/nope", "/lists/1/nope", "/login/nope"])(
    "shows Page not found with a way home for %s",
    async (path) => {
      renderAt(path);

      expect(
        await screen.findByRole("heading", {
          level: 1,
          name: "Page not found",
        }),
      ).toBeInTheDocument();
      expect(screen.getByRole("link", { name: "Go home" })).toHaveAttribute(
        "href",
        "/",
      );
      expect(screen.getByText("top nav")).toBeInTheDocument();
      expect(document.title).toBe("Page not found - Shisho");
    },
  );

  it.each(["/admin/nope", "/settings/nope"])(
    "stays in the administration pages for %s",
    async (path) => {
      renderAt(path);

      expect(
        await screen.findByRole("heading", { name: "Page not found" }),
      ).toBeInTheDocument();
      expect(screen.getByTestId("admin-layout")).toBeInTheDocument();
      expect(screen.queryByText("top nav")).not.toBeInTheDocument();
    },
  );

  it("asks someone signed out to sign in first", async () => {
    setAuth({ user: null });
    const router = renderAt("/stats");

    expect(await screen.findByText("login page")).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/login");
    expect(router.state.location.search).toBe("?redirect=%2Fstats");
  });
});

describe("route handles", () => {
  const findRoute = (
    list: RouteObject[],
    path: string,
  ): RouteObject | undefined => {
    for (const route of list) {
      if (route.path === path) return route;
      const child = route.children && findRoute(route.children, path);
      if (child) return child;
    }
    return undefined;
  };

  it("marks the reader so the new build banner stays out of it", () => {
    const reader = findRoute(
      routes,
      "libraries/:libraryId/books/:bookId/files/:fileId/read",
    );
    expect(reader?.handle).toEqual({ reader: true });
  });
});
