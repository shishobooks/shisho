// The ways into an Upload from the rest of Shisho: the Add books button, a
// drop anywhere on a library page, and the indicator that follows the user
// while files are sent (ADR 0040).
import { useQueryClient } from "@tanstack/react-query";
import { Upload, WifiOff } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";

import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import {
  invalidateAddedBooks,
  refreshCurrentUpload,
  useCurrentUpload,
  useFinishUpload,
} from "@/hooks/queries/uploads";
import {
  uploadPath,
  useOffersUploads,
  useOpenUpload,
  useSendChosenFiles,
  type UploadPageState,
} from "@/hooks/useUploadEntry";
import { toastRequestError } from "@/libraries/api";
import {
  transfers,
  uploadProgress,
  useTransfers,
} from "@/libraries/uploadTransfers";
import { cn } from "@/libraries/utils";
import { draggingFiles, filesFromDrop } from "@/utils/chosenFiles";
import { formatCount, formatFileSize } from "@/utils/format";

/** Add books, or Continue upload while one is open. */
export const AddBooksButton = ({ libraryId }: { libraryId: number }) => {
  const offered = useOffersUploads();
  const open = useOpenUpload();
  const current = useCurrentUpload();
  const finish = useFinishUpload();
  if (!offered) return null;
  // An Upload with nothing left to do was never finished with Done: adding
  // more books finishes it, so the page doesn't show its summary again.
  const done = !open && current.data ? current.data.id : undefined;
  return (
    <Button
      asChild
      // Pulses once, as the Getting Started pill does, so an Upload left
      // open isn't missed.
      className={cn(
        open &&
          "motion-safe:animate-[getting-started-pulse_1.4s_ease-out_1] motion-reduce:animate-[getting-started-glow_1.4s_ease-out_1]",
      )}
      size="sm"
      variant="outline"
    >
      <Link
        onClick={() => {
          // The button is gone by the time this settles, so the promise,
          // not mutate's callbacks, reports a failure.
          if (done !== undefined) {
            finish
              .mutateAsync(done)
              .catch((err) =>
                toastRequestError(err, "Failed to finish the last upload"),
              );
          }
        }}
        state={
          done !== undefined
            ? ({ finishing: done } satisfies UploadPageState)
            : undefined
        }
        to={uploadPath(libraryId)}
      >
        <Upload aria-hidden="true" className="h-4 w-4" />
        {open ? "Continue upload" : "Add books"}
      </Link>
    </Button>
  );
};

/**
 * Files or folders dropped anywhere on a library page start an Upload, or
 * continue the open one's files chosen again, and open the upload page.
 * From "Add files", the files go to bookId.
 */
export const UploadDropTarget = ({
  libraryId,
  bookId,
}: {
  libraryId?: number;
  bookId?: number;
}) => {
  const canUpload = useOffersUploads();
  const open = useOpenUpload();
  const send = useSendChosenFiles(libraryId, bookId);
  const sendRef = useRef(send);
  useLayoutEffect(() => {
    sendRef.current = send;
  });
  const navigate = useNavigate();
  const [over, setOver] = useState(false);
  useEffect(() => {
    if (!canUpload) {
      // Files dropped by a user who can't upload are ignored. Without this
      // the browser opens or downloads the file, leaving Shisho. A drop
      // zone of the page that took the drag keeps it.
      const refuse = (e: DragEvent) => {
        if (!draggingFiles(e) || e.defaultPrevented) return;
        e.preventDefault();
        if (e.type === "dragover" && e.dataTransfer) {
          e.dataTransfer.dropEffect = "none";
        }
      };
      window.addEventListener("dragover", refuse);
      window.addEventListener("drop", refuse);
      return () => {
        window.removeEventListener("dragover", refuse);
        window.removeEventListener("drop", refuse);
      };
    }
    // dragenter and dragleave fire for every element crossed, so the
    // overlay counts them to know when the drag leaves the window.
    let depth = 0;
    const onEnter = (e: DragEvent) => {
      if (!draggingFiles(e)) return;
      depth++;
      setOver(true);
    };
    const onOver = (e: DragEvent) => {
      if (draggingFiles(e)) e.preventDefault();
    };
    const onLeave = (e: DragEvent) => {
      if (!draggingFiles(e)) return;
      depth = Math.max(0, depth - 1);
      if (depth === 0) setOver(false);
    };
    const onDrop = (e: DragEvent) => {
      if (!draggingFiles(e)) return;
      depth = 0;
      setOver(false);
      // A drop zone of the page took it, as the upload page's does.
      if (e.defaultPrevented) return;
      e.preventDefault();
      void filesFromDrop(e.dataTransfer).then(async (chosen) => {
        if (await sendRef.current(chosen)) {
          navigate(uploadPath(libraryId, bookId));
        }
      });
    };
    window.addEventListener("dragenter", onEnter);
    window.addEventListener("dragover", onOver);
    window.addEventListener("dragleave", onLeave);
    window.addEventListener("drop", onDrop);
    return () => {
      window.removeEventListener("dragenter", onEnter);
      window.removeEventListener("dragover", onOver);
      window.removeEventListener("dragleave", onLeave);
      window.removeEventListener("drop", onDrop);
    };
  }, [canUpload, libraryId, bookId, navigate]);
  if (!over) return null;
  return (
    <div className="pointer-events-none fixed inset-4 z-50 flex items-center justify-center rounded-xl border-2 border-dashed border-primary bg-background/90 text-xl font-semibold">
      {open ? "Finish your current upload first" : "Drop to add books"}
    </div>
  );
};

