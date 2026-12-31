// Identify for a Book an Upload hasn't added yet (ADR 0040): the Book is
// its preview, the search and its results are the server's, and Accept
// keeps the choice for when the Book is added.
import { Check, Loader2 } from "lucide-react";
import { useRef, useState } from "react";

import type { IdentifyDraft } from "@/components/library/identify-review";
import { bestMatch } from "@/components/library/identify-utils";
import { IdentifyReviewForm } from "@/components/library/IdentifyReviewForm";
import {
  IdentifySearchFields,
  IdentifySearchResults,
} from "@/components/library/IdentifySearch";
import { Button } from "@/components/ui/button";
import {
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormDialog } from "@/components/ui/form-dialog";
import { UnsavedChangesDialog } from "@/components/ui/unsaved-changes-dialog";
import {
  usePluginIdentifierTypes,
  usePluginOrder,
  type PluginSearchResult,
} from "@/hooks/queries/plugins";
import {
  useSaveUploadMatch,
  useUploadMatchResults,
} from "@/hooks/queries/uploads";
import { cn } from "@/libraries/utils";
import {
  PluginHookMetadataEnricher,
  type Book,
  type MatchSearch,
  type PluginSearchResponse,
  type UploadMatchResponse,
} from "@/types";

import { resultOf, sameResult, skips } from "./uploadMatchReview";

/** A search the user ran again, and what it found. */
type SearchedAgain = { search: MatchSearch; results: PluginSearchResponse };

/**
 * What a File's search step holds, kept by the dialog so going back from a
 * result to the search shows the search as the user left it.
 */
type SearchState = {
  query: string;
  author: string;
  identifiers: { type: string; value: string }[];
  submitted: MatchSearch | null;
  run: number;
};

const searchStart = (match: UploadMatchResponse): SearchState => ({
  query: match.search.query,
  author: match.search.author ?? "",
  identifiers: match.search.identifiers ?? [],
  submitted: null,
  run: 0,
});

/**
 * Identify for a Book the Upload hasn't added: it opens on one File,
 * switches between the Book's Files, and after Accept moves on to the next
 * File not gone through.
 */
export const UploadIdentifyDialog = ({
  book,
  matches,
  labels,
  start,
  allSkipped,
  onOpenChange,
}: {
  book: Book;
  matches: UploadMatchResponse[];
  labels: Map<number, string>;
  start: number;
  /** Whether the user skipped every match of the Upload. */
  allSkipped: boolean;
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
  // with the result once it's accepted, and never before.
  const [from, setFrom] = useState<SearchedAgain>();
  const [searches, setSearches] = useState<Record<number, SearchState>>({});
  const [hasChanges, setHasChanges] = useState(false);
  // The File the user asked to go to while their changes to this one
  // aren't kept, until they say whether to drop them.
  const [leavingFor, setLeavingFor] = useState<UploadMatchResponse | null>(
    null,
  );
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
  const search = searches[match.upload_file_id] ?? searchStart(match);
  const setSearch = (next: Partial<SearchState>) =>
    setSearches((all) => ({
      ...all,
      [match.upload_file_id]: { ...search, ...next },
    }));

  const open = (m: UploadMatchResponse) => {
    setFileId(m.upload_file_id);
    const r = resultOf(m);
    setResult(r);
    setFrom(undefined);
    setStep(r ? "review" : "search");
    setHasChanges(false);
  };
  const goTo = (m: UploadMatchResponse) => {
    if (m.upload_file_id === match.upload_file_id) return;
    if (step === "review" && hasChanges) setLeavingFor(m);
    else open(m);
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

  // The next File of the Book not gone through, after this one, with a
  // match or not.
  const after = [
    ...matches.slice(position + 1),
    ...matches.slice(0, position),
  ].find((m) => !m.reviewed && !skips(m, allSkipped));

  const switcher =
    matches.length > 1 ? (
      <FileSwitcher
        current={match}
        disabled={save.isPending}
        labels={labels}
        matches={matches}
        onFile={goTo}
      />
    ) : null;

  return (
    <>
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
              match={match}
              onClose={() => onOpenChange(false)}
              onSearchChange={setSearch}
              onSelect={(r, searched) => {
                setResult(r);
                setFrom(searched);
                setStep("review");
              }}
              search={search}
              selected={result}
              switcher={switcher}
            />
          ) : (
            result && (
              <IdentifyReviewForm
                aboveReview={
                  switcher && (
                    <div className="shrink-0 border-b px-5 py-2.5">
                      {switcher}
                    </div>
                  )
                }
                allowUnchanged
                book={book}
                bookFieldsOff={!match.sets_book}
                draft={
                  match.picked && sameResult(match.picked, result)
                    ? ((match.draft ?? undefined) as IdentifyDraft | undefined)
                    : undefined
                }
                draftKept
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
                submitLabel="Accept"
              />
            )
          )}
        </DialogContent>
      </FormDialog>
      <UnsavedChangesDialog
        onDiscard={() => {
          const to = leavingFor;
          setLeavingFor(null);
          if (to) open(to);
        }}
        onStay={() => setLeavingFor(null)}
        open={leavingFor !== null}
      />
    </>
  );
};

