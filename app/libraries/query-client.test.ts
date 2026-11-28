import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";

import { ShishoAPIError } from "./api";
import { queryClient, STALE_AFTER_ANY_EDIT } from "./query-client";

describe("query retry policy", () => {
  it.each([401, 403, 404, 422])("does not retry HTTP %s", async (status) => {
    const client = new QueryClient({
      defaultOptions: queryClient.getDefaultOptions(),
    });
    const error = new ShishoAPIError("Request rejected", "rejected", status);
    const queryFn = vi.fn().mockRejectedValue(error);
    try {
      await expect(
        client.fetchQuery({ queryKey: ["rejected"], queryFn, retryDelay: 0 }),
      ).rejects.toBe(error);
      expect(queryFn).toHaveBeenCalledTimes(1);
    } finally {
      client.clear();
    }
  });

  it.each([
    new ShishoAPIError("Server unavailable", "internal_server_error", 500),
    new TypeError("Failed to fetch"),
  ])(
    "still retries transient failures up to three times: $message",
    async (error) => {
      const client = new QueryClient({
        defaultOptions: queryClient.getDefaultOptions(),
      });
      const queryFn = vi.fn().mockRejectedValue(error);
      try {
        await expect(
          client.fetchQuery({
            queryKey: ["transient"],
            queryFn,
            retryDelay: 0,
          }),
        ).rejects.toBe(error);
        expect(queryFn).toHaveBeenCalledTimes(4);
      } finally {
        client.clear();
      }
    },
  );
});

describe("queries stale after any edit", () => {
  it("are marked stale by any mutation that succeeds, and others aren't", async () => {
    const marked = queryClient.getQueryCache().build(queryClient, {
      queryKey: ["marked"],
      meta: STALE_AFTER_ANY_EDIT,
    });
    marked.setData("results");
    const other = queryClient.getQueryCache().build(queryClient, {
      queryKey: ["other"],
    });
    other.setData("results");
    try {
      await queryClient
        .getMutationCache()
        .build(queryClient, { mutationFn: async () => "saved" })
        .execute(undefined);
      expect(marked.state.isInvalidated).toBe(true);
      expect(other.state.isInvalidated).toBe(false);
    } finally {
      queryClient.clear();
    }
  });

  it("drops a request under way when the edit lands, so its answer can't mark the query fresh", async () => {
    let answer: (value: string) => void = () => {};
    const fetching = queryClient
      .fetchQuery({
        queryKey: ["slow"],
        meta: STALE_AFTER_ANY_EDIT,
        queryFn: () =>
          new Promise<string>((resolve) => {
            answer = resolve;
          }),
      })
      .catch(() => undefined);
    try {
      await queryClient
        .getMutationCache()
        .build(queryClient, { mutationFn: async () => "saved" })
        .execute(undefined);
      answer("from before the edit");
      await fetching;
      expect(queryClient.getQueryData(["slow"])).toBeUndefined();
    } finally {
      queryClient.clear();
    }
  });
});
