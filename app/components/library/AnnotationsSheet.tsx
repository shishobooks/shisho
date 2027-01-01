import { Bookmark, Pencil, Trash2 } from "lucide-react";
import { useRef, useState } from "react";

import AnnotationNoteDialog from "@/components/library/AnnotationNoteDialog";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  useDeleteAnnotation,
  useFileAnnotations,
  useUpdateAnnotation,
} from "@/hooks/queries/annotations";
import {
  annotationName,
  annotationText,
  HIGHLIGHT_LABEL,
  HIGHLIGHT_SWATCH,
  isApproximate,
  isHighlight,
  isUnfound,
} from "@/libraries/annotations";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import type { AnnotationResponse } from "@/types";

interface AnnotationsSheetProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  fileId: number;
  /** Goes to an Annotation in the reader, offering a way back. */
  onJump: (annotation: AnnotationResponse) => void;
}

// The user's Bookmarks and Highlights in a book, in the order they come in
// it, each with jump, edit note, and delete. Highlights whose passage this
// copy of the book doesn't have come last, with their text and note.
const AnnotationsSheet = ({
  open,
  onOpenChange,
  fileId,
  onJump,
}: AnnotationsSheetProps) => {
  const query = useFileAnnotations(fileId);
  const updateAnnotation = useUpdateAnnotation(fileId);
  const deleteAnnotation = useDeleteAnnotation(fileId);
  // The Annotation being edited stays set while its dialog closes, so the
  // dialog doesn't change under its closing animation.
  const [editing, setEditing] = useState<AnnotationResponse | null>(null);
  const [editOpen, setEditOpen] = useState(false);
  const editButtons = useRef(new Map<number, HTMLButtonElement>());
  const panelRef = useRef<HTMLDivElement>(null);

  const annotations = query.data?.annotations;
  const placed = annotations?.filter((a) => !isUnfound(a)) ?? [];
  const unfound = annotations?.filter(isUnfound) ?? [];

  const handleSaveNote = async (note: string) => {
    if (!editing) return;
    try {
      await updateAnnotation.mutateAsync({
        annotationId: editing.id,
        payload: { note },
      });
    } catch (error) {
      toastRequestError(error, "Failed to save note");
      throw error;
    }
  };

  const row = (annotation: AnnotationResponse, jumpable: boolean) => {
    const name = annotationName(annotation);
    // The button is named for where it goes; the rest describes it.
    const detailsId = `annotation-${annotation.id}-details`;
    const body = (
      <span className="block" id={detailsId}>
        {annotation.chapter && (
          <span className="block truncate text-xs text-muted-foreground">
            {annotation.chapter}
          </span>
        )}
        {annotation.page != null ? (
          <span className="block text-sm font-medium">
            Page {(annotation.page + 1).toLocaleString()}
          </span>
        ) : (
          annotation.text && (
            <span
              className={cn(
                "block whitespace-pre-wrap break-words text-sm",
                isHighlight(annotation) ? "line-clamp-4" : "line-clamp-2",
              )}
            >
              {annotationText(annotation)}
            </span>
          )
        )}
        {annotation.note && (
          <span className="mt-1 block whitespace-pre-wrap break-words text-sm italic text-muted-foreground">
            {annotation.note}
          </span>
        )}
        {isApproximate(annotation) && (
          <span className="mt-1 block text-xs text-muted-foreground">
            Approximate place: this edition of the book changed since it was
            marked.
          </span>
        )}
      </span>
    );
    return (
      <li
        className="flex items-start gap-1 rounded-md border p-2"
        key={annotation.id}
      >
        {annotation.color ? (
          <span
            aria-label={HIGHLIGHT_LABEL[annotation.color]}
            className={cn(
              "mt-1.5 h-3 w-3 shrink-0 rounded-full",
              HIGHLIGHT_SWATCH[annotation.color],
            )}
            role="img"
          />
        ) : (
          <Bookmark
            aria-label="Bookmark"
            className="mt-1 h-4 w-4 shrink-0 fill-current text-primary"
            role="img"
          />
        )}
        {jumpable ? (
          <Button
            aria-describedby={detailsId}
            aria-label={`Go to ${name}`}
            className="min-w-0 flex-1 rounded-sm px-1 py-0.5 text-left hover:bg-accent"
            onClick={() => {
              onJump(annotation);
              onOpenChange(false);
            }}
            variant="unstyled"
          >
            {body}
          </Button>
        ) : (
          <div className="min-w-0 flex-1 px-1 py-0.5">{body}</div>
        )}
        <Button
          aria-label={`Edit note for ${name}`}
          onClick={() => {
            setEditing(annotation);
            setEditOpen(true);
          }}
          ref={(button) => {
            if (button) editButtons.current.set(annotation.id, button);
            else editButtons.current.delete(annotation.id);
          }}
          size="icon-sm"
          variant="ghost"
        >
          <Pencil />
        </Button>
        <Button
          aria-label={`Delete ${name}`}
          disabled={
            deleteAnnotation.isPending &&
            deleteAnnotation.variables === annotation.id
          }
          onClick={() =>
            deleteAnnotation.mutate(annotation.id, {
              onError: (error) =>
                toastRequestError(
                  error,
                  isHighlight(annotation)
                    ? "Failed to delete highlight"
                    : "Failed to delete bookmark",
                ),
            })
          }
          size="icon-sm"
          variant="ghost"
        >
          <Trash2 />
        </Button>
      </li>
    );
  };

  return (
    <>
      <Sheet onOpenChange={onOpenChange} open={open}>
        <SheetContent
          className="flex w-full flex-col sm:max-w-sm"
          ref={panelRef}
        >
          <SheetHeader>
            <SheetTitle>Bookmarks and Highlights</SheetTitle>
            <SheetDescription>
              Go back to a place you marked. Back returns you to where you were.
            </SheetDescription>
          </SheetHeader>
          <div className="-mx-2 min-h-0 flex-1 overflow-y-auto px-2">
            {query.error && !annotations ? (
              <QueryError
                fallback="Failed to load bookmarks and highlights"
                query={query}
              />
            ) : !annotations ? (
              query.isEnabled && <LoadingSpinner />
            ) : annotations.length === 0 ? (
              <p className="py-4 text-sm text-muted-foreground">
                Nothing marked yet. Use the Bookmark button to mark a page
                {query.data?.highlights
                  ? ", or select text to highlight it."
                  : "."}
              </p>
            ) : (
              <>
                <ul className="space-y-2">
                  {placed.map((annotation) => row(annotation, true))}
                </ul>
                {unfound.length > 0 && (
                  <section
                    aria-labelledby="unfound-annotations"
                    className="mt-4"
                  >
                    <h3
                      className="text-sm font-medium"
                      id="unfound-annotations"
                    >
                      Couldn't find this passage
                    </h3>
                    <p className="mb-2 text-xs text-muted-foreground">
                      This edition of the book doesn't have these passages as
                      they were highlighted.
                    </p>
                    <ul className="space-y-2">
                      {unfound.map((annotation) => row(annotation, false))}
                    </ul>
                  </section>
                )}
              </>
            )}
          </div>
        </SheetContent>
      </Sheet>
      <AnnotationNoteDialog
        description={
          editing?.page != null
            ? `Page ${(editing.page + 1).toLocaleString()}`
            : ((editing && annotationText(editing)) ?? "")
        }
        initialNote={editing?.note}
        isPending={updateAnnotation.isPending}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          const button = editing && editButtons.current.get(editing.id);
          (button ?? panelRef.current)?.focus();
        }}
        onOpenChange={setEditOpen}
        onSave={handleSaveNote}
        open={editOpen}
        title={
          editing && isHighlight(editing) ? "Highlight Note" : "Bookmark Note"
        }
      />
    </>
  );
};

export default AnnotationsSheet;
