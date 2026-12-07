import { useAuth } from "@/hooks/useAuth";
import type { Requirement } from "@/utils/permissions";

/**
 * Whether the signed-in role meets `requirement`, such as
 * `useCan("books:write")`, `useCan(["jobs:read", "jobs:write"])` or
 * `useCan(anyOf("shares:read", "shares:write"))`. Code that cannot call a hook
 * per check uses `can` from `useAuth()`.
 */
export const useCan = (requirement: Requirement): boolean =>
  useAuth().can(requirement);

/**
 * Whether the signed-in user has access to every library. A job that covers
 * every library, such as a scan of all of them, Scan for new metadata, or a
 * review recompute, needs it on top of its Jobs permissions, so pages offer
 * those only when this is true.
 */
export const useHasAllLibraryAccess = (): boolean => {
  const { user } = useAuth();
  return user !== null && !user.library_access;
};
