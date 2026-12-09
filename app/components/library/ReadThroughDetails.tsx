import { Star } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import TruncatedText from "@/components/library/TruncatedText";
import { Badge } from "@/components/ui/badge";
import type { ReadThroughEntry } from "@/types";
import { formatCount, formatRating } from "@/utils/format";

// A Read-through's title, authors, and a line of details, as Reading History
// and Reading Stats list them. The title links to the Book only while the
// user can reach it, and a badge says why it doesn't. An Unlinked
// Read-through also shows the Rating it holds until it's linked; a Book's
// Rating is on the Book.
const ReadThroughDetails = ({
  entry,
  children,
}: {
  entry: ReadThroughEntry;
  children: ReactNode;
}) => {
  const title = (
    <TruncatedText className="truncate">{entry.title}</TruncatedText>
  );
  const ratingUnits = entry.unlinked ? entry.read_through.rating_units : null;
  const stars = ratingUnits ? ratingUnits / 4 : null;
  return (
    <div className="min-w-0 flex-1">
      {/* TruncatedText renders a div, which a <p> can't hold. */}
      <div className="min-w-0 text-sm font-medium">
        {entry.book ? (
          <Link
            className="block min-w-0 hover:underline"
            to={`/libraries/${entry.book.library_id}/books/${entry.book.id}`}
          >
            {title}
          </Link>
        ) : (
          title
        )}
      </div>
      {entry.authors.length > 0 && (
        <p className="truncate text-xs text-muted-foreground">
          {entry.authors.join(", ")}
        </p>
      )}
      <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
        {children}
        {stars !== null && (
          <span
            aria-label={`Rated ${formatCount(stars, "star")}`}
            className="inline-flex items-center gap-0.5 text-muted-foreground"
            role="img"
          >
            <Star
              aria-hidden="true"
              className="h-3 w-3 fill-amber-400 text-amber-400"
            />
            {formatRating(stars)}
          </span>
        )}
        {entry.unlinked && (
          <Badge className="text-[11px]" variant="outline">
            Unlinked
          </Badge>
        )}
        {!entry.unlinked && !entry.book && (
          <Badge className="text-[11px]" variant="outline">
            No access to this library
          </Badge>
        )}
      </div>
    </div>
  );
};

export default ReadThroughDetails;
