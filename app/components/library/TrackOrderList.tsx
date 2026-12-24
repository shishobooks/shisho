import { ReorderableList } from "@/components/library/ReorderableList";
import TruncatedText from "@/components/library/TruncatedText";
import { formatPlayerTime } from "@/utils/format";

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
}

interface TrackOrderListProps<T extends TrackOrderRow> {
  /** The rows in the order they're to play. */
  rows: T[];
  onReorder: (rows: T[]) => void;
  disabled?: boolean;
}

/**
 * Tracks for the user to put in the order they play: each one's place, its
 * path (with its title tag beneath, when it has one), and its length, laid
 * out as the File's Tracks section lists them.
 */
export function TrackOrderList<T extends TrackOrderRow>({
  rows,
  onReorder,
  disabled,
}: TrackOrderListProps<T>) {
  return (
    <ReorderableList<T>
      disabled={disabled}
      getItemId={(row) => row.key}
      getLabel={(row) => row.path}
      items={rows}
      onReorder={onReorder}
      renderContent={(row, index) => (
        <div className="flex items-center gap-3">
          <span className="w-8 shrink-0 text-right text-sm tabular-nums text-muted-foreground">
            {(index + 1).toLocaleString()}
          </span>
          <div className="min-w-0 flex-1">
            <TruncatedText className="truncate text-sm">
              {row.path}
            </TruncatedText>
            {row.title && (
              <TruncatedText className="truncate text-xs text-muted-foreground">
                {row.title}
              </TruncatedText>
            )}
          </div>
          {row.durationSeconds != null && (
            <span className="shrink-0 font-mono text-sm text-muted-foreground">
              {formatPlayerTime(row.durationSeconds)}
            </span>
          )}
        </div>
      )}
    />
  );
}
