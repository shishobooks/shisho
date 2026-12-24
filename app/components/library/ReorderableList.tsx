import { ArrowDown, ArrowUp, GripVertical } from "lucide-react";
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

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
  /** A control before the content, such as a checkbox. */
  renderLeading?: (item: T) => ReactNode;
  /** Holds the order still, as while it's being saved. */
  disabled?: boolean;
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
  disabled = false,
}: ReorderableListProps<T>) {
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  // The button pressed, so focus stays with the row it moved rather than
  // dropping to the page when the list re-renders.
  const pendingFocus = useRef<{ id: string; direction: Direction } | null>(
    null,
  );
  // The ids in the order a drag underway would drop into, kept as ids so
  // the rows show the items as they are now if they refresh mid-drag.
  const [previewIds, setPreviewIds] = useState<string[] | null>(null);
  const byId = new Map(items.map((item) => [getItemId(item), item]));
  const previewed = previewIds?.flatMap((id) => byId.get(id) ?? []);
  const order =
    previewed && previewed.length === items.length ? previewed : items;
  const placeOf = (id: string, index: number) => {
    const at = order.findIndex((o) => getItemId(o) === id);
    return at < 0 ? index : at;
  };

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
      onPreviewChange={(next) =>
        setPreviewIds(next && next.map((item) => getItemId(item)))
      }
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
              className="cursor-grab touch-none text-muted-foreground hover:text-foreground disabled:cursor-default"
              disabled={disabled}
              size="icon-sm-touch"
              variant="ghost"
              {...(disabled ? {} : drag.attributes)}
              {...(disabled ? {} : drag.listeners)}
            >
              <GripVertical className="h-4 w-4" />
            </Button>
            {renderLeading?.(item)}
            <div className="min-w-0 flex-1 text-sm">
              {renderContent(item, placeOf(id, index), order)}
            </div>
            <Button
              aria-label={`Move ${label} up`}
              disabled={disabled || index === 0}
              onClick={() => move(index, "up")}
              ref={buttonRef(id, "up")}
              size="icon-sm-touch"
              variant="ghost"
            >
              <ArrowUp className="h-4 w-4" />
            </Button>
            <Button
              aria-label={`Move ${label} down`}
              disabled={disabled || index === items.length - 1}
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
