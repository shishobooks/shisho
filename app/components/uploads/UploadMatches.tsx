// An Upload's Files waiting to be identified: each with the best match
// Identify found for it, which the user can check, change, accept, skip,
// or edit by hand, and accept or skip all at once.
import { useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  Check,
  ChevronDown,
  Loader2,
  Search,
} from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { toast } from "sonner";

import { BookEditDialog } from "@/components/library/BookEditDialog";
import { FileEditDialog } from "@/components/library/FileEditDialog";
import { reviewPayload } from "@/components/library/identify-review";
import {
  bestMatch,
  initialIdentifySearch,
  pluginFailureReason,
} from "@/components/library/identify-utils";
import { IdentifyReviewForm } from "@/components/library/IdentifyReviewForm";
import {
  ConfidenceBadge,
  IdentifySearchFields,
  IdentifySearchResults,
} from "@/components/library/IdentifySearch";
import QueryError from "@/components/library/QueryError";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { TypeBadge } from "@/components/uploads/TypeBadge";
import { useBook } from "@/hooks/queries/books";
import {
  usePluginApply,
  usePluginIdentifierTypes,
  usePluginOrder,
  usePluginSearch,
  type PluginSearchParams,
  type PluginSearchResult,
} from "@/hooks/queries/plugins";
import { PluginSearchQueryKey } from "@/hooks/queries/pluginSearch";
import {
  useSettleUploadMatch,
  useSkipUploadMatches,
} from "@/hooks/queries/uploads";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { requestErrorMessage, toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import {
  PluginHookMetadataEnricher,
  type Book,
  type File,
  type SettlePayload,
  type UploadMetadataResponse,
  type UploadResponse,
} from "@/types";
import {
  fileLabel,
  formatCount,
  formatIdentifierType,
  formatList,
} from "@/utils/format";
import { pageThumbnailSize } from "@/utils/pageUrl";
import { pathTails } from "@/utils/pathTails";

import { uploadMatches, useUploadMatches, type MatchEntry } from "./matchStore";

// Matches are applied a few Books at a time, each Book's Files in turn, so
// two Files never change one Book at once.
const BOOKS_AT_ONCE = 3;

/** The match a File's row uses: the one picked, else the best found. */
const matchOf = (entry: MatchEntry | undefined) =>
  entry?.picked ??
  (entry?.response ? bestMatch(entry.response.results) : undefined);

/** What a search was for, as the row says it. */
const searchedFor = (params: PluginSearchParams) => {
  const ids = (params.identifiers ?? []).map(
    (id) => `${formatIdentifierType(id.type)} ${id.value}`,
  );
  return (
    `“${params.query}”` +
    (params.author ? ` by ${params.author}` : "") +
    (ids.length > 0 ? `, with ${formatList(ids)}` : "")
  );
};

/** Edits the Book or the File by hand, settling the File once saved. */
const EditByHand = ({
  book,
  file,
  onEdited,
  describedBy,
}: {
  book: Book;
  file: File | undefined;
  onEdited: () => void;
  /** The row's heading, which says which File it's for. */
  describedBy: string;
}) => {
  const [editing, setEditing] = useState<"book" | "file" | null>(null);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button aria-describedby={describedBy} size="sm" variant="ghost">
            Edit by hand
            <ChevronDown aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          onCloseAutoFocus={(e) => e.preventDefault()}
        >
          <DropdownMenuItem onSelect={() => setEditing("book")}>
            Edit the book
          </DropdownMenuItem>
          {file && (
            <DropdownMenuItem onSelect={() => setEditing("file")}>
              Edit the file
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {editing === "book" && (
        <BookEditDialog
          book={book}
          onOpenChange={(o) => !o && setEditing(null)}
          onSaved={onEdited}
          open
        />
      )}
      {editing === "file" && file && (
        <FileEditDialog
          book={book}
          file={file}
          onOpenChange={(o) => !o && setEditing(null)}
          onSaved={onEdited}
          open
        />
      )}
    </>
  );
};

/** Another search for a File's match, and its results to pick from. */
const MatchSearch = ({
  uploadId,
  match,
  entry,
  file,
  onPick,
}: {
  uploadId: number;
  match: UploadMetadataResponse;
  entry: MatchEntry;
  file: File | undefined;
  onPick: (result: PluginSearchResult) => void;
}) => {
  const queryClient = useQueryClient();
  // The search the row made shows first, as if just run.
  const [submitted, setSubmitted] = useState<PluginSearchParams>(() => {
    if (entry.response) {
      queryClient.setQueryData(
        [PluginSearchQueryKey, entry.params, 0],
        entry.response,
      );
    }
    return entry.params;
  });
  const [run, setRun] = useState(0);
  const [query, setQuery] = useState(entry.params.query);
  const [author, setAuthor] = useState(entry.params.author ?? "");
  const [identifiers, setIdentifiers] = useState(
    entry.params.identifiers ?? [],
  );
  const searchQuery = usePluginSearch(submitted, run);
  const { data: pluginIdentifierTypes } = usePluginIdentifierTypes();
  const { data: enricherPlugins } = usePluginOrder(PluginHookMetadataEnricher);
  // A new search's results are the row's from then on.
  useEffect(() => {
    if (searchQuery.data && !searchQuery.isPlaceholderData) {
      uploadMatches.searched(
        uploadId,
        match.file_id,
        submitted,
        searchQuery.data,
      );
    }
  }, [
    uploadId,
    match.file_id,
    submitted,
    searchQuery.data,
    searchQuery.isPlaceholderData,
  ]);
  const search = () => {
    if (!query.trim()) return;
    setSubmitted({
      query: query.trim(),
      bookId: entry.params.bookId,
      fileId: entry.params.fileId,
      author: author.trim() || undefined,
      identifiers: identifiers.length > 0 ? identifiers : undefined,
    });
    setRun((r) => r + 1);
  };
  return (
    <div className="space-y-4 p-3 md:p-4">
      <IdentifySearchFields
        author={author}
        identifiers={identifiers}
        isSearching={searchQuery.isFetching || searchQuery.isPaused}
        onAuthorChange={setAuthor}
        onIdentifiersChange={setIdentifiers}
        onQueryChange={setQuery}
        onSearch={search}
        pluginIdentifierTypes={pluginIdentifierTypes}
        query={query}
      />
      <IdentifySearchResults
        enricherPlugins={enricherPlugins}
        onSelect={onPick}
        pluginIdentifierTypes={pluginIdentifierTypes}
        sameFile
        searchQuery={searchQuery}
        selectedFile={file}
        selectedResult={matchOf(entry) ?? null}
        submittedParams={submitted}
      />
    </div>
  );
};

const MatchRow = ({
  upload,
  match,
  entry,
  open,
  onOpenChange,
  register,
}: {
  upload: UploadResponse;
  match: UploadMetadataResponse;
  entry: MatchEntry | undefined;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Hands the list this row's Accept, for Accept all. */
  register: (fileId: number, accept: (() => Promise<void>) | null) => void;
}) => {
  const bookQuery = useBook(String(match.book_id));
  const book = bookQuery.data;
  const file = book?.files?.find((f) => f.id === match.file_id);
  const settle = useSettleUploadMatch();
  const apply = usePluginApply();
  const filePageUrl = useFilePageUrl();
  const [step, setStep] = useState<"review" | "search">("review");
  const headingId = useId();
  const result = matchOf(entry);
  const searching = !entry?.response && !entry?.searchError;

  // Searched for once its Book has loaded with this File, and not again
  // while the user moves around Shisho. A Book cached from before the Upload
  // added the File would be searched for with another File's details.
  useEffect(() => {
    if (!book || !file) return;
    const { params } = initialIdentifySearch(book, file, true);
    if (params) uploadMatches.search(upload.id, match.file_id, params);
  }, [book, file, upload.id, match.file_id]);

  const settleAs = (outcome: SettlePayload["outcome"]) =>
    settle.mutateAsync({ fileId: match.file_id, outcome });

  const recordAccepted = async () => {
    try {
      await settleAs("accepted");
      uploadMatches.applying(upload.id, match.file_id, false);
    } catch (err) {
      uploadMatches.applying(
        upload.id,
        match.file_id,
        false,
        requestErrorMessage(
          err,
          "The match was applied, but couldn't be marked as accepted",
        ),
      );
    }
  };

  const accept = async () => {
    const current = uploadMatches.get(upload.id, match.file_id);
    const picked = matchOf(current);
    if (!book || !picked || current?.applying) return;
    uploadMatches.applying(upload.id, match.file_id, true);
    // Applied already: only recorded, so it isn't applied twice.
    if (current?.applied) {
      await recordAccepted();
      return;
    }
    const planned = await reviewPayload({
      book,
      fileId: match.file_id,
      result: picked,
      draft: current?.draft,
      bookFieldsOff: !match.sets_book,
      pageUrl: (f, page) => filePageUrl(f, page, pageThumbnailSize(144)),
    });
    if ("error" in planned) {
      uploadMatches.applying(upload.id, match.file_id, false, planned.error);
      return;
    }
    try {
      const applied = await apply.mutateAsync(planned.payload);
      for (const warning of applied.warnings) toast.warning(warning);
    } catch (err) {
      uploadMatches.applying(
        upload.id,
        match.file_id,
        false,
        requestErrorMessage(err, "Failed to apply the match"),
      );
      return;
    }
    uploadMatches.applied(upload.id, match.file_id);
    await recordAccepted();
  };
  const acceptRef = useRef(accept);
  useEffect(() => {
    acceptRef.current = accept;
  });
  useEffect(() => {
    register(match.file_id, () => acceptRef.current());
    return () => register(match.file_id, null);
  }, [register, match.file_id]);

  const skip = (
    <Button
      aria-describedby={headingId}
      disabled={entry?.applying || settle.isPending}
      onClick={() =>
        settleAs("skipped").catch((err) =>
          toastRequestError(err, "Failed to skip the file"),
        )
      }
      size="sm"
      variant="ghost"
    >
      Skip
    </Button>
  );
  const edit = book && (
    <EditByHand
      book={book}
      describedBy={headingId}
      file={file}
      onEdited={() =>
        void settleAs("edited").catch((err) =>
          toastRequestError(err, "Failed to settle the file"),
        )
      }
    />
  );
  if (bookQuery.error && !book) {
    return (
      <li className="p-3 text-sm md:px-4">
        <QueryError fallback="Failed to load the book" query={bookQuery} />
      </li>
    );
  }
  // Named as its Book, and the File too where the Book has several, with
  // where it is when others of its type are named alike, as an audiobook
  // split in two. The type badge already tells an EPUB from its MP3.
  const mains = (book?.files ?? []).filter((f) => f.file_role === "main");
  const several = mains.length > 1;
  const alike = file
    ? mains.filter(
        (f) =>
          f.file_type === file.file_type && fileLabel(f) === fileLabel(file),
      )
    : [];
  const where =
    file && alike.length > 1
      ? pathTails(alike.map((f) => f.filepath)).get(file.filepath)
      : undefined;
  // Three buttons share a line on a phone; four make two rows of two.
  const actions = [
    entry?.searchError,
    !searching,
    result && !open,
    book,
    true,
  ].filter(Boolean).length;
  const failures = entry?.response?.errors ?? [];

  return (
    <li className="scroll-mt-44 text-sm wrap-anywhere">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 p-3 md:px-4">
        <div className="min-w-0 flex-1">
          <div id={headingId}>
            <h3 className="flex flex-wrap items-center gap-x-2 gap-y-1 font-semibold">
              {book?.title}
              {file && <TypeBadge type={file.file_type} />}
            </h3>
            {file && several && (
              <p className="text-xs text-muted-foreground">
                {fileLabel(file)}
                {where && ` · ${where}`}
              </p>
            )}
          </div>
          {searching ? (
            <p className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
              <Loader2 aria-hidden="true" className="size-3 animate-spin" />
              Searching…
            </p>
          ) : entry?.searchError ? (
            <p className="mt-0.5 text-xs text-destructive" role="alert">
              {entry.searchError}
            </p>
          ) : result ? (
            <p className="mt-0.5 text-xs text-muted-foreground">
              {result.title && result.title !== book?.title && (
                <span className="font-medium text-foreground">
                  {result.title} ·{" "}
                </span>
              )}
              {result.plugin_name || result.plugin_id}
            </p>
          ) : failures.length === 0 ? (
            <p className="mt-0.5 text-xs text-amber-700 dark:text-amber-400">
              No match found
            </p>
          ) : null}
          {entry && !searching && (
            <p className="mt-0.5 text-xs text-muted-foreground">
              Searched for {searchedFor(entry.params)}
            </p>
          )}
          {result && !open && (entry?.picked || entry?.draft) && (
            <p className="mt-0.5 text-xs text-primary">
              {entry.draft ? "With your changes" : "Your pick"}
            </p>
          )}
          {failures.map((f) => (
            <p
              className="mt-0.5 flex items-start gap-1 text-xs text-destructive"
              key={`${f.plugin_scope}/${f.plugin_id}`}
            >
              <AlertTriangle
                aria-hidden="true"
                className="mt-0.5 size-3 shrink-0"
              />
              <span className="min-w-0">
                {f.plugin_name || f.plugin_id} failed:{" "}
                {pluginFailureReason(f.message)}
              </span>
            </p>
          ))}
          {entry?.error && (
            <p className="mt-0.5 text-xs text-destructive" role="alert">
              {entry.error}
            </p>
          )}
        </div>
        {result && <ConfidenceBadge className="shrink-0" result={result} />}
        <div
          className={cn(
            "grid basis-full gap-2 @min-[28rem]:flex @min-[28rem]:flex-wrap @min-[28rem]:items-center @min-[28rem]:justify-end @min-[40rem]:basis-auto",
            actions === 3 ? "grid-cols-[auto_auto_auto]" : "grid-cols-2",
          )}
        >
          {entry?.searchError && (
            <Button
              onClick={() => uploadMatches.retry(upload.id, match.file_id)}
              size="sm"
              variant="outline"
            >
              Search again
            </Button>
          )}
          {!searching && (
            <Button
              aria-describedby={headingId}
              aria-expanded={open}
              onClick={() => {
                setStep(result ? "review" : "search");
                onOpenChange(!open);
              }}
              size="sm"
              variant={result ? "ghost" : "outline"}
            >
              {open ? (
                "Close"
              ) : result ? (
                "Review"
              ) : (
                <>
                  <Search aria-hidden="true" />
                  Change search
                </>
              )}
              {result && (
                <ChevronDown
                  aria-hidden="true"
                  className={cn(open && "rotate-180")}
                />
              )}
            </Button>
          )}
          {result && !open && (
            <Button
              aria-describedby={headingId}
              disabled={entry?.applying}
              onClick={() => void accept()}
              size="sm"
              variant="outline"
            >
              {entry?.applying && (
                <Loader2 aria-hidden="true" className="animate-spin" />
              )}
              Accept
            </Button>
          )}
          {edit}
          {skip}
        </div>
      </div>
      {open && book && entry && (
        <div className="border-t bg-muted/40">
          {step === "review" && result ? (
            <div className="flex flex-col">
              <IdentifyReviewForm
                book={book}
                bookFieldsOff={!match.sets_book}
                draft={entry.draft}
                fileId={match.file_id}
                // A different match starts its review over.
                key={`${result.plugin_scope}/${result.plugin_id}/${result.title}/${entry.params.query}`}
                layout="page"
                onApplied={() => {
                  onOpenChange(false);
                  uploadMatches.applied(upload.id, match.file_id);
                  uploadMatches.applying(upload.id, match.file_id, true);
                  void recordAccepted();
                }}
                onApplyingChange={(applying) =>
                  uploadMatches.applying(upload.id, match.file_id, applying)
                }
                onBack={() => setStep("search")}
                onClose={() => onOpenChange(false)}
                onDraftChange={(draft) =>
                  uploadMatches.draft(upload.id, match.file_id, draft)
                }
                result={result}
              />
            </div>
          ) : (
            <MatchSearch
              entry={entry}
              file={file}
              match={match}
              onPick={(picked) => {
                uploadMatches.pick(upload.id, match.file_id, picked);
                setStep("review");
              }}
              uploadId={upload.id}
            />
          )}
        </div>
      )}
    </li>
  );
};

export const UploadMatches = ({ upload }: { upload: UploadResponse }) => {
  const state = useUploadMatches(upload.id);
  const skipAll = useSkipUploadMatches();
  // The files Skip all was asked for, as listed when it was: one listed
  // since, as another Book is added, isn't skipped unseen.
  const [skipping, setSkipping] = useState<number[] | null>(null);
  const [accepting, setAccepting] = useState(false);
  const acceptors = useRef(new Map<number, () => Promise<void>>());
  const register = useCallback(
    (fileId: number, accept: (() => Promise<void>) | null) => {
      if (accept) acceptors.current.set(fileId, accept);
      else acceptors.current.delete(fileId);
    },
    [],
  );

  const waiting = upload.matches.filter(
    (m) => m.mode === "identify" && m.state === "identify",
  );
  if (waiting.length === 0) return null;
  const byFile = new Set(waiting.map((m) => m.file_id));
  const confidence = (id: number) => {
    const r = matchOf(state.entries.get(id));
    return r ? (r.confidence ?? 0) : null;
  };
  // Ordered by how certain the first match found was, so picking another
  // doesn't move the row.
  const rank = (id: number) =>
    state.entries.get(id)?.rank ?? confidence(id) ?? 0;
  const searchingIds = waiting
    .filter((m) => {
      const e = state.entries.get(m.file_id);
      return !e?.response && !e?.searchError;
    })
    .map((m) => m.file_id);
  const matched = waiting
    .map((m) => m.file_id)
    .filter((id) => confidence(id) !== null)
    .sort((a, b) => rank(a) - rank(b) || a - b);
  const unmatchedNow = waiting
    .map((m) => m.file_id)
    .filter((id) => confidence(id) === null && !searchingIds.includes(id));
  // The least certain first, and the ones still searching after; while a
  // match is open, both lists keep their order, rows stay in the list they
  // were in, and new ones go below.
  // Only while the open File is still listed: once it's settled, the lists
  // go back to their order.
  const frozen =
    state.open !== null && byFile.has(state.open) ? state.frozen : null;
  const shown = (ids: number[]) => ids.filter((id) => byFile.has(id));
  const fresh = (ids: number[]) =>
    ids.filter(
      (id) => !frozen!.matched.includes(id) && !frozen!.unmatched.includes(id),
    );
  const listed = frozen
    ? [...shown(frozen.matched), ...fresh([...matched, ...searchingIds])]
    : [...matched, ...searchingIds];
  const unmatched = frozen
    ? [...shown(frozen.unmatched), ...fresh(unmatchedNow)]
    : unmatchedNow;
  const byId = new Map(waiting.map((m) => [m.file_id, m]));
  const toAccept = waiting.filter(
    (m) => matchOf(state.entries.get(m.file_id)) !== undefined,
  );
  // A match being applied can't be skipped from under it.
  const applying = waiting.some((m) => state.entries.get(m.file_id)?.applying);
  // What skipping all throws away: matches picked or changed.
  const changed = waiting.filter((m) => {
    const e = state.entries.get(m.file_id);
    return e?.picked || e?.draft;
  }).length;

  const acceptAll = async () => {
    setAccepting(true);
    // Each Book's Files in turn, a few Books at once.
    const books = new Map<number, number[]>();
    for (const m of toAccept) {
      books.set(m.book_id, [...(books.get(m.book_id) ?? []), m.file_id]);
    }
    const queue = [...books.values()];
    const worker = async () => {
      for (let files = queue.shift(); files; files = queue.shift()) {
        for (const id of files) await acceptors.current.get(id)?.();
      }
    };
    await Promise.all(
      Array.from({ length: Math.min(BOOKS_AT_ONCE, queue.length) }, worker),
    );
    setAccepting(false);
  };

  const row = (id: number) => {
    const m = byId.get(id)!;
    return (
      <MatchRow
        entry={state.entries.get(id)}
        key={id}
        match={m}
        onOpenChange={(o) =>
          uploadMatches.open(upload.id, o ? id : null, {
            matched: listed,
            unmatched,
          })
        }
        open={state.open === id}
        register={register}
        upload={upload}
      />
    );
  };

  return (
    <section className="@container scroll-mt-44 space-y-3" id="upload-matches">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold">
            {listed.length > 0 ? "Review the matches" : "Unmatched files"}
          </h2>
          <p className="mt-1 text-sm text-muted-foreground">
            {listed.length > 0
              ? "The least certain are first. Change any you like, then accept the rest."
              : "Try another search, edit by hand, or keep the file's metadata."}
          </p>
        </div>
        <div className="flex gap-2">
          <Button
            disabled={skipAll.isPending || accepting || applying}
            onClick={() => setSkipping(waiting.map((m) => m.file_id))}
            size="sm"
            variant="outline"
          >
            Skip all
          </Button>
          {toAccept.length > 0 && (
            <Button
              disabled={accepting || applying}
              onClick={() => void acceptAll()}
              size="sm"
            >
              {accepting ? (
                <Loader2 aria-hidden="true" className="animate-spin" />
              ) : (
                <Check aria-hidden="true" />
              )}
              Accept {formatCount(toAccept.length, "match", "matches")}
            </Button>
          )}
        </div>
      </div>
      <ConfirmDialog
        confirmLabel="Skip all"
        description={
          `Each file listed keeps its own metadata, ${formatCount(skipping?.length ?? 0, "file")} in all.` +
          (changed > 0
            ? ` What you picked or changed for ${formatCount(changed, "file")} is lost.`
            : "")
        }
        isPending={skipAll.isPending}
        onConfirm={() =>
          skipAll.mutate(skipping ?? [], {
            onError: (err) =>
              toastRequestError(err, "Failed to skip the files"),
            onSuccess: () => setSkipping(null),
          })
        }
        onOpenChange={(open) => {
          if (!open) setSkipping(null);
        }}
        open={skipping !== null}
        title="Skip every match?"
        variant="default"
      />
      {listed.length > 0 && (
        <ul aria-label="Matches" className="divide-y rounded-md border bg-card">
          {listed.map(row)}
        </ul>
      )}
      {unmatched.length > 0 && (
        <>
          {listed.length > 0 && (
            <h3 className="pt-2 font-semibold">
              Unmatched files
              <span className="ml-2 text-sm font-normal text-muted-foreground">
                {formatCount(unmatched.length, "file")}
              </span>
            </h3>
          )}
          <ul
            aria-label="Unmatched files"
            className="divide-y rounded-md border bg-card"
          >
            {unmatched.map(row)}
          </ul>
        </>
      )}
    </section>
  );
};
