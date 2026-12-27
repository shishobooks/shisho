import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AuthContext } from "@/components/contexts/Auth/context";
import { QueryKey as BooksQueryKey } from "@/hooks/queries/books";
import { QueryKey as JobsQueryKey } from "@/hooks/queries/jobs";
import { QueryKey as ReadingQueryKey } from "@/hooks/queries/reading";
import { QueryKey as UploadsQueryKey } from "@/hooks/queries/uploads";
import { API, ShishoAPIError } from "@/libraries/api";
import { auth, authValue, setAuth } from "@/testing/auth";

import { useSSE } from "./useSSE";

// Mock EventSource
class MockEventSource {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 2;
  static instances: MockEventSource[] = [];
  readyState = MockEventSource.CONNECTING;
  url: string;
  onerror: (() => void) | null = null;
  onopen: (() => void) | null = null;
  listeners: Record<string, ((event: MessageEvent) => void)[]> = {};
  close = vi.fn();

  constructor(url: string) {
    this.url = url;
    MockEventSource.instances.push(this);
  }

  addEventListener(type: string, listener: (event: MessageEvent) => void) {
    if (!this.listeners[type]) {
      this.listeners[type] = [];
    }
    this.listeners[type].push(listener);
  }

  removeEventListener(type: string, listener: (event: MessageEvent) => void) {
    if (this.listeners[type]) {
      this.listeners[type] = this.listeners[type].filter((l) => l !== listener);
    }
  }

  simulateEvent(type: string, data: string) {
    const event = new MessageEvent(type, { data });
    this.listeners[type]?.forEach((l) => l(event));
  }
}

function createWrapper(
  isAuthenticated: boolean,
  queryClient: QueryClient,
  demoMode = false,
) {
  setAuth({ demoMode, user: isAuthenticated ? { username: "test" } : null });

  return ({ children }: { children: ReactNode }) =>
    createElement(
      AuthContext.Provider,
      { value: authValue() },
      createElement(QueryClientProvider, { client: queryClient }, children),
    );
}

/** How many times the spy was asked to refetch the current Upload. */
const uploadRefetches = (spy: { mock: { calls: unknown[][] } }) =>
  spy.mock.calls.filter(
    ([filters]) =>
      (filters as { queryKey?: unknown[] } | undefined)?.queryKey?.[0] ===
      UploadsQueryKey.CurrentUpload,
  ).length;

