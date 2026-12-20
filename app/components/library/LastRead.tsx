import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { formatDate, formatDateTime } from "@/utils/format";
import { formatLastRead, formatLastReadDay } from "@/utils/readingProgress";

interface LastReadProps {
  lastReadAt: string;
  // The day of the latest reading when it knows only its day, such as
  // listening imported from Audible. lastReadAt is then a placeholder, so
  // only the day shows.
  lastReadDay?: string | null;
  className?: string;
}

// "Last read 5 days ago", with the full date and time in a tooltip. The line
// isn't a control, so a screen reader gets the full time as text instead; it
// takes no tab stop, which on a card in selection mode is the overlay's.
// Reading that knows only its day shows its day and never a time.
const LastRead = ({ lastReadAt, lastReadDay, className }: LastReadProps) => {
  const full = lastReadDay
    ? formatDate(lastReadDay)
    : formatDateTime(lastReadAt);
  return (
    <>
      <Tooltip delayDuration={300}>
        <TooltipTrigger asChild>
          <time className={className} dateTime={lastReadDay ?? lastReadAt}>
            {lastReadDay
              ? formatLastReadDay(lastReadDay)
              : formatLastRead(lastReadAt)}
          </time>
        </TooltipTrigger>
        <TooltipContent>{full}</TooltipContent>
      </Tooltip>
      <span className="sr-only">{full}</span>
    </>
  );
};

export default LastRead;
