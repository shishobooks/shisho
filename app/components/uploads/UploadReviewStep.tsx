// The review step of an Upload (ADR 0040): the Books it adds, each with
// what its Files' Identify matches would change, which the user goes
// through in Identify before adding. The server searched for each File once
// and keeps what was found and what the user chose, so nothing here
// searches unless the user asks. Adding applies the matches not skipped,
// weak ones too, each right after its Book is added.
import { useIsMutating, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Loader2 } from "lucide-react";
import { useMemo } from "react";
import { toast } from "sonner";

import QueryError from "@/components/library/QueryError";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import {
  ADD_BOOKS,
  MATCH_CHANGES,
  uploadMatchesNow,
  useAddUploadBooks,
  useEndUploadReview,
  useSkipUploadMatches,
  useUploadMatches,
} from "@/hooks/queries/uploads";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { toastRequestError } from "@/libraries/api";
import type {
  UploadDestination,
  UploadMatchResponse,
  UploadResponse,
} from "@/types";
import { formatCount } from "@/utils/format";

import {
  isWeak,
  resultOf,
  reviewStatus,
  takenMatches,
  takesMatch,
} from "./uploadMatchReview";
import { describeAdding, filledFiles, matchFileName } from "./uploadReview";
import { ReviewRow } from "./UploadReviewRow";

/** The Books an Add adds: those in the review that can be added. */
const booksToAdd = (upload: UploadResponse) =>
  upload.books.filter((b) => b.status === "review" && !b.left_out && b.addable);

// ---------------------------------------------------------------------------
// The bar
// ---------------------------------------------------------------------------

/** The step's summary and actions, in the Upload's sticky bar. */
export const ReviewBar = ({ upload }: { upload: UploadResponse }) => {
  const queryClient = useQueryClient();
  const matchesQuery = useUploadMatches();
  const matches = matchesQuery.data;
  const back = useEndUploadReview();
  const add = useAddUploadBooks();
  const changing = useIsMutating({ mutationKey: MATCH_CHANGES }) > 0;
  const pageUrl = useFilePageUrl();
  const books = booksToAdd(upload);
  const searching = matches?.filter((m) => m.status === "searching").length;
  const allSkipped = upload.matches_skipped;
  // Files on Automatic are filled in whatever matches are skipped.
  const automatic = books.some((b) =>
    filledFiles(upload, b.id).some(
      (f) => (f.metadata ?? b.metadata) === "automatic",
    ),
  );
  const taken = matches?.filter((m) => takesMatch(m, allSkipped)) ?? [];
  // Weak ones not gone through yet, which the user is asked to review.
  const weak = taken.filter((m) => {
    const result = resultOf(m);
    return !m.reviewed && result && isWeak(result);
  }).length;

  const addBooks = async () => {
    try {
      // Worked out once the changes before it are made, from the matches
      // as they are then.
      await add.mutateAsync(async () => {
        const now = uploadMatchesNow(queryClient);
        if (!now) {
          throw new UnappliedMatch(
            "Back on the files, so nothing was added. Review them again to add them.",
          );
        }
        const out = await takenMatches(
          queryClient,
          now.matches,
          pageUrl,
          (m) => matchFileName(upload, m) ?? "A file",
          now.skipped,
        );
        if ("error" in out) throw new UnappliedMatch(out.error);
        return out.taken;
      });
    } catch (err) {
      if (err instanceof UnappliedMatch) toast.error(err.message);
      else toastRequestError(err, "Failed to add the books");
    }
  };

  return (
    <>
      <div className="flex min-h-9 min-w-0 grow basis-full flex-col justify-center text-sm sm:basis-auto">
        {matchesQuery.error && !matches ? (
          <QueryError
            fallback="Failed to load the matches"
            query={matchesQuery}
          />
        ) : !matches ? (
          <span className="flex items-center gap-2 font-medium">
            <Loader2 aria-hidden="true" className="size-4 animate-spin" />
            Loading the matches
          </span>
        ) : searching ? (
          <span className="flex items-center gap-2 font-medium">
            <Loader2 aria-hidden="true" className="size-4 animate-spin" />
            Searching for {formatCount(searching, "file")}
          </span>
        ) : (
          <>
            <span className="font-medium">
              {allSkipped
                ? automatic
                  ? "No matches to apply"
                  : "Keeping every file's metadata"
                : `${formatCount(taken.length, "match", "matches")} to apply`}
            </span>
            {!allSkipped && (
              <ReviewProgress matches={matches} upload={upload} weak={weak} />
            )}
          </>
        )}
      </div>
      <Button
        className="shrink-0"
        disabled={back.isPending || add.isPending}
        onClick={() =>
          back.mutate(undefined, {
            onError: (err) =>
              toastRequestError(err, "Failed to go back to the files"),
          })
        }
        variant="outline"
      >
        <ArrowLeft aria-hidden="true" />
        Back
      </Button>
      {!!matches && matches.length > 0 && (
        <SkipAllButton
          className="hidden shrink-0 sm:inline-flex"
          upload={upload}
          variant="outline"
        />
      )}
      <Button
        className="shrink-0 grow sm:grow-0"
        // Waits for the changes to the matches on their way, so what's
        // added is what the user chose.
        disabled={
          !matches ||
          !!searching ||
          changing ||
          back.isPending ||
          add.isPending ||
          !books.length
        }
        onClick={() => void addBooks()}
      >
        {add.isPending && (
          <Loader2 aria-hidden="true" className="animate-spin" />
        )}
        Add {describeAdding(upload, books)}
      </Button>
    </>
  );
};