describe("useSSE", () => {
  let queryClient: QueryClient;

  beforeEach(() => {
    MockEventSource.instances = [];
    vi.stubGlobal("EventSource", MockEventSource);
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    queryClient.clear();
  });

  it("opens EventSource when authenticated", () => {
    renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient),
    });

    expect(MockEventSource.instances).toHaveLength(1);
    expect(MockEventSource.instances[0].url).toBe("/api/events");
  });

  it("does not open EventSource when not authenticated", () => {
    renderHook(() => useSSE(), {
      wrapper: createWrapper(false, queryClient),
    });

    expect(MockEventSource.instances).toHaveLength(0);
  });

  it("waits for a forced password reset, then opens EventSource", () => {
    // The server refuses the stream until the password is changed, and a
    // browser EventSource never retries a refused stream.
    setAuth({ user: { username: "test", must_change_password: true } });
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(
        AuthContext.Provider,
        { value: authValue() },
        createElement(QueryClientProvider, { client: queryClient }, children),
      );
    const { rerender } = renderHook(() => useSSE(), { wrapper });
    expect(MockEventSource.instances).toHaveLength(0);

    setAuth({ user: { username: "test", must_change_password: false } });
    rerender();

    expect(MockEventSource.instances).toHaveLength(1);
  });

  it("does not open EventSource in Demo Mode", () => {
    renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient, true),
    });

    expect(MockEventSource.instances).toHaveLength(0);
  });

  it.each(["/share/some-token", "/share", "/share/"])(
    "does not open EventSource on the Share Link path %s, even when signed in",
    (path) => {
      window.history.pushState({}, "", path);
      try {
        renderHook(() => useSSE(), {
          wrapper: createWrapper(true, queryClient),
        });
      } finally {
        window.history.pushState({}, "", "/");
      }

      expect(MockEventSource.instances).toHaveLength(0);
    },
  );

  it("still opens EventSource on a path that only starts with share", () => {
    window.history.pushState({}, "", "/shared-things");
    try {
      renderHook(() => useSSE(), {
        wrapper: createWrapper(true, queryClient),
      });
    } finally {
      window.history.pushState({}, "", "/");
    }

    expect(MockEventSource.instances).toHaveLength(1);
  });

  it("closes EventSource on unmount", () => {
    const { unmount } = renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient),
    });

    const es = MockEventSource.instances[0];
    unmount();

    expect(es.close).toHaveBeenCalled();
  });

  it("invalidates job queries on job.created event", () => {
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient),
    });

    act(() => {
      MockEventSource.instances[0].simulateEvent("job.created", '{"job_id":1}');
    });

    expect(invalidateSpy).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: [JobsQueryKey.ListJobs] }),
    );
    expect(invalidateSpy).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: [JobsQueryKey.LatestScanJob] }),
    );
  });

  it("invalidates job and log queries on job.status_changed event", () => {
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient),
    });

    act(() => {
      MockEventSource.instances[0].simulateEvent(
        "job.status_changed",
        '{"job_id":5,"status":"in_progress","type":"scan"}',
      );
    });

    expect(invalidateSpy).toHaveBeenCalledWith(
      expect.objectContaining({
        queryKey: [JobsQueryKey.RetrieveJob, "5"],
      }),
    );
    expect(invalidateSpy).toHaveBeenCalledWith(
      expect.objectContaining({
        queryKey: [JobsQueryKey.ListJobLogs, "5"],
      }),
    );
  });

  it("invalidates book queries when scan completes", () => {
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient),
    });

    act(() => {
      MockEventSource.instances[0].simulateEvent(
        "job.status_changed",
        '{"job_id":1,"status":"completed","type":"scan"}',
      );
    });

    expect(invalidateSpy).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: [BooksQueryKey.ListBooks] }),
    );
    expect(invalidateSpy).toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: [ReadingQueryKey.BookReading] }),
    );
  });

  // It fails at the end when it couldn't read one library's folder, with the
  // other libraries scanned.
  it("refreshes reading records when a scan fails", () => {
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient),
    });

    act(() => {
      MockEventSource.instances[0].simulateEvent(
        "job.status_changed",
        '{"job_id":1,"status":"failed","type":"scan"}',
      );
    });

    for (const key of [
      ReadingQueryKey.BookReading,
      ReadingQueryKey.ReadingHistory,
      ReadingQueryKey.ReadingStats,
    ]) {
      expect(invalidateSpy).toHaveBeenCalledWith(
        expect.objectContaining({ queryKey: [key] }),
      );
    }
  });

  it("does not invalidate book queries for non-scan job completion", () => {
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient),
    });

    act(() => {
      MockEventSource.instances[0].simulateEvent(
        "job.status_changed",
        '{"job_id":1,"status":"completed","type":"export"}',
      );
    });

    expect(invalidateSpy).not.toHaveBeenCalledWith(
      expect.objectContaining({ queryKey: [BooksQueryKey.ListBooks] }),
    );
  });

  it("registers event listeners for both event types", () => {
    renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient),
    });

    const es = MockEventSource.instances[0];
    expect(es.listeners["job.created"]).toHaveLength(1);
    expect(es.listeners["job.status_changed"]).toHaveLength(1);
  });

  it("asks for the Upload again each time the stream opens, since what changed before was never sent", () => {
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    renderHook(() => useSSE(), {
      wrapper: createWrapper(true, queryClient),
    });
    const es = MockEventSource.instances[0];

    act(() => es.onopen?.());
    expect(uploadRefetches(invalidateSpy)).toBe(1);
    act(() => es.onopen?.());
    expect(uploadRefetches(invalidateSpy)).toBe(2);
  });

  describe("when the stream drops", () => {
    // Who's signed in, asked before opening the stream again.
    let me: ReturnType<typeof vi.spyOn>;
    beforeEach(() => {
      me = vi.spyOn(API, "request").mockResolvedValue({ username: "test" });
    });
    afterEach(() => {
      me.mockRestore();
    });

    // The browser gives up on a stream refused with an error status, as a
    // proxy answers 502 while the server restarts.
    const giveUp = (es: MockEventSource) => {
      es.readyState = MockEventSource.CLOSED;
      act(() => es.onerror?.());
    };
    const wait = (ms: number) =>
      act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
      });

    it("leaves retrying to the browser while it's still retrying", async () => {
      renderHook(() => useSSE(), {
        wrapper: createWrapper(true, queryClient),
      });
      const es = MockEventSource.instances[0];
      act(() => es.onerror?.());
      await wait(60_000);

      expect(MockEventSource.instances).toHaveLength(1);
      expect(es.close).not.toHaveBeenCalled();
    });

    it("opens it again once the browser gives up, and catches the Upload up", async () => {
      const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
      renderHook(() => useSSE(), {
        wrapper: createWrapper(true, queryClient),
      });
      const first = MockEventSource.instances[0];
      giveUp(first);
      expect(first.close).toHaveBeenCalled();
      expect(MockEventSource.instances).toHaveLength(1);

      await wait(1_000);
      expect(MockEventSource.instances).toHaveLength(2);
      const second = MockEventSource.instances[1];
      expect(second.url).toBe("/api/events");
      expect(second.listeners["upload.changed"]).toHaveLength(1);

      const before = uploadRefetches(invalidateSpy);
      act(() => second.onopen?.());
      expect(uploadRefetches(invalidateSpy)).toBe(before + 1);
    });

    it("waits longer after each failed try, and starts over once it opens", async () => {
      renderHook(() => useSSE(), {
        wrapper: createWrapper(true, queryClient),
      });
      giveUp(MockEventSource.instances[0]);
      await wait(1_000);
      expect(MockEventSource.instances).toHaveLength(2);

      giveUp(MockEventSource.instances[1]);
      await wait(1_000);
      expect(MockEventSource.instances).toHaveLength(2);
      await wait(1_000);
      expect(MockEventSource.instances).toHaveLength(3);

      act(() => MockEventSource.instances[2].onopen?.());
      giveUp(MockEventSource.instances[2]);
      await wait(1_000);
      expect(MockEventSource.instances).toHaveLength(4);
    });

    it("stays shut once the session has ended, and signs the page out", async () => {
      me.mockRejectedValue(new ShishoAPIError("Unauthorized", undefined, 401));
      renderHook(() => useSSE(), {
        wrapper: createWrapper(true, queryClient),
      });
      giveUp(MockEventSource.instances[0]);
      await wait(60_000);

      expect(me).toHaveBeenCalledWith("GET", "/auth/me");
      expect(MockEventSource.instances).toHaveLength(1);
      expect(auth.refetch).toHaveBeenCalled();
    });

    it("opens it again if the session was renewed meanwhile", async () => {
      me.mockRejectedValueOnce(
        new ShishoAPIError("Unauthorized", undefined, 401),
      );
      renderHook(() => useSSE(), {
        wrapper: createWrapper(true, queryClient),
      });
      giveUp(MockEventSource.instances[0]);
      await wait(1_000);
      expect(auth.refetch).toHaveBeenCalled();
      expect(MockEventSource.instances).toHaveLength(1);

      await wait(2_000);
      expect(MockEventSource.instances).toHaveLength(2);
    });

    it("stays shut while a password reset is pending, and says so", async () => {
      const user = { username: "test", must_change_password: true };
      me.mockResolvedValue(user);
      renderHook(() => useSSE(), {
        wrapper: createWrapper(true, queryClient),
      });
      giveUp(MockEventSource.instances[0]);
      await wait(60_000);

      expect(MockEventSource.instances).toHaveLength(1);
      // Given what it found, rather than asked again, which a server that's
      // away would answer by signing the page out.
      expect(auth.setAuthUser).toHaveBeenCalledWith(user);
      expect(auth.refetch).not.toHaveBeenCalled();
    });

    it("opens it again when it can't tell who's signed in", async () => {
      me.mockRejectedValue(new ShishoAPIError("Bad Gateway", undefined, 502));
      renderHook(() => useSSE(), {
        wrapper: createWrapper(true, queryClient),
      });
      giveUp(MockEventSource.instances[0]);
      await wait(1_000);

      expect(MockEventSource.instances).toHaveLength(2);
      expect(auth.refetch).not.toHaveBeenCalled();
    });

    it("never opens it again after unmounting", async () => {
      const { unmount } = renderHook(() => useSSE(), {
        wrapper: createWrapper(true, queryClient),
      });
      giveUp(MockEventSource.instances[0]);
      unmount();
      await wait(60_000);

      expect(MockEventSource.instances).toHaveLength(1);
    });
  });
});
