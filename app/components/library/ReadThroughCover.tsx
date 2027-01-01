import { useState } from "react";

import CoverImage from "@/components/library/CoverImage";
import CoverPlaceholder from "@/components/library/CoverPlaceholder";
import { cn } from "@/libraries/utils";
import type { ReadingHistoryBook } from "@/types";
import { bookCoverUrl, hasCover } from "@/utils/coverUrl";

// A Read-through's Book cover on Reading History and Reading Stats, or a
// placeholder when the Book was deleted, is out of reach, or has no cover.
// className sizes it, for a smaller cover in a compact row.
const ReadThroughCover = ({
  book,
  className,
}: {
  book: ReadingHistoryBook | null;
  className?: string;
}) => {
  const [failed, setFailed] = useState(false);
  const showCover = !!book && hasCover(book) && !failed;
  return (
    <div
      className={cn(
        "relative h-16 w-11 shrink-0 overflow-hidden rounded bg-muted",
        className,
      )}
    >
      {showCover ? (
        <CoverImage
          alt=""
          className="h-full w-full object-cover"
          onError={() => setFailed(true)}
          src={bookCoverUrl(book)}
        />
      ) : (
        <CoverPlaceholder className="absolute inset-0" variant="book" />
      )}
    </div>
  );
};

export default ReadThroughCover;
