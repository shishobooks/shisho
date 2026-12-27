import { useQueryClient } from "@tanstack/react-query";
import { useContext, useEffect, useLayoutEffect, useRef } from "react";

import {
  BulkDownloadContext,
  type BulkDownloadContextValue,
} from "@/contexts/BulkDownload";
import { QueryKey as BooksQueryKey } from "@/hooks/queries/books";
import { invalidateCoverPreviewLists } from "@/hooks/queries/coverPreviews";
import { invalidateConnectedDevice } from "@/hooks/queries/devices";
import { QueryKey as JobsQueryKey } from "@/hooks/queries/jobs";
import { QueryKey as LibrariesQueryKey } from "@/hooks/queries/libraries";
import { QueryKey as LogsQueryKey } from "@/hooks/queries/logs";
import {
  invalidateReadingRecords,
  QueryKey as ReadingQueryKey,
} from "@/hooks/queries/reading";
import { applyScanProgress, markScanEnded } from "@/hooks/queries/scanProgress";
import { invalidateSkippedFiles } from "@/hooks/queries/skippedFiles";
import { invalidateUnopenedFiles } from "@/hooks/queries/unopenedFiles";
import {
  invalidateCurrentUpload,
  refreshCurrentUpload,
} from "@/hooks/queries/uploads";
import { useAuth } from "@/hooks/useAuth";
import { API, ShishoAPIError } from "@/libraries/api";
import { checkServerBuild } from "@/libraries/build";
import { invalidateStaleAfterAnyEdit } from "@/libraries/query-client";
import type {
  DeviceConnected,
  JobScanProgress,
  ListBooksQuery,
  MeResponse,
} from "@/types";

// The least time between two gallery refetches for a library while a scan
// imports into it. Progress events come about once a second; each refetch
// reloads the page of Books on screen.
const SCAN_REFETCH_INTERVAL_MS = 3000;

// How long to wait before opening the stream again once the browser gives
// up on it, doubling after each failed try up to the most.
const STREAM_RETRY_MS = 1000;
const STREAM_RETRY_MAX_MS = 30_000;

