import {
  closestCenter,
  DndContext,
  DragEndEvent,
  KeyboardSensor,
  PointerSensor,
  useDndContext,
  useSensor,
  useSensors,
  type Announcements,
  type ClientRect,
  type Modifier,
  type UniqueIdentifier,
} from "@dnd-kit/core";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { ReactNode, useCallback, useLayoutEffect } from "react";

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
  /** order is the order the items would take if the drag underway dropped
   *  now, or their order when there's none, for rows that show their
   *  place. */
  renderItem: (
    item: T,
    index: number,
    dragHandleProps: DragHandleProps,
    order: T[],
  ) => ReactNode;
  /** Names an item in what screen readers hear as it's dragged; without
   *  it they hear dnd-kit's ids. */
  getItemLabel?: (item: T) => string;
  /** Where screen readers hear a dragged item is, in the order it would
   *  drop into, for rows numbered other than by their place in the list.
   *  Defaults to "position 2 of 4". */
  describePlace?: (item: T, order: T[]) => string;
  /** Limits where a dragged item can go, such as within its list. */
  modifiers?: Modifier[];
}

const clampY = (y: number, dragged: ClientRect, top: number, bottom: number) =>
  Math.min(Math.max(y, top - dragged.top), bottom - dragged.bottom);

/**
 * Keeps a dragged item within its list, moving only up and down. A row
 * dragged with the pointer also stays within the part of the list in view,
 * so it isn't hidden past the edge of a dialog's scrolling body; one moved
 * from the keyboard can go further, as the body scrolls to follow it.
 */
export const restrictToList: Modifier = ({
  transform,
  activatorEvent,
  draggingNodeRect,
  containerNodeRect,
  scrollableAncestorRects,
}) => {
  if (!draggingNodeRect || !containerNodeRect) return { ...transform, x: 0 };
  let top = containerNodeRect.top;
  let bottom = containerNodeRect.bottom;
  const view = scrollableAncestorRects[0];
  const keyboard =
    typeof KeyboardEvent !== "undefined" &&
    activatorEvent instanceof KeyboardEvent;
  if (view && !keyboard) {
    top = Math.max(top, view.top);
    bottom = Math.min(bottom, view.bottom);
  }
  return {
    ...transform,
    x: 0,
    y: clampY(transform.y, draggingNodeRect, top, bottom),
  };
};

/** The order the items would take if the drag of active dropped on over. */
const dropOrder = <T,>(
  items: T[],
  ids: string[],
  active: UniqueIdentifier | null | undefined,
  over: UniqueIdentifier | null | undefined,
) => {
  const from = active == null ? -1 : ids.indexOf(String(active));
  const to = over == null ? -1 : ids.indexOf(String(over));
  return from < 0 || to < 0 ? items : arrayMove(items, from, to);
};

export function SortableList<T>({
  items,
  getItemId,
  onReorder,
  onMove,
  renderItem,
  getItemLabel,
  describePlace,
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

  const itemIds = items.map((item, index) => getItemId(item, index));

  const handleDragEnd = useCallback(
    (event: DragEndEvent) => {
      const { active, over } = event;
      if (!over || active.id === over.id) return;
      const oldIndex = itemIds.indexOf(String(active.id));
      const newIndex = itemIds.indexOf(String(over.id));
      // Either can be gone, if the items changed while it was dragged.
      if (oldIndex < 0 || newIndex < 0) return;
      onMove?.(oldIndex, newIndex);
      onReorder?.(arrayMove(items, oldIndex, newIndex));
    },
    [items, itemIds, onReorder, onMove],
  );

  const label = (id: UniqueIdentifier) => {
    const at = itemIds.indexOf(String(id));
    return at < 0 || !getItemLabel ? "The item" : getItemLabel(items[at]);
  };
  const place = (
    active: UniqueIdentifier,
    over: UniqueIdentifier | null | undefined,
  ) => {
    const order = dropOrder(items, itemIds, active, over);
    const at = dropOrder(itemIds, itemIds, active, over).indexOf(
      String(active),
    );
    if (at < 0) return "the list";
    return describePlace
      ? describePlace(order[at], order)
      : `position ${at + 1} of ${order.length}`;
  };
  const announcements: Announcements | undefined = getItemLabel && {
    onDragStart: ({ active }) =>
      `Picked up ${label(active.id)}, in ${place(active.id, active.id)}.`,
    onDragOver: ({ active, over }) =>
      over
        ? `${label(active.id)} moved to ${place(active.id, over.id)}.`
        : `${label(active.id)} is outside the list.`,
    onDragEnd: ({ active, over }) =>
      over
        ? `${label(active.id)} dropped in ${place(active.id, over.id)}.`
        : `${label(active.id)} dropped where it was.`,
    onDragCancel: ({ active }) =>
      `Moving ${label(active.id)} was canceled. It stays where it was.`,
  };

  return (
    <DndContext
      accessibility={announcements ? { announcements } : undefined}
      collisionDetection={closestCenter}
      modifiers={modifiers}
      onDragEnd={handleDragEnd}
      sensors={sensors}
    >
      <SortableContext items={itemIds} strategy={verticalListSortingStrategy}>
        <SortableRows
          getItemId={getItemId}
          itemIds={itemIds}
          items={items}
          renderItem={renderItem}
        />
      </SortableContext>
    </DndContext>
  );
}

/**
 * The rows, inside the DndContext so they read the drag as dnd-kit has it.
 * A drag counts as underway, for dialogs asking isSortableDragActive, from
 * when dnd-kit holds it until it ends or the list goes. Its own
 * onDragStart can fire for a drag it then never ends, when the pointer is
 * let go at once.
 */
function SortableRows<T>({
  items,
  itemIds,
  getItemId,
  renderItem,
}: {
  items: T[];
  itemIds: string[];
  getItemId: SortableListProps<T>["getItemId"];
  renderItem: SortableListProps<T>["renderItem"];
}) {
  const { active, over } = useDndContext();
  const dragging = active != null;
  useLayoutEffect(() => {
    if (!dragging) return;
    sortableDragStarted();
    return sortableDragEnded;
  }, [dragging]);

  const order = dropOrder(items, itemIds, active?.id, over?.id);
  return (
    <div className="space-y-2">
      {items.map((item, index) => (
        <SortableItem id={getItemId(item, index)} key={getItemId(item, index)}>
          {(dragHandleProps) => renderItem(item, index, dragHandleProps, order)}
        </SortableItem>
      ))}
    </div>
  );
}
