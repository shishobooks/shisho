import {
  keepPreviousData,
  MutationCache,
  QueryClient,
  type Query,
} from "@tanstack/react-query";

import { ShishoAPIError } from "./api";

/**
 * The `meta` of a query that gathers many kinds of records, such as the
 * header's search: any edit, or a finished scan, marks it stale, rather than
 * every mutation that could change one of those records naming it.
 */
export const STALE_AFTER_ANY_EDIT = { staleAfterAnyEdit: true } as const;

export const invalidateStaleAfterAnyEdit = async (client: QueryClient) => {
  const filters = {
    predicate: (query: Query) => query.meta?.staleAfterAnyEdit === true,
  };
  // A request already under way may have read the records before the edit,
  // and its answer would mark the query fresh, so it's dropped first.
  await client.cancelQueries(filters);
  await client.invalidateQueries(filters);
};

export const queryClient = new QueryClient({
  // Not awaited, so a mutation never waits on these refetches.
  mutationCache: new MutationCache({
    onSuccess: () => {
      void invalidateStaleAfterAnyEdit(queryClient);
    },
  }),
  defaultOptions: {
    queries: {
      placeholderData: keepPreviousData,
      // Retry transient failures up to three times, not authentication,
      // permission, missing-resource, or validation errors.
      retry: (failureCount: number, err: unknown) => {
        if (err instanceof ShishoAPIError) {
          return (
            failureCount < 3 &&
            err.status !== 401 &&
            err.status !== 403 &&
            // One of a list of statuses, not a Not Found branch.
            // eslint-disable-next-line no-restricted-syntax
            err.status !== 404 &&
            err.status !== 422
          );
        }
        return failureCount < 3;
      },
      refetchOnMount: "always",
      staleTime: Infinity,
    },
  },
});
