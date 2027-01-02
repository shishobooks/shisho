import { Command, CornerDownLeft, Loader2 } from "lucide-react";
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import { Button } from "@/components/ui/button";
import {
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormDialog } from "@/components/ui/form-dialog";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useFormDialogClose } from "@/hooks/useFormDialogClose";
import { isApplePlatform } from "@/utils/readerKeys";

// Matches the server's limit on an Annotation's note.
const NOTE_MAX_LENGTH = 2000;

interface AnnotationNoteDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  /** What the note is for, such as the passage it's on. */
  description: string;
  initialNote?: string | null;
  /**
   * Saves the note; an empty one clears it. Rejects after reporting a
   * failure, which keeps the dialog open with the draft.
   */
  onSave: (note: string) => Promise<unknown>;
  isPending: boolean;
  /**
   * Where focus goes when the dialog closes, for a dialog opened without a
   * trigger of its own. Call preventDefault() on the event to take over.
   */
  onCloseAutoFocus?: (event: Event) => void;
  /**
   * For a dialog that makes the Annotation too, as the audiobook player's
   * Add Bookmark does: the button's name, and saving without a note.
   */
  adding?: { saveLabel: string };
  /** Focus the note when the dialog opens. */
  autoFocus?: boolean;
}

// The note on a Bookmark or Highlight.
const AnnotationNoteDialog = ({
  open,
  onOpenChange,
  title,
  description,
  initialNote,
  onSave,
  isPending,
  onCloseAutoFocus,
  adding,
  autoFocus = true,
}: AnnotationNoteDialogProps) => {
  const [note, setNote] = useState("");
  const [initial, setInitial] = useState("");
  const [saved, setSaved] = useState(false);
  // This dialog's own save, as isPending can also be another change to the
  // same Annotation, such as its color.
  const [saving, setSaving] = useState(false);

  // Editing carries on from the end of the note it opened with. The caret
  // goes there once the field holds that note, which can be before or after
  // the field mounts, as the dialog's content mounts after it opens.
  const fieldRef = useRef<HTMLTextAreaElement | null>(null);
  const caretAfterRef = useRef<string | null>(null);
  const caretToEnd = useCallback(() => {
    const field = fieldRef.current;
    if (!field || field.value !== caretAfterRef.current) return;
    caretAfterRef.current = null;
    field.setSelectionRange(field.value.length, field.value.length);
  }, []);
  const setField = useCallback(
    (field: HTMLTextAreaElement | null) => {
      fieldRef.current = field;
      caretToEnd();
    },
    [caretToEnd],
  );
  useLayoutEffect(caretToEnd);

  const prevOpenRef = useRef(false);
  useEffect(() => {
    const justOpened = open && !prevOpenRef.current;
    prevOpenRef.current = open;
    if (!justOpened) return;
    const next = initialNote ?? "";
    setNote(next);
    setInitial(next);
    setSaved(false);
    caretAfterRef.current = next;
    caretToEnd();
  }, [open, initialNote, caretToEnd]);

  const hasChanges = !saved && note !== initial;
  const { requestClose } = useFormDialogClose(open, onOpenChange, hasChanges);

  const apple = isApplePlatform();
  const canSave = !isPending && !saving && (adding != null || hasChanges);

  const handleSave = async () => {
    setSaving(true);
    try {
      await onSave(note.trim());
      setSaved(true);
      requestClose();
    } catch {
      // The caller reported it; stay open with the draft.
    } finally {
      setSaving(false);
    }
  };

  return (
    <FormDialog hasChanges={hasChanges} onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="max-w-md"
        onCloseAutoFocus={onCloseAutoFocus}
        // Here rather than the field's autoFocus, which React runs before
        // the dialog takes focus over from a sheet it opened from, whose
        // trap would take it back.
        onOpenAutoFocus={(e) => {
          if (!autoFocus || !fieldRef.current) return;
          e.preventDefault();
          fieldRef.current.focus();
        }}
      >
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription className="line-clamp-3">
            {description}
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-2">
          <Label htmlFor="annotation-note">Note</Label>
          <Textarea
            id="annotation-note"
            maxLength={NOTE_MAX_LENGTH}
            onChange={(e) => setNote(e.target.value)}
            // Enter is a new line, so Command or Control with it saves.
            onKeyDown={(e) => {
              if (e.key !== "Enter" || !(e.metaKey || e.ctrlKey)) return;
              e.preventDefault();
              if (canSave) void handleSave();
            }}
            placeholder={adding ? "Optional" : undefined}
            // What goes on being typed while it saves would be lost as the
            // dialog closes.
            readOnly={saving}
            ref={setField}
            rows={4}
            value={note}
          />
        </DialogBody>
        <DialogFooter>
          <Button
            onClick={() => onOpenChange(false)}
            size="sm"
            variant="outline"
          >
            Cancel
          </Button>
          <Button
            aria-keyshortcuts={apple ? "Meta+Enter" : "Control+Enter"}
            // Icons at the hint's text size, the spinner's too.
            className="[&_svg]:size-3"
            disabled={!canSave}
            onClick={handleSave}
            size="sm"
          >
            {isPending && <Loader2 className="mr-2 animate-spin" />}
            {adding?.saveLabel ?? "Save"}
            {/* For the eye; aria-keyshortcuts names it to a screen reader.
                Icons, not the ⌘ and ↵ characters, which fonts draw at
                different weights. */}
            <kbd
              aria-hidden="true"
              // Only where there's likely a keyboard to press it on.
              className="hidden items-center gap-0.5 font-sans text-xs font-semibold opacity-80 [@media(pointer:fine)]:flex"
            >
              {apple ? <Command strokeWidth={2.75} /> : "Ctrl"}
              <CornerDownLeft strokeWidth={2.75} />
            </kbd>
          </Button>
        </DialogFooter>
      </DialogContent>
    </FormDialog>
  );
};

export default AnnotationNoteDialog;
