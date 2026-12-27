import { OrderedRowContent } from "@/components/library/OrderedRowContent";
import { ReorderableList } from "@/components/library/ReorderableList";

/** One Track as the list shows it. Rows needn't be saved Tracks yet, so a
 *  list can mix a File's Tracks with files still to be added to it. */
export interface TrackOrderRow {
  /** Stays with the row as it moves. */
  key: string;
  /** The path within the Book folder, or the file's name. */
  path: string;
  /** The title tag, shown beneath the path. */
  title?: string | null;
  durationSeconds?: number | null;
  /** A word beside the path, such as "New" for a file still to be added. */
  tag?: string;
}

interface TrackOrderListProps<T extends TrackOrderRow> {
  /** The rows in the order they're to play. */
  rows: T[];
  onReorder: (rows: T[]) => void;
  disabled?: boolean;
  /** Marks a row that stays where it is while the others move. */
  isLocked?: (row: T) => boolean;
}

/**
 * Tracks for the user to put in the order they play: each one's place, its
 * path (with its title tag beneath, when it has one), and its length.
 */
export function TrackOrderList<T extends TrackOrderRow>({
  rows,
  onReorder,
  disabled,
  isLocked,
}: TrackOrderListProps<T>) {
  return (
    <ReorderableList<T>
      disabled={disabled}
      getItemId={(row) => row.key}
      getLabel={(row) => row.path}
      isLocked={isLocked}
      items={rows}
      onReorder={onReorder}
      renderContent={(row, index) => (
        <OrderedRowContent
          durationSeconds={row.durationSeconds}
          index={index}
          primary={row.path}
          secondary={row.title}
          tag={row.tag}
        />
      )}
    />
  );
}
