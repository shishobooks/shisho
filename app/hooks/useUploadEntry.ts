// Hooks for starting and continuing an Upload from anywhere in Shisho
// (ADR 0040).
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import {
  useCreateUpload,
  useCurrentUpload,
  useFinishUpload,
  useUploadOptions,
} from "@/hooks/queries/uploads";
import { useAuth } from "@/hooks/useAuth";
import { useCan } from "@/hooks/useCan";
import { toastRequestError } from "@/libraries/api";
import { transfers } from "@/libraries/uploadTransfers";
import type { UploadResponse } from "@/types";
import {
  describeFiles,
  pairWithUpload,
  type ChosenFile,
} from "@/utils/chosenFiles";
import { formatCount, formatList } from "@/utils/format";

/**
 * The upload page. An Upload isn't any one library's, so the page is
 * outside them; the library it's opened from is where new Books start. From
 * a Book's page ("Add files"), every file goes to that Book.
 */
export const uploadPath = (libraryId?: number, bookId?: number) => {
  const params = new URLSearchParams();
  if (libraryId !== undefined) params.set("library", String(libraryId));
  if (bookId !== undefined) params.set("book", String(bookId));
  const query = params.toString();
  return query ? `/upload?${query}` : "/upload";
};

/**
 * What a link to the upload page can say: the done Upload it's finishing,
 * which the page shows as already ended.
 */
export type UploadPageState = { finishing?: number } | null;

/** Whether the signed-in user can upload here: never in Demo Mode. */
export const useCanUpload = () => {
  const { demoMode } = useAuth();
  return useCan("uploads:write") && !demoMode;
};

/**
 * Whether an Add left the Upload nothing to do, so starting another
 * finishes it. One whose files were all taken out isn't, so they can still
 * be put back until the user finishes it.
 */
export const uploadIsDone = (upload: UploadResponse) => upload.complete;

/** The user's Upload still going, if any: one that's done doesn't count. */
export const useOpenUpload = (enabled = true) => {
  const current = useCurrentUpload({ enabled });
  return current.data && !uploadIsDone(current.data) ? current.data : null;
};

/**
 * Whether the user can start an Upload, or go back to the open one, from a
 * library page. While uploading is off on the server only an open Upload
 * is offered, which can still be finished or discarded.
 */
export const useOffersUploads = (enabled = true) => {
  const canUpload = useCanUpload();
  const options = useUploadOptions({ enabled });
  const open = useOpenUpload(enabled);
  // Not before the options say uploading is on, so entry points don't show
  // and then go.
  return (
    canUpload &&
    (open !== null ||
      (options.data !== undefined && !options.data.disabled_reason))
  );
};

/**
 * Sends files the user chose: a new Upload of them, or, while one is open,
 * the files of it the user chose again to continue them. Anything else
 * chosen while one is open is refused. A new Upload's Books start in
 * libraryId, or every file goes to the library's Book bookId.
 */
export const useSendChosenFiles = (libraryId?: number, bookId?: number) => {
  const open = useOpenUpload();
  const create = useCreateUpload();
  return async (chosen: ChosenFile[]) => {
    if (chosen.length === 0) return false;
    if (open) {
      const { paired, unpaired } = pairWithUpload(open, chosen, (id) =>
        transfers.has(id),
      );
      if (unpaired.length > 0) {
        // Files the Upload still needs this tab to choose again, as after
        // a reload.
        const sending = new Set(paired.map((p) => p.uploadFileId));
        const wanted = open.files.filter(
          (f) =>
            f.status === "waiting" &&
            !transfers.has(f.id) &&
            !sending.has(f.id),
        );
        if (wanted.length === 0) {
          toast.info("Finish your current upload first.");
        } else {
          toast.error(
            unpaired.length === 1
              ? `${unpaired[0].file.name} isn't a file this upload is waiting for.`
              : `${unpaired.length.toLocaleString()} of the files you chose aren't ones this upload is waiting for.`,
            {
              description: `${
                wanted.length <= 3
                  ? `Choose ${formatList(wanted.map((f) => f.name))} again.`
                  : `Choose the ${formatCount(wanted.length, "file")} it's waiting for.`
              } Shisho knows each by its name, size, and when it last changed.`,
            },
          );
        }
      }
      if (paired.length > 0) transfers.send(open, paired);
      return paired.length > 0;
    }
    // Creating finishes an Upload that's done.
    try {
      const created = await create.mutateAsync({
        library_id: libraryId,
        book_id: bookId,
        files: describeFiles(chosen),
      });
      transfers.send(
        created,
        pairWithUpload(created, chosen, () => false).paired,
      );
      return true;
    } catch (err) {
      toastRequestError(err, "Failed to start the upload");
      return false;
    }
  };
};

/**
 * Opens the upload page to start an Upload, finishing the last one first
 * when it has nothing left to do, as Add books does.
 */
export const useStartUpload = (enabled = true) => {
  const open = useOpenUpload(enabled);
  const current = useCurrentUpload({ enabled });
  const finish = useFinishUpload();
  const navigate = useNavigate();
  return (libraryId?: number, bookId?: number) => {
    const done = !open && current.data ? current.data.id : undefined;
    if (done !== undefined) {
      finish
        .mutateAsync(done)
        .catch((err) =>
          toastRequestError(err, "Failed to finish the last upload"),
        );
    }
    navigate(uploadPath(libraryId, bookId), {
      state:
        done !== undefined
          ? ({ finishing: done } satisfies UploadPageState)
          : undefined,
    });
  };
};
