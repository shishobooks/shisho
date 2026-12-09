import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";

import { QueryKey as ReadingQueryKey } from "./reading";
import { useUpdateUserSettings } from "./settings";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

describe("useUpdateUserSettings", () => {
  // Reading Stats count days, and Reading History years, in the user's time
  // zone, so a new zone has to refresh both.
  it("refreshes Reading Stats and Reading History when the time zone changes", async () => {
    setAuth({ permissions: ["books:read"] });
    const request = vi
      .spyOn(API, "request")
      .mockResolvedValue({ time_zone: "UTC" });
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, "invalidateQueries");
    const { result } = renderHook(() => useUpdateUserSettings(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    });

    await act(() => result.current.mutateAsync({ time_zone: "UTC" }));

    expect(invalidate).toHaveBeenCalledWith({
      queryKey: [ReadingQueryKey.ReadingStats],
    });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: [ReadingQueryKey.ReadingHistory],
    });
    request.mockRestore();
  });
});
