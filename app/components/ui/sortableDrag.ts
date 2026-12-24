// Whether a SortableList drag is underway anywhere on the page. Radix
// dialogs see Escape before dnd-kit does, so DialogContent asks this to let
// Escape cancel the drag rather than close the dialog under it.
let activeDrags = 0;

export const isSortableDragActive = () => activeDrags > 0;

export const sortableDragStarted = () => {
  activeDrags += 1;
};

export const sortableDragEnded = () => {
  activeDrags = Math.max(0, activeDrags - 1);
};
