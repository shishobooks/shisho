import {
  closestCenter,
  DndContext,
  DragEndEvent,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { ReactNode, useCallback } from "react";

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
}

export function SortableList<T>({
  items,
  getItemId,
  onReorder,
  onMove,
  renderItem,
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

  return (
    <DndContext
      collisionDetection={closestCenter}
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
