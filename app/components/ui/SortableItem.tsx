import { useSortable } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { ReactNode } from "react";

export interface DragHandleProps {
  attributes: ReturnType<typeof useSortable>["attributes"];
  listeners: ReturnType<typeof useSortable>["listeners"];
  /** Where the item sits in the order a drag would drop into, for a row
   *  that shows its place; its index when nothing is being dragged. */
  previewIndex: number;
}

// The place of the item at index once the item at activeIndex is dropped at
// overIndex.
const placeAfterDrop = (
  index: number,
  activeIndex: number,
  overIndex: number,
) => {
  if (activeIndex < 0 || overIndex < 0) return index;
  if (index === activeIndex) return overIndex;
  if (activeIndex < index && index <= overIndex) return index - 1;
  if (overIndex <= index && index < activeIndex) return index + 1;
  return index;
};

interface SortableItemProps {
  id: string;
  children: (dragHandleProps: DragHandleProps) => ReactNode;
}

export function SortableItem({ id, children }: SortableItemProps) {
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
    index,
    activeIndex,
    overIndex,
  } = useSortable({ id });

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.5 : 1,
  };

  return (
    <div ref={setNodeRef} style={style}>
      {children({
        attributes,
        listeners,
        previewIndex: placeAfterDrop(index, activeIndex, overIndex),
      })}
    </div>
  );
}
