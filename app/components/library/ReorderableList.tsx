import { ArrowDown, ArrowUp, GripVertical } from "lucide-react";
import { useLayoutEffect, useRef, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import {
  restrictToList,
  SortableList,
  type DragHandleProps,
} from "@/components/ui/SortableList";

interface ReorderableListProps<T> {
  items: T[];
  /** A key that stays with the item as it moves, such as its server id. */
  getItemId: (item: T) => string;
  /** Names the item in its controls: "Drag X", "Move X up". */
  getLabel: (item: T) => string;
  onReorder: (items: T[]) => void;
  /** What the row shows of the item. order is the order the items would
   *  take if the drag underway dropped now, or their order when there's
   *  none, and index is the item's place in it. */
  renderContent: (item: T, index: number, order: T[]) => ReactNode;
  /** Where screen readers hear a dragged item is, for rows numbered
   *  other than by their place in the list. */
  describePlace?: (item: T, order: T[]) => string;
  /** A control before the content, such as a checkbox. */
  renderLeading?: (item: T) => ReactNode;
  /** Holds the order still, as while it's being saved. */
  disabled?: boolean;
  /** Marks an item that stays in its place: it has no handle and no
   *  buttons, and only the others move past it. */
  isLocked?: (item: T) => boolean;
}

type Direction = "up" | "down";

const MODIFIERS = [restrictToList];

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
  describePlace,
  disabled = false,
  isLocked,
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
      describePlace={describePlace}
      getItemId={(item) => getItemId(item)}
      getItemLabel={getLabel}
      items={items}
      modifiers={MODIFIERS}
      onReorder={(next) => {
        if (!disabled) onReorder(next);
      }}
      renderItem={(item, index, drag: DragHandleProps, order) => {
        const id = getItemId(item);
        const label = getLabel(item);
        const still = disabled || (isLocked?.(item) ?? false);
        return (
          <div className="flex items-center gap-2 rounded-md border px-2 py-1">
            <Button
              aria-label={`Drag ${label}`}
              className="cursor-grab touch-none text-muted-foreground hover:text-foreground disabled:cursor-default"
              disabled={still}
              size="icon-sm-touch"
              variant="ghost"
              {...(still ? {} : drag.attributes)}
              {...(still ? {} : drag.listeners)}
            >
              <GripVertical className="h-4 w-4" />
            </Button>
            {renderLeading?.(item)}
            <div className="min-w-0 flex-1 text-sm">
              {renderContent(item, order.indexOf(item), order)}
            </div>
            <Button
              aria-label={`Move ${label} up`}
              disabled={still || index === 0}
              onClick={() => move(index, "up")}
              ref={buttonRef(id, "up")}
              size="icon-sm-touch"
              variant="ghost"
            >
              <ArrowUp className="h-4 w-4" />
            </Button>
            <Button
              aria-label={`Move ${label} down`}
              disabled={still || index === items.length - 1}
              onClick={() => move(index, "down")}
              ref={buttonRef(id, "down")}
              size="icon-sm-touch"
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
