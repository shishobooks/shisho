import {
  RoleAdmin,
  RoleEditor,
  RoleLibrarian,
  RoleViewer,
  type PermissionInput,
  type Role,
} from "@/types";

/**
 * The order built-in roles are shown in, from most to least access. A new
 * built-in role needs a place here; a test fails until it has one.
 */
export const BUILT_IN_ROLE_ORDER: readonly string[] = [
  RoleAdmin,
  RoleLibrarian,
  RoleEditor,
  RoleViewer,
];

/**
 * Sorts roles with built-in roles first, in BUILT_IN_ROLE_ORDER, followed by
 * custom roles in alphabetical order. A custom role named like a built-in one
 * still sorts with the custom roles.
 */
export function sortRoles(roles: Role[]): Role[] {
  const rank = (role: Role) => {
    const index = role.is_system
      ? BUILT_IN_ROLE_ORDER.indexOf(role.name.toLowerCase())
      : -1;
    return index === -1 ? BUILT_IN_ROLE_ORDER.length : index;
  };
  return [...roles].sort((a, b) => {
    const aOrder = rank(a);
    const bOrder = rank(b);
    if (aOrder !== bOrder) return aOrder - bOrder;
    return a.name.localeCompare(b.name);
  });
}

/**
 * True when two permission lists grant the same permissions. Order doesn't
 * count, since the permission matrix appends a permission ticked again.
 */
export function samePermissions(
  a: PermissionInput[],
  b: PermissionInput[],
): boolean {
  const keys = (list: PermissionInput[]) =>
    list.map((p) => `${p.resource}:${p.operation}`).sort();
  const [ka, kb] = [keys(a), keys(b)];
  return ka.length === kb.length && ka.every((key, i) => key === kb[i]);
}