/** A match that can't be applied, named by its file, which stops Add. */
class UnappliedMatch extends Error {}

/**
 * Skips every match, or takes them again: in the bar, and over the list on
 * a phone, where the bar has no room.
 */
const SkipAllButton = ({
  upload,
  className,
  size,
  variant,
}: {
  upload: UploadResponse;
  className?: string;
  size?: "sm";
  variant: "outline" | "link";
}) => {
  const skip = useSkipUploadMatches();
  const changing = useIsMutating({ mutationKey: MATCH_CHANGES }) > 0;
  const adding = useIsMutating({ mutationKey: ADD_BOOKS }) > 0;
  return (
    <Button
      className={className}
      disabled={changing || adding}
      onClick={() =>
        skip.mutate(!upload.matches_skipped, {
          onError: (err) =>
            toastRequestError(err, "Failed to change the matches"),
        })
      }
      size={size}
      variant={variant}
    >
      {upload.matches_skipped ? "Use the matches" : "Skip all"}
    </Button>
  );
};

// ---------------------------------------------------------------------------
// The list
// ---------------------------------------------------------------------------

/** The Books the Upload adds, with what their matches would change. */
export const ReviewList = ({
  upload,
  destinations,
}: {
  upload: UploadResponse;
  destinations: UploadDestination[];
}) => {
  const matchesQuery = useUploadMatches();
  const books = booksToAdd(upload);
  const byBook = useMemo(() => {
    const out = new Map<number, UploadMatchResponse[]>();
    for (const m of matchesQuery.data ?? []) {
      out.set(m.upload_book_id, [...(out.get(m.upload_book_id) ?? []), m]);
    }
    return out;
  }, [matchesQuery.data]);
  return (
    <section className="@container space-y-3" id="upload-books">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <h2 className="text-xl font-semibold">Review the metadata</h2>
        {!!matchesQuery.data?.length && (
          <SkipAllButton
            className="sm:hidden"
            size="sm"
            upload={upload}
            variant="link"
          />
        )}
      </div>
      <p className="text-sm text-muted-foreground">
        Each file's best match is applied when its book is added. A book's files
        share its title, authors, and series, which the file marked "Sets the
        book's details" fills in. Review a book to check or change what's
        applied.
      </p>
      <div className="space-y-3">
        {books.map((book) => (
          <ReviewRow
            book={book}
            destinations={destinations}
            key={book.id}
            loading={!matchesQuery.data}
            matches={byBook.get(book.id) ?? []}
            upload={upload}
          />
        ))}
      </div>
    </section>
  );
};

/**
 * How many Books with matches to apply the user has gone through, and the
 * weak matches not gone through yet, which Add still applies.
 */
const ReviewProgress = ({
  upload,
  matches,
  weak,
}: {
  upload: UploadResponse;
  matches: UploadMatchResponse[];
  weak: number;
}) => {
  const statuses = booksToAdd(upload).map(
    (b) =>
      reviewStatus(
        matches.filter((m) => m.upload_book_id === b.id),
        upload.matches_skipped,
      ).status,
  );
  const total = statuses.filter((s) => s !== "none").length;
  const done = statuses.filter((s) => s === "reviewed").length;
  if (total === 0) return null;
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
      <Progress
        aria-label="Books reviewed"
        className="h-1.5 w-32 shrink-0"
        value={(100 * done) / total}
      />
      <span className="text-xs text-muted-foreground tabular-nums">
        {done.toLocaleString()} of {formatCount(total, "book")} reviewed
      </span>
      {weak > 0 && (
        <span className="text-xs text-amber-700 dark:text-amber-400">
          {formatCount(weak, "weak match", "weak matches")} to review
        </span>
      )}
    </span>
  );
};
