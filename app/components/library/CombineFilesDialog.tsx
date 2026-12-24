import { Loader2 } from "lucide-react";
import { useState, type RefObject } from "react";
import { toast } from "sonner";

import {
  OrderedRowContent,
  ReorderableList,
} from "@/components/library/ReorderableList";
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
  returnFocusRef?: RefObject<HTMLElement | null>;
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
  onDone,
}: {
  book: Book;
  combineMutation: ReturnType<typeof useCombineFiles>;
  initialFileType?: string;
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

  const handleCombine = async () => {
    try {
      await combineMutation.mutateAsync({
        bookId: book.id,
        payload: { file_ids: selected.map((f) => f.id) },
      });
      toast.success(`Combined ${formatCount(selected.length, "file")}`);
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
          disabled={combineMutation.isPending}
          getItemId={(file) => String(file.id)}
          getLabel={fileLabel}
          items={ordered}
          onReorder={setOrdered}
          renderContent={(file, index) => (
            // Parts often share a title, so the first Track's name, after
            // its disc folder when it has one, tells them apart.
            <OrderedRowContent
              durationSeconds={file.audiobook_duration_seconds}
              index={index}
              primary={fileLabel(file)}
              secondary={diskFilename(file)}
            />
          )}
          renderLeading={(file) => (
            <Checkbox
              aria-label={`Include ${fileLabel(file)}`}
              checked={!excluded.has(file.id)}
              onCheckedChange={(checked) => toggle(file.id, checked === true)}
            />
          )}
        />
      </DialogBody>
      <DialogFooter>
        <Button
          disabled={combineMutation.isPending}
          onClick={onDone}
          size="sm"
          variant="outline"
        >
          Cancel
        </Button>
        <Button
          disabled={combineMutation.isPending || selected.length < 2}
          onClick={handleCombine}
          size="sm"
        >
          {combineMutation.isPending && (
            <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
          )}
          Combine {formatCount(selected.length, "file")}
        </Button>
      </DialogFooter>
    </>
  );
};