/**
 * Keeps this tab's transfers in step with the Upload on the server, warns
 * before the tab is left while files are being sent, and follows the user
 * around Shisho with how far they've got.
 */
export const UploadTracker = () => {
  const current = useCurrentUpload();
  const queryClient = useQueryClient();
  const sending = useTransfers();
  const { pathname } = useLocation();
  const added = useRef<Set<number> | null>(null);
  const upload = current.data;

  useEffect(() => {
    transfers.setOnSent(() => refreshCurrentUpload(queryClient));
    return () => transfers.setOnSent(undefined);
  }, [queryClient]);

  useEffect(() => {
    if (current.isSuccess) transfers.sync(upload ?? null);
  }, [current.isSuccess, upload]);

  // A Book added shows up in its library.
  useEffect(() => {
    if (!current.isSuccess) return;
    const now = new Set(
      (upload?.books ?? [])
        .filter((b) => b.status === "added")
        .map((b) => b.id),
    );
    const before = added.current;
    added.current = now;
    if (before && [...now].some((id) => !before.has(id))) {
      invalidateAddedBooks(queryClient);
    }
  }, [current.isSuccess, queryClient, upload]);

  const active = sending.some(
    (t) => t.status === "queued" || t.status === "sending",
  );
  useEffect(() => {
    if (!active) return;
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault();
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [active]);

  if (!active || !upload || pathname === uploadPath()) return null;
  const files = upload.files.filter(
    (f) => f.status === "waiting" && transfers.has(f.id),
  );
  const { arrived: done, total } = uploadProgress(upload, sending);
  return (
    <div
      aria-live="polite"
      className="fixed right-4 bottom-4 z-50 w-72 rounded-md border bg-background p-4 shadow-lg"
      role="status"
    >
      <div className="flex items-center gap-2 text-sm font-medium">
        <Upload aria-hidden="true" className="size-4" />
        <span className="flex-1">
          Uploading {formatCount(files.length, "file")}
        </span>
        <Button asChild variant="link">
          <Link to={uploadPath()}>Open</Link>
        </Button>
      </div>
      <Progress
        aria-label="Upload progress"
        className="my-2 h-1.5"
        value={total ? (done / total) * 100 : 0}
      />
      {sending.some(
        (t) =>
          t.reconnecting && (t.status === "queued" || t.status === "sending"),
      ) ? (
        <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <WifiOff aria-hidden="true" className="size-3.5" />
          Can't reach Shisho. Trying again…
        </p>
      ) : (
        <p className="text-xs text-muted-foreground">
          {formatFileSize(Math.max(0, total - done))} left. Keep this tab open.
        </p>
      )}
    </div>
  );
};
