import {
  closestCenter,
  DndContext,
  DragEndEvent,
  DragOverEvent,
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
import { ReactNode, useCallback, useEffect, useRef } from "react";

import { sortableDragEnded, sortableDragStarted } from "./sortableDrag";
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
  /** Called with the order a drag would drop into as it moves, for rows
   *  that show their place, and with null once it ends. */
  onPreviewChange?: (order: T[] | null) => void;
  /** Limits where a dragged item can go, such as within its list. */
  modifiers?: Modifier[];
}

/**
 * Keeps a dragged item within its list, moving only up and down, so it
 * isn't cut off at the edge of a dialog's body above or below the list.
 */
export const restrictToList: Modifier = ({
  transform,
  draggingNodeRect,
  containerNodeRect,
}) => {
  if (!draggingNodeRect || !containerNodeRect) return { ...transform, x: 0 };
  let y = transform.y;
  if (draggingNodeRect.top + y < containerNodeRect.top) {
    y = containerNodeRect.top - draggingNodeRect.top;
  } else if (draggingNodeRect.bottom + y > containerNodeRect.bottom) {
    y = containerNodeRect.bottom - draggingNodeRect.bottom;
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
  onPreviewChange,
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

  // A drag counts as underway from its start until it ends, is canceled,
  // or the list goes away mid-drag. endDrag keeps one identity, so the
  // cleanup below runs only when the list goes, not each time a caller
  // passes a new onPreviewChange.
  const dragging = useRef(false);
  const previewChange = useRef(onPreviewChange);
  useEffect(() => {
    previewChange.current = onPreviewChange;
  });
  const endDrag = useCallback(() => {
    if (!dragging.current) return;
    dragging.current = false;
    sortableDragEnded();
    previewChange.current?.(null);
  }, []);
  useEffect(() => endDrag, [endDrag]);

  const itemIds = items.map((item, index) => getItemId(item, index));

  const handleDragOver = useCallback(
    ({ active, over }: DragOverEvent) => {
      if (!onPreviewChange) return;
      const from = itemIds.indexOf(String(active.id));
      const to = over ? itemIds.indexOf(String(over.id)) : -1;
      onPreviewChange(from < 0 || to < 0 ? items : arrayMove(items, from, to));
    },
    [items, itemIds, onPreviewChange],
  );

  const handleDragEnd = useCallback(
    (event: DragEndEvent) => {
      endDrag();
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
    [items, getItemId, onReorder, onMove, endDrag],
  );

  const label = (id: UniqueIdentifier) => {
    const at = itemIds.indexOf(String(id));
    return at < 0 || !getItemLabel ? "The item" : getItemLabel(items[at]);
  };
  const place = (id: UniqueIdentifier) =>
    `position ${itemIds.indexOf(String(id)) + 1} of ${itemIds.length}`;
  const announcements: Announcements | undefined = getItemLabel && {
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
      `Moving ${label(active.id)} was canceled. It stays where it was.`,
  };

  return (
    <DndContext
      accessibility={announcements ? { announcements } : undefined}
      collisionDetection={closestCenter}
      modifiers={modifiers}
      onDragCancel={endDrag}
      onDragEnd={handleDragEnd}
      onDragOver={handleDragOver}
      onDragStart={() => {
        if (!dragging.current) {
          dragging.current = true;
          sortableDragStarted();
        }
        onPreviewChange?.(items);
      }}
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
