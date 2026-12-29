// The review step of an Upload (ADR 0040): the Books it adds, each with
// what its Files' Identify matches would change, which the user goes
// through in Identify before adding. The server searched for each File once
// and keeps what was found and what the user chose, so nothing here
// searches unless the user asks. Adding applies the matches not skipped,
// weak ones too, each right after its Book is added.
import { useIsMutating, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  ArrowLeft,
  Check,
  Loader2,
  MoreHorizontal,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";

import type { IdentifyDraft } from "@/components/library/identify-review";
import {
  bestMatch,
  pluginFailureReason,
} from "@/components/library/identify-utils";
import { IdentifyReviewForm } from "@/components/library/IdentifyReviewForm";
import {
  ConfidenceBadge,
  IdentifySearchFields,
  IdentifySearchResults,
} from "@/components/library/IdentifySearch";
import QueryError from "@/components/library/QueryError";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { FormDialog } from "@/components/ui/form-dialog";
import {
  usePluginIdentifierTypes,
  usePluginOrder,
  type PluginSearchResult,
} from "@/hooks/queries/plugins";
import {
  ADD_BOOKS,
  MATCH_CHANGES,
  uploadMatchesNow,
  useAddUploadBooks,
  useEndUploadReview,
  useSaveUploadMatch,
  useSetUploadFileRole,
  useSkipUploadMatches,
  useUploadBookPreview,
  useUploadMatches,
  useUploadMatchResults,
} from "@/hooks/queries/uploads";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import {
  PluginHookMetadataEnricher,
  type Book,
  type MatchSearch,
  type PluginSearchResponse,
  type UploadBookResponse,
  type UploadDestination,
  type UploadFileResponse,
  type UploadMatchResponse,
  type UploadResponse,
} from "@/types";
import { fileTypeLabel, formatCount } from "@/utils/format";

import {
  isWeak,
  matchPayload,
  resultOf,
  sameResult,
  skips,
  summarizeChanges,
  takenMatches,
  takesMatch,
  type MatchChange,
} from "./uploadMatchReview";
import {
  addedType,
  describeAdding,
  includedFiles,
  libraryBook,
  libraryBookId,
} from "./uploadReview";

/** The Books an Add adds: those in the review that can be added. */
const booksToAdd = (upload: UploadResponse) =>
  upload.books.filter((b) => b.status === "review" && !b.left_out && b.addable);

const fileOf = (upload: UploadResponse, match: UploadMatchResponse) =>
  upload.files.find((f) => f.id === match.upload_file_id);

/**
 * The label of each File of a Book in the list: its format, numbered in
 * the order the files were chosen when the Book has two of one format.
 */
const fileLabels = (upload: UploadResponse, matches: UploadMatchResponse[]) => {
  const files = matches
    .map((m) => fileOf(upload, m))
    .filter((f): f is UploadFileResponse => !!f)
    .sort((a, b) => a.position - b.position);
  const labels = new Map<number, string>();
  for (const f of files) {
    const type = fileTypeLabel(addedType(f) ?? "");
    const same = files.filter((o) => addedType(o) === addedType(f));
    labels.set(f.id, same.length > 1 ? `${type} ${same.indexOf(f) + 1}` : type);
  }
  return labels;
};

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
          (m) => fileOf(upload, m)?.name ?? "A file",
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
                ? "Every file keeps its own metadata"
                : `${formatCount(taken.length, "match", "matches")} to apply`}
            </span>
            {!allSkipped && (
              <span className="text-xs text-muted-foreground">
                {weak > 0
                  ? `Including ${formatCount(weak, "weak match", "weak matches")}. Review ${weak === 1 ? "it" : "them"} before adding.`
                  : "Applied as each book is added"}
              </span>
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
      <div className="divide-y rounded-md border bg-card">
        <div className="hidden grid-cols-[minmax(0,14rem)_minmax(0,1fr)_minmax(0,17rem)_7rem] gap-x-4 px-4 py-2 text-xs font-medium text-muted-foreground @min-[48rem]:grid">
          <span>Book</span>
          <span>Changes</span>
          <span>Files</span>
          <span className="sr-only">Actions</span>
        </div>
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

/** What a Book's matches change, worked out as Add would. */
const useChanges = (
  book: Book | undefined,
  matches: UploadMatchResponse[],
  allSkipped: boolean,
) => {
  const pageUrl = useFilePageUrl();
  const [changes, setChanges] = useState<
    { shown: MatchChange[]; more: number; error?: string } | undefined
  >();
  useEffect(() => {
    if (!book) return;
    let cancelled = false;
    void (async () => {
      const payloads = [];
      let error: string | undefined;
      for (const match of matches.filter((m) => takesMatch(m, allSkipped))) {
        const out = await matchPayload(book, match, pageUrl);
        if (!out) continue;
        if ("error" in out) {
          error = out.error;
          continue;
        }
        payloads.push({ match, payload: out.payload });
      }
      const summary = summarizeChanges(book, payloads, (match, payload) => {
        const fields = payload.fields as {
          cover_url?: string;
          cover_page?: number;
        };
        const file = book.files?.find((f) => f.id === match.preview_file_id);
        return (
          fields.cover_url ??
          (file && fields.cover_page != null
            ? pageUrl(file, fields.cover_page)
            : "")
        );
      });
      if (!cancelled) setChanges({ ...summary, error });
    })();
    return () => {
      cancelled = true;
    };
  }, [book, matches, pageUrl, allSkipped]);
  return changes;
};

const ChangeLine = ({ change }: { change: MatchChange }) => (
  <div className="flex min-w-0 items-baseline gap-1.5 text-xs">
    <span className="shrink-0 text-muted-foreground">{change.label}</span>
    {change.key === "cover" ? (
      change.to ? (
        <img
          alt="Proposed cover"
          className="h-8 w-auto rounded-sm border object-cover"
          src={change.to}
        />
      ) : (
        <span className="font-medium">New cover</span>
      )
    ) : (
      <span className="min-w-0">
        {"from" in change && change.from && (
          <span className="text-muted-foreground line-through decoration-muted-foreground/60">
            {change.from}
          </span>
        )}
        {"from" in change && change.from ? " → " : "+ "}
        <span className="font-medium text-primary">{change.to || "None"}</span>
      </span>
    )}
  </div>
);

const ReviewRow = ({
  upload,
  book,
  matches,
  destinations,
  loading,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  matches: UploadMatchResponse[];
  destinations: UploadDestination[];
  loading: boolean;
}) => {
  const [opening, setOpening] = useState<number | null>(null);
  // What Add is working out the matches from stays as it is.
  const adding = useIsMutating({ mutationKey: ADD_BOOKS }) > 0;
  const preview = useUploadBookPreview(book.id, {
    enabled: matches.length > 0,
  });
  const allSkipped = upload.matches_skipped;
  const changes = useChanges(preview.data, matches, allSkipped);
  const labels = useMemo(() => fileLabels(upload, matches), [upload, matches]);
  const target = libraryBook(upload, libraryBookId(book));
  const library = destinations.find(
    (d) => d.library_id === (target?.library_id ?? book.library_id),
  );
  const title = target?.title ?? book.title;
  const authors = target?.authors ?? book.authors;
  const searching = matches.some((m) => m.status === "searching");
  const withResults = matches.filter((m) => !!resultOf(m));
  // Where Review starts: the first match not gone through, the one that sets
  // the Book's details first, else the first.
  const next =
    withResults.find((m) => !m.reviewed && !skips(m, allSkipped)) ??
    withResults[0] ??
    matches[0];
  // Marked until the user goes through it.
  const weak = matches.some((m) => {
    const r = resultOf(m);
    return !m.reviewed && !skips(m, allSkipped) && r && isWeak(r);
  });
  // A library without metadata plugins fills in nothing.
  const automatic =
    !!library?.identifies &&
    includedFiles(upload, book.id).some(
      (f) => !f.supplement && (f.metadata ?? book.metadata) === "automatic",
    );

  let changesCell;
  if (loading || (matches.length > 0 && (searching || !changes))) {
    changesCell = (
      <span className="flex items-center gap-2 text-xs text-muted-foreground">
        <Loader2 aria-hidden="true" className="size-3.5 animate-spin" />
        {searching ? "Searching…" : "Working out the changes…"}
      </span>
    );
  } else if (matches.length === 0) {
    changesCell = (
      <span className="text-xs text-muted-foreground">
        {automatic
          ? "Filled in automatically when added"
          : "Keeps its own metadata"}
      </span>
    );
  } else if (matches.every((m) => skips(m, allSkipped))) {
    changesCell = (
      <span className="text-xs text-muted-foreground">
        Keeps its own metadata
      </span>
    );
  } else if (!withResults.length) {
    const failed = matches.some(
      (m) => m.status === "failed" || !!m.results?.errors?.length,
    );
    changesCell = (
      <span className="text-xs text-muted-foreground">
        {failed
          ? "The search failed. Try again."
          : "Nothing found. Try another search."}
      </span>
    );
  } else if (changes && changes.shown.length + changes.more === 0) {
    changesCell = (
      // Still applied, which marks its Files identified, so not "nothing".
      <span className="text-xs text-muted-foreground">
        Matches what it already has
      </span>
    );
  } else if (changes) {
    changesCell = (
      <div className="min-w-0 space-y-0.5">
        {changes.shown.map((c) => (
          <ChangeLine change={c} key={c.key} />
        ))}
        {changes.more > 0 && (
          <p className="text-xs text-muted-foreground">
            {changes.shown.length > 0
              ? `and ${formatCount(changes.more, "more change")}`
              : formatCount(changes.more, "change")}
          </p>
        )}
        {changes.error && (
          <p className="text-xs text-amber-700 dark:text-amber-400">
            {changes.error}
          </p>
        )}
      </div>
    );
  }

  return (
    <div
      className={cn(
        // Every row has the border, so marking one weak never moves it.
        "grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-2 border-l-2 border-l-transparent px-3 py-3 md:px-4 @min-[48rem]:grid-cols-[minmax(0,14rem)_minmax(0,1fr)_minmax(0,17rem)_7rem] @min-[48rem]:items-center",
        weak && "border-l-amber-500",
      )}
      id={`upload-book-${book.id}`}
    >
      <div className="min-w-0">
        <p className="font-medium wrap-anywhere">{title}</p>
        {authors.length > 0 && (
          <p className="truncate text-xs text-muted-foreground">
            {authors.join(", ")}
          </p>
        )}
        {library && (
          <p className="truncate text-xs text-muted-foreground">
            {target
              ? `Joins the book in ${library.library_name}`
              : library.library_name}
          </p>
        )}
        {/* As the files step says. */}
        {book.target_lost && (
          <p className="text-xs text-amber-700 dark:text-amber-400">
            You can no longer add to the book you chose, so these files will
            make a new book.
          </p>
        )}
      </div>
      <div className="col-span-2 row-start-2 min-w-0 @min-[48rem]:col-span-1 @min-[48rem]:row-start-auto">
        {changesCell}
        {preview.error && !preview.data && (
          <QueryError fallback="Failed to load the book" query={preview} />
        )}
      </div>
      <div className="col-span-2 row-start-3 min-w-0 space-y-1 @min-[48rem]:col-span-1 @min-[48rem]:row-start-auto">
        {matches.map((m) => (
          <MatchLine
            key={m.upload_file_id}
            label={labels.get(m.upload_file_id) ?? ""}
            match={m}
            upload={upload}
          />
        ))}
      </div>
      <div className="col-start-2 row-start-1 flex items-start justify-end gap-1 @min-[48rem]:col-start-auto @min-[48rem]:row-start-auto @min-[48rem]:items-center">
        {next && (
          <Button
            aria-label={`${withResults.length > 0 ? "Review" : "Search for"} ${title}`}
            disabled={searching || !preview.data || adding}
            onClick={() => setOpening(next.upload_file_id)}
            size="sm"
            variant="outline"
          >
            {withResults.length > 0 ? "Review" : "Search"}
          </Button>
        )}
        {matches.length > 0 && (
          <RowMenu
            book={book}
            labels={labels}
            matches={matches}
            upload={upload}
          />
        )}
      </div>
      {preview.data && opening !== null && (
        <UploadIdentifyDialog
          book={preview.data}
          labels={labels}
          matches={matches}
          onOpenChange={(open) => !open && setOpening(null)}
          start={opening}
        />
      )}
    </div>
  );
};

/** A File of a row: its format, and what its match is. */
const MatchLine = ({
  upload,
  match,
  label,
}: {
  upload: UploadResponse;
  match: UploadMatchResponse;
  label: string;
}) => {
  const result = resultOf(match);
  const file = fileOf(upload, match);
  const skipped = skips(match, upload.matches_skipped);
  const failure = match.results?.errors?.[0];
  let status;
  if (match.status === "searching") {
    status = <span className="text-muted-foreground">Searching…</span>;
  } else if (match.status === "failed") {
    status = (
      <span className="flex items-center gap-1 text-amber-700 dark:text-amber-400">
        <AlertTriangle aria-hidden="true" className="size-3.5" />
        Search failed
      </span>
    );
  } else if (skipped) {
    // The row says what the File keeps.
    status = <span className="text-muted-foreground">Skipped</span>;
  } else if (!result && failure) {
    // Found nothing because a plugin failed: not the same as no match.
    status = (
      <span
        className="flex items-center gap-1 text-amber-700 dark:text-amber-400"
        title={`${failure.plugin_name}: ${pluginFailureReason(failure.message)}`}
      >
        <AlertTriangle aria-hidden="true" className="size-3.5" />
        {failure.plugin_name} failed
      </span>
    );
  } else if (!result) {
    status = <span className="text-muted-foreground">No match</span>;
  } else {
    status = (
      <span className="flex min-w-0 items-center gap-1.5">
        <ConfidenceBadge className="shrink-0" result={result} />
        {isWeak(result) && (
          <span className="shrink-0 font-medium text-amber-700 dark:text-amber-400">
            Weak
          </span>
        )}
        <span className="truncate text-muted-foreground">
          {result.plugin_name}
        </span>
        {match.reviewed && (
          <Check
            aria-label="Reviewed"
            className="size-3.5 shrink-0 text-green-700 dark:text-green-400"
            role="img"
          />
        )}
      </span>
    );
  }
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-xs">
      <Badge
        className="min-w-12 shrink-0 font-mono text-[10px]"
        title={file?.name}
        variant="outline"
      >
        {label}
      </Badge>
      {status}
      {match.sets_book && !skipped && (
        <span className="basis-full pl-0.5 text-[11px] text-muted-foreground">
          Sets the book's details
        </span>
      )}
    </div>
  );
};

/**
 * What the user can do to a row's Files without opening Identify: one entry
 * for each match, a File or a whole audiobook, named as the row names it.
 */
const RowMenu = ({
  upload,
  book,
  matches,
  labels,
}: {
  upload: UploadResponse;
  book: UploadBookResponse;
  matches: UploadMatchResponse[];
  labels: Map<number, string>;
}) => {
  const save = useSaveUploadMatch();
  const adding = useIsMutating({ mutationKey: ADD_BOOKS }) > 0;
  const setRole = useSetUploadFileRole();
  // A Book keeps at least one main file or audiobook.
  const main = includedFiles(upload, book.id).filter((f) => !f.supplement);
  const units = new Set(
    main.map((f) =>
      f.upload_audiobook_id === null
        ? `file-${f.id}`
        : `audiobook-${f.upload_audiobook_id}`,
    ),
  );
  const named = (m: UploadMatchResponse) =>
    `the ${labels.get(m.upload_file_id) ?? "file"}`;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          aria-label={`More for ${book.title}`}
          disabled={adding}
          size="icon-sm"
          variant="ghost"
        >
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {!upload.matches_skipped &&
          matches.map((m) => (
            <DropdownMenuItem
              key={`skip-${m.upload_file_id}`}
              onSelect={() =>
                save.mutate(
                  {
                    fileId: m.upload_file_id,
                    picked: m.picked,
                    draft: m.draft,
                    reviewed: m.reviewed,
                    skipped: !m.skipped,
                  },
                  {
                    onError: (err) =>
                      toastRequestError(err, "Failed to change the match"),
                  },
                )
              }
            >
              {m.skipped
                ? `Use the match for ${named(m)}`
                : `Keep ${named(m)}'s own metadata`}
            </DropdownMenuItem>
          ))}
        {units.size > 1 &&
          matches.map((m) => {
            const file = fileOf(upload, m);
            if (!file || file.upload_audiobook_id !== null) return null;
            if (!main.some((f) => f.id === file.id && f.can_be_main)) {
              return null;
            }
            return (
              <DropdownMenuItem
                key={`role-${file.id}`}
                onSelect={() =>
                  setRole.mutate(
                    { fileId: file.id, supplement: true },
                    {
                      onError: (err) =>
                        toastRequestError(
                          err,
                          "Failed to change what the file is",
                        ),
                    },
                  )
                }
              >
                Make {named(m)} a supplement
              </DropdownMenuItem>
            );
          })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
};

// ---------------------------------------------------------------------------
// Identify, for a Book not added yet
// ---------------------------------------------------------------------------

/**
 * Identify for a Book the Upload hasn't added: the Book is its preview,
 * the search and its results are the server's, and Apply keeps the choice
 * for when the Book is added, then moves on to the Book's next File.
 */
const UploadIdentifyDialog = ({
  book,
  matches,
  labels,
  start,
  onOpenChange,
}: {
  book: Book;
  matches: UploadMatchResponse[];
  labels: Map<number, string>;
  start: number;
  onOpenChange: (open: boolean) => void;
}) => {
  const [fileId, setFileId] = useState(start);
  const match = matches.find((m) => m.upload_file_id === fileId);
  const [step, setStep] = useState<"search" | "review">(() =>
    match && resultOf(match) ? "review" : "search",
  );
  const [result, setResult] = useState<PluginSearchResult | undefined>(() =>
    match ? resultOf(match) : undefined,
  );
  // The search the result came from, when the user searched again: kept
  // with the result once it's applied, and never before.
  const [from, setFrom] = useState<SearchedAgain>();
  const [hasChanges, setHasChanges] = useState(false);
  const save = useSaveUploadMatch();

  if (!match) return null;
  const position = matches.indexOf(match);
  const label = labels.get(match.upload_file_id) ?? "";
  const subtitle = [
    label,
    match.sets_book ? "Sets the book's details" : "This file's details",
    matches.length > 1 && `${position + 1} of ${matches.length}`,
  ]
    .filter(Boolean)
    .join(" · ");

  const open = (m: UploadMatchResponse) => {
    setFileId(m.upload_file_id);
    const r = resultOf(m);
    setResult(r);
    setFrom(undefined);
    setStep(r ? "review" : "search");
    setHasChanges(false);
  };

  // The form reports a failure and stays open.
  const keep = (draft: IdentifyDraft) =>
    save
      .mutateAsync({
        fileId: match.upload_file_id,
        picked: result ?? null,
        draft: draft as unknown,
        reviewed: true,
        skipped: false,
        search: from?.search,
        results: from?.results,
      })
      .then(() => undefined);

  // The next File of the Book not gone through, after this one.
  const after = [
    ...matches.slice(position + 1),
    ...matches.slice(0, position),
  ].find((m) => !m.reviewed && !m.skipped && !!resultOf(m));

  return (
    <FormDialog
      hasChanges={step === "review" && hasChanges}
      onOpenChange={onOpenChange}
      open
    >
      <DialogContent className="max-w-3xl overflow-x-hidden [&>*]:min-w-0">
        {step === "search" ? (
          <UploadIdentifySearch
            book={book}
            label={subtitle}
            labels={labels}
            match={match}
            matches={matches}
            onClose={() => onOpenChange(false)}
            onFile={open}
            onSelect={(r, searched) => {
              setResult(r);
              setFrom(searched);
              setStep("review");
            }}
            selected={result}
          />
        ) : (
          result && (
            <IdentifyReviewForm
              book={book}
              bookFieldsOff={!match.sets_book}
              draft={
                match.picked && sameResult(match.picked, result)
                  ? ((match.draft ?? undefined) as IdentifyDraft | undefined)
                  : undefined
              }
              fileCaption={subtitle}
              fileId={match.preview_file_id}
              key={`${match.upload_file_id}-${result.plugin_id}-${result.title}`}
              onApplied={() => {
                setHasChanges(false);
                if (after) open(after);
                else onOpenChange(false);
              }}
              onApply={keep}
              onBack={() => {
                setHasChanges(false);
                setStep("search");
              }}
              onClose={() => onOpenChange(false)}
              onHasChangesChange={setHasChanges}
              result={result}
            />
          )
        )}
      </DialogContent>
    </FormDialog>
  );
};

/** A search the user ran again, and what it found. */
type SearchedAgain = { search: MatchSearch; results: PluginSearchResponse };

/** Identify's search step for a File of a Book not added yet. */
const UploadIdentifySearch = ({
  book,
  match,
  matches,
  labels,
  label,
  selected,
  onSelect,
  onFile,
  onClose,
}: {
  book: Book;
  match: UploadMatchResponse;
  matches: UploadMatchResponse[];
  labels: Map<number, string>;
  label: string;
  selected: PluginSearchResult | undefined;
  onSelect: (result: PluginSearchResult, searched?: SearchedAgain) => void;
  onFile: (match: UploadMatchResponse) => void;
  onClose: () => void;
}) => {
  const [query, setQuery] = useState(match.search.query);
  const [author, setAuthor] = useState(match.search.author ?? "");
  const [identifiers, setIdentifiers] = useState(
    match.search.identifiers ?? [],
  );
  const [submitted, setSubmitted] = useState<MatchSearch | null>(null);
  const [run, setRun] = useState(0);
  const results = useUploadMatchResults(match, submitted, run);
  const { data: pluginIdentifierTypes } = usePluginIdentifierTypes();
  const { data: enricherPlugins } = usePluginOrder(PluginHookMetadataEnricher);
  const inputRef = useRef<HTMLInputElement>(null);
  const file = book.files?.find((f) => f.id === match.preview_file_id);
  const search = () => {
    if (!query.trim()) return;
    setSubmitted({
      query: query.trim(),
      author: author.trim() || undefined,
      identifiers: identifiers.length > 0 ? identifiers : undefined,
    });
    setRun((r) => r + 1);
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>Identify {book.title}</DialogTitle>
        <DialogDescription>
          {label}. What you apply is kept, and applied once the book is added.
        </DialogDescription>
      </DialogHeader>
      <DialogBody className="space-y-6">
        {matches.length > 1 && (
          <div
            aria-label="Files"
            className="flex flex-wrap gap-1.5"
            role="group"
          >
            {matches.map((m) => (
              <Button
                aria-pressed={m.upload_file_id === match.upload_file_id}
                key={m.upload_file_id}
                onClick={() => onFile(m)}
                size="sm"
                variant={
                  m.upload_file_id === match.upload_file_id
                    ? "default"
                    : "outline"
                }
              >
                {labels.get(m.upload_file_id)}
                {m.reviewed && <Check aria-hidden="true" />}
              </Button>
            ))}
          </div>
        )}
        <IdentifySearchFields
          author={author}
          identifiers={identifiers}
          inputRef={inputRef}
          isSearching={results.isFetching}
          onAuthorChange={setAuthor}
          onIdentifiersChange={setIdentifiers}
          onQueryChange={setQuery}
          onSearch={search}
          pluginIdentifierTypes={pluginIdentifierTypes}
          query={query}
        />
        {match.status === "searching" && run === 0 ? (
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <Loader2 aria-hidden="true" className="size-4 animate-spin" />
            Searching…
          </p>
        ) : (
          <IdentifySearchResults
            enricherPlugins={enricherPlugins}
            onSelect={(r) =>
              onSelect(
                r,
                run > 0 &&
                  submitted &&
                  results.data &&
                  !results.isPlaceholderData
                  ? { search: submitted, results: results.data }
                  : undefined,
              )
            }
            pluginIdentifierTypes={pluginIdentifierTypes}
            sameFile
            searchQuery={results}
            selectedFile={file}
            selectedResult={
              selected ?? bestMatch(results.data?.results ?? []) ?? null
            }
            submittedParams={{
              query: submitted?.query ?? match.search.query,
              bookId: book.id,
              fileId: match.preview_file_id,
              author: submitted ? submitted.author : match.search.author,
              identifiers: submitted
                ? submitted.identifiers
                : match.search.identifiers,
            }}
          />
        )}
      </DialogBody>
      <DialogFooter>
        <Button onClick={onClose} size="sm" variant="outline">
          Close
        </Button>
      </DialogFooter>
    </>
  );
};
