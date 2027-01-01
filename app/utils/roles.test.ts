import { describe, expect, it } from "vitest";

import type { Role } from "@/types";
import * as models from "@/types/generated/models";

import { BUILT_IN_ROLE_ORDER, samePermissions, sortRoles } from "./roles";

const makeRole = (id: number, name: string, is_system = false): Role => ({
  id,
  name,
  description: null,
  is_system,
  created_at: "2024-01-01T00:00:00Z",
  updated_at: "2024-01-01T00:00:00Z",
});

describe("sortRoles", () => {
  it("sorts system roles from most to least access", () => {
    const roles = [
      makeRole(1, "Viewer", true),
      makeRole(2, "Admin", true),
      makeRole(3, "Editor", true),
      makeRole(4, "Librarian", true),
    ];

    const sorted = sortRoles(roles);

    expect(sorted.map((r) => r.name)).toEqual([
      "Admin",
      "Librarian",
      "Editor",
      "Viewer",
    ]);
  });

  it("gives every built-in role a deliberate place", () => {
    const builtIn = Object.entries(models)
      .filter(([name]) => /^Role[A-Z]/.test(name))
      .map(([, value]) => value);

    expect([...BUILT_IN_ROLE_ORDER].sort()).toEqual([...builtIn].sort());
    // sortRoles lowercases the role's name before looking it up.
    for (const name of BUILT_IN_ROLE_ORDER) {
      expect(name).toBe(name.toLowerCase());
    }
  });

  it("sorts a custom role named like a built-in one with the custom roles", () => {
    // A custom "Editor" made before the built-in editor role existed was
    // never renamed, so both can be in the list.
    const roles = [
      makeRole(1, "Admin", true),
      makeRole(2, "Editor"),
      makeRole(3, "Viewer", true),
      makeRole(4, "Alpha Role"),
      makeRole(5, "editor", true),
    ];

    const sorted = sortRoles(roles);

    expect(sorted.map((r) => r.name)).toEqual([
      "Admin",
      "editor",
      "Viewer",
      "Alpha Role",
      "Editor",
    ]);
  });

  it("is case-insensitive for system role names", () => {
    const roles = [
      makeRole(1, "VIEWER", true),
      makeRole(2, "admin", true),
      makeRole(3, "eDiToR", true),
    ];

    const sorted = sortRoles(roles);

    expect(sorted.map((r) => r.name)).toEqual(["admin", "eDiToR", "VIEWER"]);
  });

  it("places custom roles after system roles", () => {
    const roles = [
      makeRole(1, "Custom Role"),
      makeRole(2, "Admin", true),
      makeRole(3, "Another Custom"),
    ];

    const sorted = sortRoles(roles);

    expect(sorted.map((r) => r.name)).toEqual([
      "Admin",
      "Another Custom",
      "Custom Role",
    ]);
  });

  it("sorts custom roles alphabetically", () => {
    const roles = [
      makeRole(1, "Zebra Role"),
      makeRole(2, "Alpha Role"),
      makeRole(3, "Middle Role"),
    ];

    const sorted = sortRoles(roles);

    expect(sorted.map((r) => r.name)).toEqual([
      "Alpha Role",
      "Middle Role",
      "Zebra Role",
    ]);
  });

  it("handles mixed system and custom roles", () => {
    const roles = [
      makeRole(1, "Custom B"),
      makeRole(2, "Viewer", true),
      makeRole(3, "Custom A"),
      makeRole(4, "Admin", true),
      makeRole(5, "Editor", true),
    ];

    const sorted = sortRoles(roles);

    expect(sorted.map((r) => r.name)).toEqual([
      "Admin",
      "Editor",
      "Viewer",
      "Custom A",
      "Custom B",
    ]);
  });

  it("returns empty array for empty input", () => {
    expect(sortRoles([])).toEqual([]);
  });

  it("does not mutate the original array", () => {
    const roles = [makeRole(1, "Viewer", true), makeRole(2, "Admin", true)];
    const original = [...roles];

    sortRoles(roles);

    expect(roles).toEqual(original);
  });
});

describe("samePermissions", () => {
  it("ignores order, since the matrix appends a permission ticked again", () => {
    const read = { resource: "books", operation: "read" };
    const write = { resource: "books", operation: "write" };
    expect(samePermissions([read, write], [write, read])).toBe(true);
    expect(samePermissions([read], [read, write])).toBe(false);
    expect(samePermissions([read, read], [read, write])).toBe(false);
    expect(samePermissions([], [])).toBe(true);
  });
});