/**
 * The Book's Files, to go from one to another, each marked once accepted,
 * and none while a choice is being kept.
 */
const FileSwitcher = ({
  matches,
  current,
  labels,
  disabled,
  onFile,
}: {
  matches: UploadMatchResponse[];
  current: UploadMatchResponse;
  labels: Map<number, string>;
  disabled: boolean;
  onFile: (match: UploadMatchResponse) => void;
}) => (
  <div aria-label="Files" className="flex flex-wrap gap-1.5" role="group">
    {matches.map((m) => {
      const on = m.upload_file_id === current.upload_file_id;
      return (
        <Button
          aria-pressed={on}
          className={cn(!resultOf(m) && !on && "border-dashed")}
          disabled={disabled}
          key={m.upload_file_id}
          onClick={() => onFile(m)}
          size="sm"
          variant={on ? "default" : "outline"}
        >
          {labels.get(m.upload_file_id)}
          {m.reviewed && <Check aria-label="Accepted" role="img" />}
        </Button>
      );
    })}
  </div>
);

/** Identify's search step for a File of a Book not added yet. */
const UploadIdentifySearch = ({
  book,
  match,
  label,
  search,
  onSearchChange,
  selected,
  onSelect,
  switcher,
  onClose,
}: {
  book: Book;
  match: UploadMatchResponse;
  label: string;
  search: SearchState;
  onSearchChange: (next: Partial<SearchState>) => void;
  selected: PluginSearchResult | undefined;
  onSelect: (result: PluginSearchResult, searched?: SearchedAgain) => void;
  switcher: React.ReactNode;
  onClose: () => void;
}) => {
  const { query, author, identifiers, submitted, run } = search;
  const results = useUploadMatchResults(match, submitted, run);
  const { data: pluginIdentifierTypes } = usePluginIdentifierTypes();
  const { data: enricherPlugins } = usePluginOrder(PluginHookMetadataEnricher);
  const inputRef = useRef<HTMLInputElement>(null);
  const file = book.files?.find((f) => f.id === match.preview_file_id);
  const runSearch = () => {
    if (!query.trim()) return;
    onSearchChange({
      submitted: {
        query: query.trim(),
        author: author.trim() || undefined,
        identifiers: identifiers.length > 0 ? identifiers : undefined,
      },
      run: run + 1,
    });
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>Identify {book.title}</DialogTitle>
        <DialogDescription>
          {label}. What you accept is kept, and applied once the book is added.
        </DialogDescription>
      </DialogHeader>
      <DialogBody className="space-y-6">
        {switcher}
        <IdentifySearchFields
          author={author}
          identifiers={identifiers}
          inputRef={inputRef}
          isSearching={results.isFetching}
          onAuthorChange={(v) => onSearchChange({ author: v })}
          onIdentifiersChange={(v) => onSearchChange({ identifiers: v })}
          onQueryChange={(v) => onSearchChange({ query: v })}
          onSearch={runSearch}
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
