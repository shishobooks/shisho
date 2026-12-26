import TruncatedText from "@/components/library/TruncatedText";
import { Badge } from "@/components/ui/badge";
import { formatPlayerTime } from "@/utils/format";

interface OrderedRowContentProps {
  /** The row's place in the order, from 0, or null for a row left out of
   *  it, such as a File not picked to combine. */
  index: number | null;
  /** What the row is, such as a Track's path or a File's name. */
  primary: string;
  /** Shown beneath it, such as a Track's title tag. */
  secondary?: string | null;
  /** The secondary line's full text, when it's cut down, such as a path. */
  secondaryTooltip?: string;
  durationSeconds?: number | null;
  /** A word beside primary, such as "New" for a Track still to be added. */
  tag?: string;
}

/**
 * A row of a ReorderableList of audio: its place, what it is, and its
 * length, laid out as a File's Tracks section lists its Tracks. On a
 * narrow screen the length goes beneath the name, leaving the name room
 * beside the row's controls. Reorder Tracks and Combine Files share it.
 */
export function OrderedRowContent({
  index,
  primary,
  secondary,
  secondaryTooltip,
  durationSeconds,
  tag,
}: OrderedRowContentProps) {
  const length =
    durationSeconds != null ? formatPlayerTime(durationSeconds) : null;
  return (
    <div className="flex items-center gap-2 sm:gap-3">
      <span className="w-5 shrink-0 text-right text-sm tabular-nums text-muted-foreground sm:w-8">
        {index != null && (index + 1).toLocaleString()}
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-2">
          <TruncatedText className="min-w-0 truncate text-sm">
            {primary}
          </TruncatedText>
          {tag && (
            <Badge className="shrink-0 text-[10px]" variant="secondary">
              {tag}
            </Badge>
          )}
        </div>
        {(secondary || length) && (
          <div className="flex min-w-0 items-baseline gap-2 text-xs text-muted-foreground">
            {secondary && (
              <TruncatedText
                className="min-w-0 truncate"
                tooltip={secondaryTooltip}
              >
                {secondary}
              </TruncatedText>
            )}
            {length && (
              <span className="shrink-0 font-mono sm:hidden">{length}</span>
            )}
          </div>
        )}
      </div>
      {length && (
        <span className="hidden shrink-0 font-mono text-sm text-muted-foreground sm:block">
          {length}
        </span>
      )}
    </div>
  );
}
