import type { UseQueryResult } from "@tanstack/react-query";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import SessionRow from "@/components/library/SessionRow";
import {
  useBookOtherSessions,
  useReadThroughSessions,
} from "@/hooks/queries/reading";
import { useSessionDelete } from "@/hooks/useSessionDelete";
import type { ShishoAPIError } from "@/libraries/api";
import type { ReadThroughSession, ReadThroughSessionsResponse } from "@/types";
import { formatDayTime, formatShortDay } from "@/utils/format";
import { dayIn } from "@/utils/readingCalendar";
import { sessionName } from "@/utils/readingStats";

// When a Session ran, from the day it started: "Jun 1, 7:00 AM to 8:00 AM",
// or "Jun 1" alone for one that knows only its day, as Audible's do.
const sessionWhen = (session: ReadThroughSession, timeZone: string) => {
  const day = dayIn(session.started_at, timeZone);
  if (session.day_only) {
    return formatShortDay(day);
  }
  return `${formatShortDay(day)}, ${formatDayTime(session.started_at, day, timeZone)} to ${formatDayTime(session.ended_at, day, timeZone)}`;
};

/**
 * A list of Reading Sessions, oldest first, each with a delete that asks
 * first. `title` names the Book in the confirmation.
 */
const SessionList = ({
  query,
  title,
}: {
  query: UseQueryResult<ReadThroughSessionsResponse, ShishoAPIError>;
  title: string;
}) => {
  const data = query.data;
  const sessionDelete = useSessionDelete();

  if (query.error && !data) {
    return (
      <QueryError fallback="Failed to load reading sessions" query={query} />
    );
  }
  // Another list's sessions, shown while this one loads, must never be
  // offered for deleting.
  if (!data || query.isPlaceholderData) {
    return <LoadingSpinner className="py-3" />;
  }
  if (data.items.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">No reading sessions.</p>
    );
  }
  return (
    <>
      <ul
        aria-label={`Sessions of ${title}`}
        className="divide-y divide-border rounded-md border border-border"
      >
        {data.items.map((session) => {
          const when = sessionWhen(session, data.time_zone);
          return (
            <SessionRow
              className="pl-3"
              key={session.id}
              onDelete={() =>
                sessionDelete.requestDelete(
                  session.id,
                  `${title}, ${sessionName(session, when)}`,
                  session.source,
                )
              }
              session={session}
              title={title}
              when={when}
            />
          );
        })}
      </ul>
      {sessionDelete.dialog}
    </>
  );
};

/** Every Reading Session of one Read-through. */
const ReadThroughSessions = ({
  readThroughId,
  title,
}: {
  readThroughId: number;
  title: string;
}) => (
  <SessionList query={useReadThroughSessions(readThroughId)} title={title} />
);

/** A Book's Reading Sessions that are on no Read-through. */
export const BookOtherSessions = ({
  bookId,
  title,
}: {
  bookId: number;
  title: string;
}) => <SessionList query={useBookOtherSessions(bookId)} title={title} />;

export default ReadThroughSessions;
