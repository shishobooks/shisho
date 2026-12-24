import { Loader2 } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import { OrderedRowContent } from "@/components/library/OrderedRowContent";
import { ReorderableList } from "@/components/library/ReorderableList";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  type ReturnFocusRef,
} from "@/components/ui/dialog";
import { useCombineFiles } from "@/hooks/queries/books";
import { toastRequestError } from "@/libraries/api";
import type { Book, File } from "@/types";
import { combinableFileGroups } from "@/utils/audioGrouping";
import { fileLabel, fileTypeLabel, formatCount } from "@/utils/format";
import { diskFilename } from "@/utils/sharedFileTitles";

interface CombineFilesDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  book: Book;
  /** The File Type to start with, when the Book has Files of several to
   *  combine. */
  fileType?: string;
  /** Where focus goes on closing, such as the menu it was opened from. */
  returnFocusRef?: ReturnFocusRef;
  /** Called with the ids combined, in order, before the dialog closes. The
   *  first File keeps its id, and the others are gone. */
  onCombined?: (fileIds: number[]) => void;
}

/**
 * Combines a Book's audiobook Files of one File Type into one File, whose
 * Tracks play in the order the user sets here (ADR 0035).
 */
export function CombineFilesDialog({
  open,
  onOpenChange,
  book,
  fileType,
  returnFocusRef,
  onCombined,
}: CombineFilesDialogProps) {
  const combineMutation = useCombineFiles();
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="max-w-lg"
        closeDisabled={combineMutation.isPending}
        returnFocusRef={returnFocusRef}
      >
        {/* The content unmounts while the dialog is closed, so each opening
            starts over from the Book's Files as they are then. */}
        <CombineFilesForm
          book={book}
          combineMutation={combineMutation}
          initialFileType={fileType}
          onCombined={onCombined}
          onDone={() => onOpenChange(false)}
        />
      </DialogContent>
    </Dialog>
  );
}

const CombineFilesForm = ({
  book,
  combineMutation,
  initialFileType,
  onCombined,
  onDone,
}: {
  book: Book;
  combineMutation: ReturnType<typeof useCombineFiles>;
  initialFileType?: string;
  onCombined?: (fileIds: number[]) => void;
  onDone: () => void;
}) => {
  const groups = combinableFileGroups(book.files);
  const initial =
    groups.find((g) => g.fileType === initialFileType) ?? groups[0];
  const [fileType, setFileType] = useState<string | undefined>(
    initial?.fileType,
  );
  const [ordered, setOrdered] = useState<File[]>(initial?.files ?? []);
  const [excluded, setExcluded] = useState<Set<number>>(new Set());

  const chooseType = (next: string) => {
    setFileType(next);
    setOrdered(groups.find((g) => g.fileType === next)?.files ?? []);
    setExcluded(new Set());
  };

  const toggle = (fileId: number, included: boolean) => {
    const next = new Set(excluded);
    if (included) {
      next.delete(fileId);
    } else {
      next.add(fileId);
    }
    setExcluded(next);
  };

  const selected = ordered.filter((f) => !excluded.has(f.id));
  const saving = combineMutation.isPending;

  // Parts often share a title, so screen readers hear each one's file too
  // when they do.
  const labelCounts = new Map<string, number>();
  for (const f of ordered) {
    labelCounts.set(fileLabel(f), (labelCounts.get(fileLabel(f)) ?? 0) + 1);
  }
  const label = (file: File) =>
    (labelCounts.get(fileLabel(file)) ?? 0) > 1
      ? `${fileLabel(file)} (${diskFilename(file)})`
      : fileLabel(file);

  // Only the Files picked are numbered, in the order they'll play.
  const placeAmongPicked = (file: File, order: File[]) => {
    if (excluded.has(file.id)) return null;
    return order
      .filter((f) => !excluded.has(f.id))
      .findIndex((f) => f.id === file.id);
  };
  const describePlace = (file: File, order: File[]) => {
    const at = placeAmongPicked(file, order);
    const picked = order.filter((f) => !excluded.has(f.id)).length;
    return at == null
      ? "a place left out of the Combine"
      : `position ${at + 1} of ${picked} to combine`;
  };

  const handleCombine = async () => {
    const fileIds = selected.map((f) => f.id);
    try {
      await combineMutation.mutateAsync({
        bookId: book.id,
        payload: { file_ids: fileIds },
      });
      toast.success(`Combined ${formatCount(selected.length, "file")}`);
      onCombined?.(fileIds);
      onDone();
    } catch (error) {
      toastRequestError(error, "Failed to combine files");
    }
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle>Combine Files</DialogTitle>
        <DialogDescription>
          The Files become one File that plays them in this order. Bookmarks and
          positions carry over, and later scans keep them together.
        </DialogDescription>
      </DialogHeader>
      <DialogBody className="space-y-4">
        {groups.length > 1 && (
          <div
            aria-label="File Type"
            className="flex flex-wrap gap-2"
            role="group"
          >
            {groups.map((g) => (
              <Button
                aria-pressed={g.fileType === fileType}
                disabled={saving}
                key={g.fileType}
                onClick={() => chooseType(g.fileType)}
                size="sm"
                variant={g.fileType === fileType ? "default" : "outline"}
              >
                {fileTypeLabel(g.fileType)}
              </Button>
            ))}
          </div>
        )}
        <ReorderableList<File>
          describePlace={describePlace}
          disabled={saving}
          getItemId={(file) => String(file.id)}
          getLabel={label}
          items={ordered}
          onReorder={setOrdered}
          renderContent={(file, _index, order) => (
            // Parts often share a title, so the first Track's name, after
            // its disc folder when it has one, tells them apart.
            <OrderedRowContent
              durationSeconds={file.audiobook_duration_seconds}
              index={placeAmongPicked(file, order)}
              primary={fileLabel(file)}
              secondary={diskFilename(file)}
              secondaryTooltip={file.filepath}
            />
          )}
          renderLeading={(file) => (
            <Checkbox
              aria-label={`Include ${label(file)}`}
              checked={!excluded.has(file.id)}
              disabled={saving}
              onCheckedChange={(checked) => toggle(file.id, checked === true)}
            />
          )}
        />
      </DialogBody>
      <DialogFooter>
        <Button disabled={saving} onClick={onDone} size="sm" variant="outline">
          Cancel
        </Button>
        <Button
          disabled={saving || selected.length < 2}
          onClick={handleCombine}
          size="sm"
        >
          {saving && <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />}
          Combine {formatCount(selected.length, "file")}
        </Button>
      </DialogFooter>
    </>
  );
};
