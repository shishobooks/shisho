import { Check, Copy, NotebookPen, Trash2 } from "lucide-react";
import { useEffect, useRef } from "react";

import { Button } from "@/components/ui/button";
import {
  Popover,
  PopoverAnchor,
  PopoverContent,
} from "@/components/ui/popover";
import {
  HIGHLIGHT_COLORS,
  HIGHLIGHT_LABEL,
  HIGHLIGHT_SWATCH,
  type ScreenRect,
} from "@/libraries/annotations";
import { cn } from "@/libraries/utils";
import type { AnnotationColor, AnnotationResponse } from "@/types";

function Anchor({ rect }: { rect: ScreenRect }) {
  return (
    <PopoverAnchor asChild>
      <div
        aria-hidden="true"
        className="pointer-events-none fixed"
        style={rect}
      />
    </PopoverAnchor>
  );
}

function ColorButtons({
  current,
  onColor,
  disabled,
}: {
  current?: AnnotationColor | null;
  onColor: (color: AnnotationColor) => void;
  disabled?: boolean;
}) {
  return (
    <div
      aria-label="Highlight color"
      className="flex items-center gap-1"
      role="group"
    >
      {HIGHLIGHT_COLORS.map((color) => (
        <Button
          aria-label={`Highlight ${HIGHLIGHT_LABEL[color].toLowerCase()}`}
          aria-pressed={current ? current === color : undefined}
          className="rounded-full"
          disabled={disabled}
          key={color}
          onClick={() => onColor(color)}
          size="icon-sm"
          variant="ghost"
        >
          <span
            className={cn(
              "flex h-5 w-5 items-center justify-center rounded-full ring-1 ring-black/10",
              HIGHLIGHT_SWATCH[color],
            )}
          >
            {current === color && <Check className="h-3 w-3 text-black/70" />}
          </span>
        </Button>
      ))}
    </div>
  );
}

interface SelectionToolbarProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  rect: ScreenRect | null;
  /** Whether this File's readers offer Highlights. */
  highlights: boolean;
  onColor: (color: AnnotationColor) => void;
  onNote: () => void;
  onCopy: () => void;
  pending: boolean;
}

// The toolbar over selected text: a color highlights it at once, Note
// highlights it and opens its note, and Copy copies it.
export function SelectionToolbar({
  open,
  onOpenChange,
  rect,
  highlights,
  onColor,
  onNote,
  onCopy,
  pending,
}: SelectionToolbarProps) {
  return (
    <Popover onOpenChange={onOpenChange} open={open}>
      {rect && <Anchor rect={rect} />}
      <PopoverContent
        aria-label="Selected text"
        className="flex w-auto items-center gap-1 p-1"
        collisionPadding={16}
        // The selection stays in the book, so focus does too.
        onOpenAutoFocus={(e) => e.preventDefault()}
        side="top"
      >
        {highlights && (
          <>
            <ColorButtons disabled={pending} onColor={onColor} />
            <Button
              disabled={pending}
              onClick={onNote}
              size="sm"
              variant="ghost"
            >
              <NotebookPen className="h-4 w-4" />
              Note
            </Button>
          </>
        )}
        <Button onClick={onCopy} size="sm" variant="ghost">
          <Copy className="h-4 w-4" />
          Copy
        </Button>
      </PopoverContent>
    </Popover>
  );
}

interface HighlightPopoverProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  rect: ScreenRect | null;
  /** The Highlights under the tap, newest first. */
  highlights: AnnotationResponse[];
  /** The one chosen, when there are several. */
  chosen: AnnotationResponse | null;
  onChoose: (highlight: AnnotationResponse) => void;
  onColor: (highlight: AnnotationResponse, color: AnnotationColor) => void;
  onNote: (highlight: AnnotationResponse) => void;
  onDelete: (highlight: AnnotationResponse) => void;
  pending: boolean;
}

// A tapped Highlight: its note, a change of color, and Delete. Where
// Highlights overlap, a tap lists each to choose from.
export function HighlightPopover({
  open,
  onOpenChange,
  rect,
  highlights,
  chosen,
  onChoose,
  onColor,
  onNote,
  onDelete,
  pending,
}: HighlightPopoverProps) {
  const shown = chosen ?? (highlights.length === 1 ? highlights[0] : null);
  const contentRef = useRef<HTMLDivElement>(null);
  // Focus on its own color, not the first: a ring on another would look
  // like a second color chosen.
  const focusOwn = () => {
    const own = contentRef.current?.querySelector<HTMLElement>(
      '[aria-pressed="true"]',
    );
    own?.focus();
    return own != null;
  };
  // Choosing one of overlapping Highlights takes away the button that had
  // focus, so focus goes to the chosen one's color, once it's on when a
  // color change is still being saved.
  const chosenId = chosen?.id;
  useEffect(() => {
    if (chosenId == null || pending) return;
    if (contentRef.current?.contains(document.activeElement)) return;
    focusOwn();
  }, [chosenId, pending]);
  return (
    <Popover onOpenChange={onOpenChange} open={open}>
      {rect && <Anchor rect={rect} />}
      <PopoverContent
        aria-label="Highlight"
        className="w-72 max-w-[calc(100vw-2rem)] space-y-2 p-3"
        collisionPadding={16}
        onOpenAutoFocus={(e) => {
          if (focusOwn()) e.preventDefault();
        }}
        ref={contentRef}
      >
        {shown ? (
          <>
            <ColorButtons
              current={shown.color}
              disabled={pending}
              onColor={(color) => onColor(shown, color)}
            />
            {shown.note ? (
              <p className="whitespace-pre-wrap break-words text-sm">
                {shown.note}
              </p>
            ) : (
              <p className="text-sm text-muted-foreground">No note.</p>
            )}
            <div className="flex items-center justify-between gap-2">
              <Button onClick={() => onNote(shown)} size="sm" variant="outline">
                <NotebookPen className="h-4 w-4" />
                {shown.note ? "Edit note" : "Add note"}
              </Button>
              <Button
                disabled={pending}
                onClick={() => onDelete(shown)}
                size="sm"
                variant="ghost"
              >
                <Trash2 className="h-4 w-4" />
                Delete
              </Button>
            </div>
          </>
        ) : (
          <>
            <p className="text-xs text-muted-foreground">
              These highlights overlap. Choose one.
            </p>
            <ul className="space-y-1">
              {highlights.map((highlight) => (
                <li key={highlight.id}>
                  <Button
                    className="flex w-full items-start gap-2 rounded-sm px-1 py-1 text-left hover:bg-accent"
                    onClick={() => onChoose(highlight)}
                    variant="unstyled"
                  >
                    {highlight.color && (
                      <span
                        className={cn(
                          "mt-1 h-3 w-3 shrink-0 rounded-full",
                          HIGHLIGHT_SWATCH[highlight.color],
                        )}
                      />
                    )}
                    <span className="line-clamp-2 text-sm">
                      {highlight.text}
                    </span>
                  </Button>
                </li>
              ))}
            </ul>
          </>
        )}
      </PopoverContent>
    </Popover>
  );
}
