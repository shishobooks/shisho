import { ArrowDown, ArrowUp, GripVertical } from "lucide-react";
import { useLayoutEffect, useRef, type ReactNode } from "react";

import TruncatedText from "@/components/library/TruncatedText";
import { Button } from "@/components/ui/button";
import {
  restrictToScrollArea,
  SortableList,
  type DragHandleProps,
} from "@/components/ui/SortableList";
import { cn } from "@/libraries/utils";
import { formatPlayerTime } from "@/utils/format";

interface ReorderableListProps<T> {
  items: T[];
  /** A key that stays with the item as it moves, such as its server id. */
  getItemId: (item: T) => string;
  /** Names the item in its controls: "Drag X", "Move X up". */
  getLabel: (item: T) => string;
  onReorder: (items: T[]) => void;
  /** What the row shows of the item. index is its place, which follows a
   *  drag as it happens. */
  renderContent: (item: T, index: number) => ReactNode;
  /** A control before the content, such as a checkbox. */
  renderLeading?: (item: T) => ReactNode;
  /** Holds the order still, as while it's being saved. */
  disabled?: boolean;
}

type Direction = "up" | "down";

const MODIFIERS = [restrictToScrollArea];

// Big enough to hit with a finger on a touch screen.
const CONTROL_SIZE = "pointer-coarse:h-9 pointer-coarse:w-9";

/**
 * Rows the user puts in order by dragging, or with the buttons on each row,
 * which work from the keyboard and on a phone. Combine Files and Reorder
 * Tracks share it, so the two look and work the same.
 */
export function ReorderableList<T>({
  items,
  getItemId,
  getLabel,
  onReorder,
  renderContent,
  renderLeading,
  disabled = false,
}: ReorderableListProps<T>) {
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  // The button pressed, so focus stays with the row it moved rather than
  // dropping to the page when the list re-renders.
  const pendingFocus = useRef<{ id: string; direction: Direction } | null>(
    null,
  );

  useLayoutEffect(() => {
    const pending = pendingFocus.current;
    if (!pending) return;
    pendingFocus.current = null;
    const other = pending.direction === "up" ? "down" : "up";
    const target = [pending.direction, other]
      .map((d) => buttons.current.get(`${pending.id}:${d}`))
      .find((button) => button && !button.disabled);
    target?.focus();
  }, [items]);

  const move = (index: number, direction: Direction) => {
    const next = [...items];
    const [entry] = next.splice(index, 1);
    next.splice(index + (direction === "up" ? -1 : 1), 0, entry);
    pendingFocus.current = { id: getItemId(entry), direction };
    onReorder(next);
  };

  const buttonRef =
    (id: string, direction: Direction) => (el: HTMLButtonElement | null) => {
      const key = `${id}:${direction}`;
      if (el) buttons.current.set(key, el);
      else buttons.current.delete(key);
    };

  return (
    <SortableList<T>
      getItemId={(item) => getItemId(item)}
      getItemLabel={getLabel}
      items={items}
      modifiers={MODIFIERS}
      onReorder={(next) => {
        if (!disabled) onReorder(next);
      }}
      renderItem={(item, index, drag: DragHandleProps) => {
        const id = getItemId(item);
        const label = getLabel(item);
        return (
          <div className="flex items-center gap-2 rounded-md border px-2 py-1">
            <Button
              aria-label={`Drag ${label}`}
              className={cn(
                "cursor-grab touch-none text-muted-foreground hover:text-foreground disabled:cursor-default",
                CONTROL_SIZE,
              )}
              disabled={disabled}
              size="icon-sm"
              variant="ghost"
              {...(disabled ? {} : drag.attributes)}
              {...(disabled ? {} : drag.listeners)}
            >
              <GripVertical className="h-4 w-4" />
            </Button>
            {renderLeading?.(item)}
            <div className="min-w-0 flex-1 text-sm">
              {renderContent(item, drag.previewIndex)}
            </div>
            <Button
              aria-label={`Move ${label} up`}
              className={CONTROL_SIZE}
              disabled={disabled || index === 0}
              onClick={() => move(index, "up")}
              ref={buttonRef(id, "up")}
              size="icon-sm"
              variant="ghost"
            >
              <ArrowUp className="h-4 w-4" />
            </Button>
            <Button
              aria-label={`Move ${label} down`}
              className={CONTROL_SIZE}
              disabled={disabled || index === items.length - 1}
              onClick={() => move(index, "down")}
              ref={buttonRef(id, "down")}
              size="icon-sm"
              variant="ghost"
            >
              <ArrowDown className="h-4 w-4" />
            </Button>
          </div>
        );
      }}
    />
  );
}

interface OrderedRowContentProps {
  /** The row's place in the order, from 0. */
  index: number;
  /** What the row is, such as a Track's path or a File's name. */
  primary: string;
  /** Shown beneath it, such as a Track's title tag. */
  secondary?: string | null;
  durationSeconds?: number | null;
}

/**
 * A row of a ReorderableList of audio: its place, what it is, and its
 * length, laid out as a File's Tracks section lists its Tracks. Reorder
 * Tracks and Combine Files share it.
 */
export function OrderedRowContent({
  index,
  primary,
  secondary,
  durationSeconds,
}: OrderedRowContentProps) {
  return (
    <div className="flex items-center gap-3">
      <span className="w-8 shrink-0 text-right text-sm tabular-nums text-muted-foreground">
        {(index + 1).toLocaleString()}
      </span>
      <div className="min-w-0 flex-1">
        <TruncatedText className="truncate text-sm">{primary}</TruncatedText>
        {secondary && (
          <TruncatedText className="truncate text-xs text-muted-foreground">
            {secondary}
          </TruncatedText>
        )}
      </div>
      {durationSeconds != null && durationSeconds > 0 && (
        <span className="shrink-0 font-mono text-sm text-muted-foreground">
          {formatPlayerTime(durationSeconds)}
        </span>
      )}
    </div>
  );
}
