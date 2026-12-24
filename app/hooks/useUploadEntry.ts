// Hooks for starting and continuing an Upload from anywhere in Shisho
// (ADR 0040).
import { toast } from "sonner";

import {
  useCreateUpload,
  useCurrentUpload,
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

/** The upload page, which any library's path reaches. */
export const uploadPath = (libraryId: number | string) =>
  `/libraries/${libraryId}/upload`;

/**
 * What a link to the upload page can say: the done Upload it's finishing,
 * which the page shows as already ended.
 */
export type UploadPageState = { finishing?: number } | null;

// The library the user last uploaded from, where the indicator leads back.
let lastLibraryId: number | string | undefined;

/** The library the user last uploaded from, if any this session. */
export const lastUploadLibraryId = () => lastLibraryId;

/** Remembers the library the user uploads from. */
export const rememberUploadLibrary = (libraryId: number | string) => {
  lastLibraryId = libraryId;
};

/** Whether the signed-in user can upload here: never in Demo Mode. */
export const useCanUpload = () => {
  const { demoMode } = useAuth();
  return useCan("uploads:write") && !demoMode;
};

/**
 * Whether an Upload has nothing left to arrive or to add, so starting
 * another finishes it.
 */
export const uploadIsDone = (upload: UploadResponse) =>
  !upload.files.some(
    (f) => f.status === "waiting" || f.status === "checking",
  ) &&
  !upload.books.some(
    (b) =>
      b.status === "review" || b.status === "queued" || b.status === "adding",
  );

/** The user's Upload still going, if any: one that's done doesn't count. */
export const useOpenUpload = () => {
  const current = useCurrentUpload();
  return current.data && !uploadIsDone(current.data) ? current.data : null;
};

/**
 * Whether the user can start an Upload, or go back to the open one, from a
 * library page. While uploading is off on the server only an open Upload
 * is offered, which can still be finished or discarded.
 */
export const useOffersUploads = () => {
  const canUpload = useCanUpload();
  const options = useUploadOptions();
  const open = useOpenUpload();
  return canUpload && (open !== null || !options.data?.disabled_reason);
};

/**
 * Sends files the user chose: a new Upload of them, or, while one is open,
 * the files of it the user chose again to continue them. Anything else
 * chosen while one is open is refused.
 */
export const useSendChosenFiles = (libraryId?: number) => {
  const open = useOpenUpload();
  const create = useCreateUpload();
  return async (chosen: ChosenFile[]) => {
    if (chosen.length === 0) return false;
    if (libraryId !== undefined) lastLibraryId = libraryId;
    if (open) {
      const { paired, unpaired } = pairWithUpload(open, chosen, (id) =>
        transfers.has(id),
      );
      if (paired.length > 0) transfers.send(open, paired);
      if (unpaired.length > 0) {
        toast.info("Finish your current upload first.");
      }
      return paired.length > 0;
    }
    // Creating finishes an Upload that's done.
    try {
      const created = await create.mutateAsync({
        library_id: libraryId,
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
