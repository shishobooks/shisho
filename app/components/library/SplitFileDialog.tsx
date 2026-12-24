import type { RefObject } from "react";
import { toast } from "sonner";

import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { useSplitFile } from "@/hooks/queries/books";
import { toastRequestError } from "@/libraries/api";
import type { File } from "@/types";
import { formatCount } from "@/utils/format";

interface SplitFileDialogProps {
  /** The File to split, or null while the dialog is closed. */
  file: File | null;
  onClose: () => void;
  /** Where focus goes on closing, such as the menu it was opened from. */
  returnFocusRef?: RefObject<HTMLElement | null>;
}

/**
 * Confirms splitting an audiobook File of several Tracks into one File per
 * Track (ADR 0035). The first Track's File keeps the File's id, so a page
 * showing it stays put.
 */
export function SplitFileDialog({
  file,
  onClose,
  returnFocusRef,
}: SplitFileDialogProps) {
  const splitFileMutation = useSplitFile();
  const trackCount = file?.tracks?.length ?? 0;

  const handleSplit = async () => {
    if (!file) return;
    try {
      await splitFileMutation.mutateAsync({ fileId: file.id });
      toast.success(`Split into ${formatCount(trackCount, "file")}`);
      onClose();
    } catch (error) {
      toastRequestError(error, "Failed to split file");
    }
  };

  return (
    <ConfirmDialog
      confirmLabel="Split"
      description={`Each of its ${formatCount(trackCount, "Track")} becomes its own File, named after its title, or after its file when it has none or shares it with another Track, as MP3s usually do, since an MP3 takes its album as its title. Bookmarks, positions and chapters move to the File they fall in, and later scans keep the Files apart.`}
      isPending={splitFileMutation.isPending}
      keepOpenWhilePending
      onConfirm={handleSplit}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      open={file !== null}
      returnFocusRef={returnFocusRef}
      title="Split into separate Files?"
      variant="default"
    />
  );
}
