import type { PermissionInput, Role } from "@/types";

/**
 * Sorts roles with system roles first (admin, editor, viewer)
 * followed by custom roles in alphabetical order.
 */
export function sortRoles(roles: Role[]): Role[] {
  return [...roles].sort((a, b) => {
    const order: Record<string, number> = { admin: 0, editor: 1, viewer: 2 };
    const aOrder = order[a.name.toLowerCase()] ?? 99;
    const bOrder = order[b.name.toLowerCase()] ?? 99;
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
