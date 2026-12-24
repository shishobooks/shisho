import { Trash2 } from "lucide-react";
import { Link } from "react-router-dom";

import { Button } from "@/components/ui/button";
import { useAuth } from "@/hooks/useAuth";
import { cn } from "@/libraries/utils";
import type { ReadingStatsDaySession, ReadThroughSession } from "@/types";
import { formatDuration } from "@/utils/format";
import {
  formatPace,
  sessionName,
  sessionProgressLine,
  sessionSourceLabel,
  withEstimate,
} from "@/utils/readingStats";

type SessionFields =
  | "seconds"
  | "start_percentage"
  | "end_percentage"
  | "kind"
  | "source"
  | "measured"
  | "device_id"
  | "device_name"
  | "day_only"
  | "pace";

/** What a session's line shows, from either of the APIs that list them. */
export type SessionLine = Pick<ReadThroughSession, SessionFields> &
  Pick<ReadingStatsDaySession, SessionFields>;

// SessionSource names where a session was read: the Device it came from,
// linking to its page, or the reader when it came from none.
const SessionSource = ({ session }: { session: SessionLine }) => {
  if (!session.device_id || !session.device_name) {
    return <>{sessionSourceLabel(session)}</>;
  }
  return (
    <>
      <Link
        className="underline underline-offset-2 hover:text-foreground"
        to={`/user/devices/${session.device_id}`}
      >
        {session.device_name}
      </Link>
      {withEstimate("", session.measured)}
    </>
  );
};

/**
 * One Reading Session as a line of a list: `when` it ran, how long, how far
 * it took the reader, how fast, and where, with a delete. `when` may be empty
 * where the list already says it, as a day's list does for a session that
 * knows only its day. `title` names its Book for the delete's accessible name,
 * which `sessionName` keeps apart from the Book's other sessions. Demo Mode
 * disables the delete, as it does the other reading controls.
 */
const SessionRow = ({
  session,
  when,
  title,
  onDelete,
  className,
}: {
  session: SessionLine;
  when: string;
  title: string;
  onDelete: () => void;
  className?: string;
}) => {
  const { demoMode } = useAuth();
  const progress = sessionProgressLine(session);
  return (
    <li className={cn("flex items-center gap-2 py-1 pr-1.5", className)}>
      <p className="min-w-0 flex-1 text-xs text-muted-foreground">
        {[
          when,
          formatDuration(session.seconds),
          progress,
          formatPace(session.pace),
        ]
          .filter(Boolean)
          .join(" · ")}
        {" · "}
        <SessionSource session={session} />
      </p>
      <Button
        aria-label={`Delete session of ${title}, ${sessionName(session, when)}`}
        className="shrink-0 text-muted-foreground hover:text-destructive"
        disabled={demoMode}
        onClick={onDelete}
        size="icon-sm"
        variant="ghost"
      >
        <Trash2 />
      </Button>
    </li>
  );
};

export default SessionRow;
