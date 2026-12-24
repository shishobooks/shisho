import {
  closestCenter,
  DndContext,
  DragEndEvent,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  type Announcements,
  type Modifier,
  type UniqueIdentifier,
} from "@dnd-kit/core";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { ReactNode, useCallback, useMemo } from "react";

import { SortableItem, type DragHandleProps } from "./SortableItem";

export type { DragHandleProps };

interface SortableListProps<T> {
  items: T[];
  getItemId: (item: T, index: number) => string;
  onReorder?: (items: T[]) => void;
  /** Called with the moved item's old and new index, for callers that do
   * more with a move than reorder the items. */
  onMove?: (from: number, to: number) => void;
  renderItem: (
    item: T,
    index: number,
    dragHandleProps: DragHandleProps,
  ) => ReactNode;
  /** Names an item in what screen readers hear as it's dragged; without
   *  it they hear dnd-kit's ids. */
  getItemLabel?: (item: T) => string;
  /** Limits where a dragged item can go, such as within its scroll area. */
  modifiers?: Modifier[];
}

/**
 * Keeps a dragged item within its list and the area that scrolls it, such
 * as a dialog's body, so it isn't cut off at the edge, and moving only up
 * and down.
 */
export const restrictToScrollArea: Modifier = ({
  transform,
  draggingNodeRect,
  containerNodeRect,
  scrollableAncestorRects,
}) => {
  const scrollArea = scrollableAncestorRects[0];
  if (!draggingNodeRect || (!containerNodeRect && !scrollArea)) {
    return { ...transform, x: 0 };
  }
  const top = Math.max(
    containerNodeRect?.top ?? -Infinity,
    scrollArea?.top ?? -Infinity,
  );
  const bottom = Math.min(
    containerNodeRect?.bottom ?? Infinity,
    scrollArea?.bottom ?? Infinity,
  );
  let y = transform.y;
  if (draggingNodeRect.top + y < top) {
    y = top - draggingNodeRect.top;
  } else if (draggingNodeRect.bottom + y > bottom) {
    y = bottom - draggingNodeRect.bottom;
  }
  return { ...transform, x: 0, y };
};

export function SortableList<T>({
  items,
  getItemId,
  onReorder,
  onMove,
  renderItem,
  getItemLabel,
  modifiers,
}: SortableListProps<T>) {
  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: {
        distance: 8,
      },
    }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  );

  const handleDragEnd = useCallback(
    (event: DragEndEvent) => {
      const { active, over } = event;

      if (over && active.id !== over.id) {
        const oldIndex = items.findIndex(
          (item, idx) => getItemId(item, idx) === active.id,
        );
        const newIndex = items.findIndex(
          (item, idx) => getItemId(item, idx) === over.id,
        );

        onMove?.(oldIndex, newIndex);
        onReorder?.(arrayMove(items, oldIndex, newIndex));
      }
    },
    [items, getItemId, onReorder, onMove],
  );

  const itemIds = items.map((item, index) => getItemId(item, index));

  const announcements = useMemo<Announcements | undefined>(() => {
    if (!getItemLabel) return undefined;
    const ids = items.map((item, index) => getItemId(item, index));
    const label = (id: UniqueIdentifier) => {
      const at = ids.indexOf(String(id));
      return at < 0 ? "The item" : getItemLabel(items[at]);
    };
    const place = (id: UniqueIdentifier) =>
      `position ${ids.indexOf(String(id)) + 1} of ${ids.length}`;
    return {
      onDragStart: ({ active }) =>
        `Picked up ${label(active.id)}, in ${place(active.id)}.`,
      onDragOver: ({ active, over }) =>
        over
          ? `${label(active.id)} moved to ${place(over.id)}.`
          : `${label(active.id)} is outside the list.`,
      onDragEnd: ({ active, over }) =>
        over
          ? `${label(active.id)} dropped in ${place(over.id)}.`
          : `${label(active.id)} dropped where it was.`,
      onDragCancel: ({ active }) =>
        `Moving ${label(active.id)} was cancelled. It stays where it was.`,
    };
  }, [items, getItemId, getItemLabel]);

  return (
    <DndContext
      accessibility={announcements ? { announcements } : undefined}
      collisionDetection={closestCenter}
      modifiers={modifiers}
      onDragEnd={handleDragEnd}
      sensors={sensors}
    >
      <SortableContext items={itemIds} strategy={verticalListSortingStrategy}>
        <div className="space-y-2">
          {items.map((item, index) => (
            <SortableItem
              id={getItemId(item, index)}
              key={getItemId(item, index)}
            >
              {(dragHandleProps) => renderItem(item, index, dragHandleProps)}
            </SortableItem>
          ))}
        </div>
      </SortableContext>
    </DndContext>
  );
}