export function useSSE() {
  const queryClient = useQueryClient();
  const {
    demoMode,
    isAuthenticated,
    refetch: refetchAuth,
    setAuthUser,
    user,
  } = useAuth();
  // The server refuses the stream while a forced password reset is pending,
  // so it opens once the reset is done.
  const passwordResetPending = user?.must_change_password ?? false;
  const bulkDownload = useContext(BulkDownloadContext);

  // Use ref to avoid the EventSource reconnecting on every progress update.
  // Synced via useLayoutEffect so it's always up-to-date before any async
  // callbacks fire.
  const bulkDownloadRef = useRef<BulkDownloadContextValue | null>(null);
  const authRef = useRef({ refetchAuth, setAuthUser });
  useLayoutEffect(() => {
    bulkDownloadRef.current = bulkDownload;
    authRef.current = { refetchAuth, setAuthUser };
  });

  useEffect(() => {
    // A Share Link page is for recipients, so it never opens the stream,
    // even for a signed-in user previewing their own link. The page is only
    // reached by a full page load, so the pathname at mount is enough.
    const { pathname } = window.location;
    const onSharePage = pathname === "/share" || pathname.startsWith("/share/");
    if (!isAuthenticated || demoMode || onSharePage || passwordResetPending) {
      return;
    }

    let es: EventSource | undefined;
    let reopenTimeout: ReturnType<typeof setTimeout> | undefined;
    let retryMs = STREAM_RETRY_MS;
    let stopped = false;

    const handleJobCreated = () => {
      queryClient.invalidateQueries({ queryKey: [JobsQueryKey.ListJobs] });
      queryClient.invalidateQueries({
        queryKey: [JobsQueryKey.LatestScanJob],
      });
    };

    const handleJobStatusChanged = (event: MessageEvent) => {
      try {
        const data = JSON.parse(event.data);
        queryClient.invalidateQueries({ queryKey: [JobsQueryKey.ListJobs] });
        queryClient.invalidateQueries({
          queryKey: [JobsQueryKey.LatestScanJob],
        });
        queryClient.invalidateQueries({
          queryKey: [JobsQueryKey.RetrieveJob, String(data.job_id)],
        });
        queryClient.invalidateQueries({
          queryKey: [JobsQueryKey.ListJobLogs, String(data.job_id)],
        });

        // A scan that has ended leaves none of its libraries scanning.
        if (
          data.type === "scan" &&
          (data.status === "completed" || data.status === "failed")
        ) {
          markScanEnded(queryClient, data.job_id);
          // A scan records the files its input converters skip, and the
          // files Shisho can't open, before it can fail, so refresh them
          // either way.
          invalidateSkippedFiles(queryClient);
          void invalidateUnopenedFiles(queryClient);
          // A scan can delete books, whose Read-throughs stay on Reading
          // History without them. It can also change a File's length, which
          // its sessions' pace comes from, on the book page too.
          invalidateReadingRecords(queryClient);
          queryClient.invalidateQueries({
            queryKey: [ReadingQueryKey.BookReading],
          });
        }

        // When a scan completes, invalidate book queries so lists refresh
        if (data.status === "completed" && data.type === "scan") {
          queryClient.invalidateQueries({
            queryKey: [BooksQueryKey.ListBooks],
          });
          // A scan can add books and change covers on list entries too.
          invalidateCoverPreviewLists(queryClient);
          // Also invalidate library languages in case scanned files introduced new languages
          queryClient.invalidateQueries({
            queryKey: [LibrariesQueryKey.LibraryLanguages],
          });
          // And the header's search, whose results a scan can add or change.
          void invalidateStaleAfterAnyEdit(queryClient);
        }

        // When a recompute_review job completes, refresh book lists and
        // detail views so the new reviewed states show up.
        if (data.status === "completed" && data.type === "recompute_review") {
          queryClient.invalidateQueries({
            queryKey: [BooksQueryKey.ListBooks],
          });
          queryClient.invalidateQueries({
            queryKey: [BooksQueryKey.RetrieveBook],
          });
        }

        // Handle bulk download completion/failure
        const bd = bulkDownloadRef.current;
        if (data.type === "bulk_download" && bd) {
          if (data.status === "completed") {
            bd.completeDownload(data.job_id);
          } else if (data.status === "failed") {
            bd.failDownload(data.job_id);
          }
        }
      } catch {
        // Ignore malformed events
      }
    };

    const handleBulkDownloadProgress = (event: MessageEvent) => {
      const bd = bulkDownloadRef.current;
      if (!bd) return;
      try {
        const data = JSON.parse(event.data);
        bd.updateProgress(
          data.job_id,
          data.status,
          data.current,
          data.total,
          data.estimated_size_bytes,
        );
      } catch {
        // Ignore malformed events
      }
    };

    // Books appear in a library's gallery as a scan imports them: a progress
    // event that imported Books (or, in a Scan for new metadata, scanned any)
    // refetches the library's Books, at most once per
    // SCAN_REFETCH_INTERVAL_MS, with a trailing refetch so the last Books of
    // a burst show too. The last event for the library always refetches.
    const lastBooksRefetch = new Map<number, number>();
    const lastProgressCount = new Map<string, number>();
    const pendingBooksRefetch = new Map<
      number,
      ReturnType<typeof setTimeout>
    >();
    const refetchLibraryBooks = (libraryId: number) => {
      lastBooksRefetch.set(libraryId, Date.now());
      void queryClient.invalidateQueries({
        predicate: (query) =>
          query.queryKey[0] === BooksQueryKey.ListBooks &&
          (query.queryKey[1] as ListBooksQuery | undefined)?.library_id ===
            libraryId,
      });
    };
    const handleScanProgress = (event: MessageEvent) => {
      let progress: JobScanProgress;
      try {
        progress = JSON.parse(event.data);
      } catch {
        return;
      }
      applyScanProgress(queryClient, progress);

      const libraryId = progress.library_id;
      const countKey = `${progress.job_id}:${libraryId}`;
      const count = progress.scan_for_new_metadata
        ? progress.files_scanned
        : progress.books_imported;
      const changed = count > (lastProgressCount.get(countKey) ?? 0);
      lastProgressCount.set(countKey, count);
      if (!changed && !progress.done) return;

      const sinceLast = Date.now() - (lastBooksRefetch.get(libraryId) ?? 0);
      if (progress.done || sinceLast >= SCAN_REFETCH_INTERVAL_MS) {
        clearTimeout(pendingBooksRefetch.get(libraryId));
        pendingBooksRefetch.delete(libraryId);
        refetchLibraryBooks(libraryId);
      } else if (!pendingBooksRefetch.has(libraryId)) {
        pendingBooksRefetch.set(
          libraryId,
          setTimeout(() => {
            pendingBooksRefetch.delete(libraryId);
            refetchLibraryBooks(libraryId);
          }, SCAN_REFETCH_INTERVAL_MS - sinceLast),
        );
      }
    };

    // Only the Device's owner hears that it connected for the first time.
    // Refreshing it is what switches the Connect a device flow's waiting
    // screen to "Connected!".
    const handleDeviceConnected = (event: MessageEvent) => {
      let data: DeviceConnected;
      try {
        data = JSON.parse(event.data);
      } catch {
        return;
      }
      invalidateConnectedDevice(queryClient, data.device_id);
    };

    // The user's Upload changed on the server: a file was checked, a Book
    // added, or another tab changed it.
    const handleUploadChanged = () => {
      refreshCurrentUpload(queryClient);
    };

    let logInvalidateTimeout: ReturnType<typeof setTimeout> | undefined;
    const handleLogEntry = () => {
      clearTimeout(logInvalidateTimeout);
      logInvalidateTimeout = setTimeout(() => {
        queryClient.invalidateQueries({ queryKey: [LogsQueryKey.ListLogs] });
      }, 500);
    };

    const listeners: [string, (event: MessageEvent) => void][] = [
      ["job.created", handleJobCreated],
      ["job.status_changed", handleJobStatusChanged],
      ["bulk_download.progress", handleBulkDownloadProgress],
      ["log.entry", handleLogEntry],
      ["scan.progress", handleScanProgress],
      ["device.connected", handleDeviceConnected],
      ["upload.changed", handleUploadChanged],
    ];

    const close = (stream: EventSource) => {
      for (const [type, listener] of listeners) {
        stream.removeEventListener(type, listener);
      }
      stream.close();
    };

    const open = () => {
      const stream = new EventSource("/api/events");
      es = stream;

      // What changed before the stream opened was never sent: the Upload
      // may have been fetched before it first opened, and the stream drops
      // when the server restarts, as it does for an upgrade, until it's
      // open again. The Upload, whose Books are added and checked in the
      // background, is asked for again each time it opens.
      stream.onopen = () => {
        retryMs = STREAM_RETRY_MS;
        void checkServerBuild();
        void invalidateCurrentUpload(queryClient);
      };

      stream.onerror = () => {
        // The browser retries a stream that drops, but gives up for good on
        // one refused with an error status, as a proxy answers 502 while the
        // server restarts. That one is opened again here.
        if (stream.readyState !== EventSource.CLOSED) return;
        close(stream);
        retry();
      };

      for (const [type, listener] of listeners) {
        stream.addEventListener(type, listener);
      }
    };

    const retry = () => {
      reopenTimeout = setTimeout(() => void reopen(), retryMs);
      retryMs = Math.min(retryMs * 2, STREAM_RETRY_MAX_MS);
    };

    // The server also refuses the stream once the session has ended or a
    // password reset is pending, which no retry fixes. Asking who's signed
    // in tells those apart from a server that's away. A pending reset is
    // applied as found, which asks for it and closes this until it's done.
    // An ended session is asked again by the sign-in state, which signs the
    // page out and closes this, unless another tab signed in meanwhile, when
    // the next try opens it.
    const reopen = async () => {
      let me: MeResponse | undefined;
      let ended = false;
      try {
        me = await API.request<MeResponse>("GET", "/auth/me");
      } catch (err) {
        ended = err instanceof ShishoAPIError && err.status === 401;
      }
      if (stopped) return;
      if (me?.must_change_password) {
        authRef.current.setAuthUser(me);
      } else if (ended) {
        await authRef.current.refetchAuth();
        if (!stopped) retry();
      } else {
        open();
      }
    };
    open();

    return () => {
      stopped = true;
      clearTimeout(logInvalidateTimeout);
      pendingBooksRefetch.forEach((timeout) => clearTimeout(timeout));
      clearTimeout(reopenTimeout);
      if (es) close(es);
    };
  }, [demoMode, isAuthenticated, passwordResetPending, queryClient]);
}
