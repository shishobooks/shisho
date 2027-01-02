import { Bookmark } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import QueryError from "@/components/library/QueryError";
import { useBookAnnotations } from "@/hooks/queries/annotations";
import {
  annotationText,
  HIGHLIGHT_LABEL,
  HIGHLIGHT_SWATCH,
  isUnfound,
} from "@/libraries/annotations";
import { cn } from "@/libraries/utils";
import type { AnnotationResponse, Book, File } from "@/types";
import { fileLabel, formatPlayerTime } from "@/utils/format";
import { getReadingAction } from "@/utils/readingAction";

interface BookAnnotationsProps {
  book: Book;
}

// Where an Annotation opens: its File's reader, which goes to the one the
// URL names. The player has no way to start at a moment from its URL, so an
// audiobook Bookmark opens the player where the user left off.
const annotationUrl = (
  book: Book,
  file: File,
  annotation: AnnotationResponse,
) => {
  const reader = `/libraries/${book.library_id}/books/${book.id}/files/${file.id}/read`;
  return annotation.seconds != null
    ? reader
    : `${reader}?annotation=${annotation.id}`;
};

// What marks the place: the passage, the page, or the moment.
const placeText = (annotation: AnnotationResponse) => {
  if (annotation.page != null) {
    return `Page ${(annotation.page + 1).toLocaleString()}`;
  }
  if (annotation.seconds != null) return formatPlayerTime(annotation.seconds);
  return annotationText(annotation);
};

const AnnotationRow = ({
  annotation,
  href,
}: {
  annotation: AnnotationResponse;
  href: string | null;
}) => {
  const place = placeText(annotation);
  const unfound = isUnfound(annotation);
  const body: ReactNode = (
    <>
      {annotation.color ? (
        <span
          aria-label={HIGHLIGHT_LABEL[annotation.color]}
          className={cn(
            "mt-1.5 h-3 w-3 shrink-0 rounded-full",
            HIGHLIGHT_SWATCH[annotation.color],
          )}
          role="img"
        />
      ) : (
        <Bookmark
          aria-label="Bookmark"
          className="mt-0.5 h-4 w-4 shrink-0 fill-current text-primary"
          role="img"
        />
      )}
      <span className="min-w-0 flex-1">
        {annotation.chapter && (
          <span className="block truncate text-xs text-muted-foreground">
            {annotation.chapter}
          </span>
        )}
        {place && (
          <span
            className={cn(
              "block whitespace-pre-wrap break-words text-sm",
              annotation.text && annotation.page == null
                ? "line-clamp-3"
                : "font-medium",
            )}
          >
            {place}
          </span>
        )}
        {annotation.note && (
          <span className="mt-1 block whitespace-pre-wrap break-words text-sm italic text-muted-foreground">
            {annotation.note}
          </span>
        )}
        {unfound && (
          <span className="mt-1 block text-xs text-muted-foreground">
            Couldn't find this passage
          </span>
        )}
      </span>
    </>
  );
  return (
    <li>
      {href ? (
        <Link
          className="flex items-start gap-2 px-3 py-2 transition-colors hover:bg-muted/50"
          to={href}
        >
          {body}
        </Link>
      ) : (
        <div className="flex items-start gap-2 px-3 py-2">{body}</div>
      )}
    </li>
  );
};

// The signed-in user's Bookmarks and Highlights in a Book, grouped by File,
// each opening that File's reader at it. Audiobook Bookmarks made in the
// player list here too. It's the user's own, so the Share Link page never
// shows it.
const BookAnnotations = ({ book }: BookAnnotationsProps) => {
  const query = useBookAnnotations(book.id);

  if (query.error && !query.data) {
    return (
      <section className="mt-10">
        <QueryError
          fallback="Failed to load bookmarks and highlights"
          query={query}
        />
      </section>
    );
  }

  const groups = (query.data ?? []).flatMap((group) => {
    const file = book.files?.find((f) => f.id === group.file_id);
    if (!file || group.annotations.length === 0) return [];
    // Highlights whose passage can't be found come last, as in the reader.
    const annotations = [
      ...group.annotations.filter((a) => !isUnfound(a)),
      ...group.annotations.filter(isUnfound),
    ];
    return [{ file, annotations }];
  });
  if (groups.length === 0) return null;

  return (
    <section aria-labelledby="book-annotations-heading" className="mt-10">
      <h2
        className="mb-3 text-sm text-muted-foreground"
        id="book-annotations-heading"
      >
        Bookmarks and Highlights
      </h2>
      <div className="space-y-4">
        {groups.map(({ file, annotations }) => {
          const headingId = `book-annotations-file-${file.id}`;
          const hasReader = getReadingAction(file.file_type) !== null;
          return (
            <section aria-labelledby={headingId} key={file.id}>
              <h3
                className="mb-1 break-words text-sm font-medium"
                id={headingId}
              >
                {fileLabel(file)}
              </h3>
              <ul className="divide-y divide-border overflow-hidden rounded-md border border-border">
                {annotations.map((annotation) => (
                  <AnnotationRow
                    annotation={annotation}
                    // A passage the reader can't find has nowhere to open.
                    href={
                      hasReader && !isUnfound(annotation)
                        ? annotationUrl(book, file, annotation)
                        : null
                    }
                    key={annotation.id}
                  />
                ))}
              </ul>
            </section>
          );
        })}
      </div>
    </section>
  );
};

export default BookAnnotations;
