import AnnotationNoteDialog from "@/components/library/AnnotationNoteDialog";
import { formatPlayerTime } from "@/utils/format";

// An audiobook Bookmark's note, or a new Bookmark with one.
interface BookmarkNoteDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** "add" creates a Bookmark, where the note is optional; "edit" changes one's note. */
  mode: "add" | "edit";
  /** The moment the Bookmark marks. */
  seconds: number;
  initialNote?: string | null;
  /**
   * Saves the note. Rejects after reporting a failure, which keeps the dialog
   * open with the draft.
   */
  onSave: (note: string) => Promise<unknown>;
  isPending: boolean;
  /**
   * Where focus goes when the dialog closes, for a dialog opened without a
   * trigger of its own. Call preventDefault() on the event to take over.
   */
  onCloseAutoFocus?: (event: Event) => void;
}

const BookmarkNoteDialog = ({
  mode,
  seconds,
  ...props
}: BookmarkNoteDialogProps) => {
  const time = formatPlayerTime(seconds);
  return (
    <AnnotationNoteDialog
      {...props}
      adding={mode === "add" ? { saveLabel: "Add Bookmark" } : undefined}
      // A Bookmark is added to come back to, often with no note, while an
      // edit is for the note.
      autoFocus={mode === "edit"}
      description={
        mode === "add"
          ? `Mark ${time} to come back to.`
          : `The bookmark at ${time}.`
      }
      title={mode === "add" ? "Add Bookmark" : "Edit Bookmark Note"}
    />
  );
};

export default BookmarkNoteDialog;
