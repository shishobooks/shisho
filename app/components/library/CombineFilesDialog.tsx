import { ArrowDown, ArrowUp, GripVertical, Loader2 } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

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
import {
  SortableList,
  type DragHandleProps,
} from "@/components/ui/SortableList";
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
}: CombineFilesDialogProps) {
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent className="max-w-lg">
        {/* The content unmounts while the dialog is closed, so each opening
            starts over from the Book's Files as they are then. */}
        <CombineFilesForm
          book={book}
          initialFileType={fileType}
          onDone={() => onOpenChange(false)}
        />
      </DialogContent>
    </Dialog>
  );
}

const CombineFilesForm = ({
  book,
  initialFileType,
  onDone,
}: {
  book: Book;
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
  const combineMutation = useCombineFiles();

  const chooseType = (next: string) => {
    setFileType(next);
    setOrdered(groups.find((g) => g.fileType === next)?.files ?? []);
    setExcluded(new Set());
  };

  const move = (index: number, offset: number) => {
    const next = [...ordered];
    const [entry] = next.splice(index, 1);
    next.splice(index + offset, 0, entry);
    setOrdered(next);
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
        <SortableList<File>
          getItemId={(file) => String(file.id)}
          items={ordered}
          onReorder={setOrdered}
          renderItem={(file, index, drag: DragHandleProps) => {
            const label = fileLabel(file);
            return (
              <div className="flex items-center gap-2 rounded-md border px-2 py-1">
                <Button
                  aria-label={`Drag ${label}`}
                  className="cursor-grab touch-none text-muted-foreground hover:text-foreground"
                  variant="unstyled"
                  {...drag.attributes}
                  {...drag.listeners}
                >
                  <GripVertical className="h-4 w-4" />
                </Button>
                <Checkbox
                  aria-label={`Include ${label}`}
                  checked={!excluded.has(file.id)}
                  onCheckedChange={(checked) =>
                    toggle(file.id, checked === true)
                  }
                />
                {/* Parts often share a title, so the first Track's name,
                    after its disc folder when it has one, tells them apart. */}
                <span className="min-w-0 flex-1 text-sm">
                  <span className="block truncate" title={label}>
                    {label}
                  </span>
                  <span
                    className="block truncate text-xs text-muted-foreground"
                    title={file.filepath}
                  >
                    {diskFilename(file)}
                  </span>
                </span>
                <Button
                  aria-label={`Move ${label} up`}
                  disabled={index === 0}
                  onClick={() => move(index, -1)}
                  size="icon-sm"
                  variant="ghost"
                >
                  <ArrowUp className="h-4 w-4" />
                </Button>
                <Button
                  aria-label={`Move ${label} down`}
                  disabled={index === ordered.length - 1}
                  onClick={() => move(index, 1)}
                  size="icon-sm"
                  variant="ghost"
                >
                  <ArrowDown className="h-4 w-4" />
                </Button>
              </div>
            );
          }}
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
