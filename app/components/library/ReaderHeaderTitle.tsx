import { ArrowLeft } from "lucide-react";

import ReaderTooltip from "@/components/library/ReaderTooltip";
import { Button } from "@/components/ui/button";
import { useLeaveReader } from "@/hooks/useLeaveReader";

interface ReaderHeaderTitleProps {
  libraryId: number | string;
  bookId: number;
  title: string;
}

// The left of a reader's or the player's header: a way out, which goes Back
// rather than adding the book page on top, and what's open.
export default function ReaderHeaderTitle({
  libraryId,
  bookId,
  title,
}: ReaderHeaderTitleProps) {
  const leave = useLeaveReader(libraryId, bookId);
  return (
    <div className="flex min-w-9 flex-1 items-center gap-2">
      <ReaderTooltip label="Back to the book">
        <Button
          aria-label="Back"
          className="shrink-0"
          onClick={leave}
          size="icon"
          variant="ghost"
        >
          <ArrowLeft className="h-5 w-5" />
        </Button>
      </ReaderTooltip>
      {/* A phone's header holds the buttons and the chapter, with no room
          left for a title worth reading. */}
      <span
        className="hidden min-w-0 truncate text-sm font-medium sm:block"
        title={title}
      >
        {title}
      </span>
    </div>
  );
}
