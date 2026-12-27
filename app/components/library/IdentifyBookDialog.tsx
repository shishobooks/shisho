import { useEffect, useMemo, useRef, useState } from "react";

import WordCount from "@/components/common/WordCount";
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
import { FormDialog } from "@/components/ui/form-dialog";
import { Label } from "@/components/ui/label";
import {
  usePluginIdentifierTypes,
  usePluginOrder,
  usePluginSearch,
  type PluginSearchParams,
  type PluginSearchResult,
} from "@/hooks/queries/plugins";
import { cn } from "@/libraries/utils";
import { PluginHookMetadataEnricher, type Book } from "@/types";
import {
  fileLabel,
  fileTypeLabel,
  formatDuration,
  formatFileSize,
  formatPageCount,
  getFilename,
} from "@/utils/format";

import { initialIdentifySearch, pickInitialFile } from "./identify-utils";
import { IdentifyReviewForm } from "./IdentifyReviewForm";
import { IdentifySearchFields, IdentifySearchResults } from "./IdentifySearch";

interface IdentifyBookDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  book: Book;
}

export function IdentifyBookDialog({
  open,
  onOpenChange,
  book,
}: IdentifyBookDialogProps) {
  const [step, setStep] = useState<"search" | "review">("search");
  const [query, setQuery] = useState("");
  const [author, setAuthor] = useState("");
  const [identifiers, setIdentifiers] = useState<
    Array<{ type: string; value: string }>
  >([]);
  const [selectedResult, setSelectedResult] =
    useState<PluginSearchResult | null>(null);
  const [selectedFileId, setSelectedFileId] = useState<number | undefined>(
    undefined,
  );
  const [reviewHasChanges, setReviewHasChanges] = useState(false);
  // The submitted-search snapshot, distinct from the live input fields above.
  // Every trigger point (auto-search on open, Enter/click, file selector) sets
  // this rather than imperatively firing a request; the query is keyed on it so
  // a new submission supersedes (and aborts) any in-flight search.
  const [submittedParams, setSubmittedParams] =
    useState<PluginSearchParams | null>(null);
  // Counts explicit searches (see submitSearch).
  const [searchRun, setSearchRun] = useState(0);
  const searchQuery = usePluginSearch(submittedParams, searchRun);
  const { data: pluginIdentifierTypes } = usePluginIdentifierTypes({
    enabled: open,
  });
  const { data: enricherPlugins } = usePluginOrder(PluginHookMetadataEnricher, {
    enabled: open,
  });
  const inputRef = useRef<HTMLInputElement>(null);
  const queryUserTouched = useRef(false);

  const mainFiles = useMemo(
    () => book.files?.filter((f) => f.file_role === "main") ?? [],
    [book.files],
  );
  const hasMultipleFiles = mainFiles.length > 1;

  const selectedFile = selectedFileId
    ? mainFiles.find((f) => f.id === selectedFileId)
    : pickInitialFile(book);

  // Submit a search. Each explicit search is a new query, even with the
  // parameters of the last one: a refetch that failed would keep the earlier
  // results, which would then read as this search's outcome. Re-opening the
  // dialog is not a search, so it still reuses cached results.
  const submitSearch = (params: PluginSearchParams) => {
    setSelectedResult(null);
    setSubmittedParams(params);
    setSearchRun((run) => run + 1);
  };

  // Pre-fill form and auto-search when dialog opens
  useEffect(() => {
    if (open) {
      setStep("search");
      setSelectedResult(null);
      queryUserTouched.current = false;

      const initial = initialIdentifySearch(book);
      setQuery(initial.query);
      setAuthor(initial.author);
      setIdentifiers(initial.identifiers);
      setSelectedFileId(initial.fileId);

      // Setting the snapshot drives the query; a structurally-equal snapshot
      // from a previous open hits the cache (same query key) instead of
      // refetching.
      setSubmittedParams(initial.params);
    }
    // Only opening, or a different book, starts over. A refetch delivers new
    // objects for this book, and resetting then would discard the review.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, book.id]);

  const handleSearch = () => {
    if (!query.trim()) return;
    submitSearch({
      query: query.trim(),
      bookId: book.id,
      fileId: selectedFileId,
      author: author.trim() || undefined,
      identifiers: identifiers.length > 0 ? identifiers : undefined,
    });
  };

  // isFetching is true across new searches, Retry, and background refetches
  // after an invalidation; isPaused covers a search waiting for a connection.
  const isSearching = searchQuery.isFetching || searchQuery.isPaused;
  const sameFile = submittedParams?.fileId === selectedFileId;

  const handleSelectResult = (result: PluginSearchResult) => {
    setSelectedResult(result);
    setStep("review");
  };

  return (
    <FormDialog
      hasChanges={step === "review" && reviewHasChanges}
      onOpenChange={onOpenChange}
      open={open}
    >
      <DialogContent className="max-w-3xl overflow-x-hidden [&>*]:min-w-0">
        {step === "search" && (
          <DialogHeader>
            <DialogTitle>Identify Book</DialogTitle>
            <DialogDescription>
              Search for this book across metadata providers and apply the
              correct match.
            </DialogDescription>
          </DialogHeader>
        )}

        {step === "search" && (
          <DialogBody className="space-y-6">
            {/* File selector — only shown on the search step. The review step
                scopes to the file already chosen here, so re-presenting the
                picker would be misleading; switching files always means
                re-running the search. */}
            {hasMultipleFiles && (
              <div className="space-y-2">
                <div>
                  <Label>Apply to file</Label>
                  <p className="mt-1 text-xs text-muted-foreground">
                    File-specific metadata (identifiers, cover, narrators,
                    publisher, etc.) will be applied to the selected file.
                  </p>
                </div>
                <div
                  aria-label="Apply to file"
                  className="space-y-1.5"
                  role="group"
                >
                  {mainFiles.map((file) => (
                    <Button
                      aria-pressed={selectedFileId === file.id}
                      className={cn(
                        "w-full text-left rounded-md border p-2.5 transition-colors",
                        "hover:bg-muted/50",
                        selectedFileId === file.id
                          ? "border-primary bg-primary/5"
                          : "border-border",
                      )}
                      key={file.id}
                      onClick={() => {
                        setSelectedFileId(file.id);
                        // Update identifiers to the selected file's identifiers
                        const fileIds = (file.identifiers ?? []).map((id) => ({
                          type: id.type,
                          value: id.value,
                        }));
                        setIdentifiers(fileIds);
                        if (!queryUserTouched.current) {
                          const fileTitle =
                            file.name?.trim() || getFilename(file.filepath);
                          setQuery(fileTitle);
                          submitSearch({
                            query: fileTitle,
                            bookId: book.id,
                            fileId: file.id,
                            author: author.trim() || undefined,
                            identifiers:
                              fileIds.length > 0 ? fileIds : undefined,
                          });
                        }
                      }}
                      variant="unstyled"
                    >
                      <div className="flex items-center gap-2">
                        <Badge className="shrink-0 text-xs" variant="outline">
                          {fileTypeLabel(file.file_type)}
                        </Badge>
                        <span className="text-sm truncate min-w-0">
                          {fileLabel(file)}
                        </span>
                      </div>
                      <div className="flex items-center gap-x-2 mt-1 text-xs text-muted-foreground">
                        <span>{formatFileSize(file.filesize_bytes)}</span>
                        {file.audiobook_duration_seconds != null && (
                          <>
                            <span className="text-muted-foreground/50">·</span>
                            <span>
                              {formatDuration(file.audiobook_duration_seconds)}
                            </span>
                          </>
                        )}
                        {file.page_count != null && (
                          <>
                            <span className="text-muted-foreground/50">·</span>
                            <span>{formatPageCount(file.page_count)}</span>
                          </>
                        )}
                        {!!file.word_count && (
                          <>
                            <span className="text-muted-foreground/50">·</span>
                            <WordCount count={file.word_count} />
                          </>
                        )}
                      </div>
                    </Button>
                  ))}
                </div>
              </div>
            )}

            <IdentifySearchFields
              author={author}
              identifiers={identifiers}
              inputRef={inputRef}
              isSearching={isSearching}
              onAuthorChange={setAuthor}
              onIdentifiersChange={setIdentifiers}
              onQueryChange={(value) => {
                setQuery(value);
                queryUserTouched.current = true;
              }}
              onSearch={handleSearch}
              pluginIdentifierTypes={pluginIdentifierTypes}
              query={query}
            />

            <IdentifySearchResults
              enricherPlugins={enricherPlugins}
              onSelect={handleSelectResult}
              pluginIdentifierTypes={pluginIdentifierTypes}
              sameFile={sameFile}
              searchQuery={searchQuery}
              selectedFile={selectedFile}
              selectedResult={selectedResult}
              submittedParams={submittedParams}
            />
          </DialogBody>
        )}

        {step === "search" && (
          <DialogFooter>
            <Button
              onClick={() => onOpenChange(false)}
              size="sm"
              variant="outline"
            >
              Cancel
            </Button>
          </DialogFooter>
        )}

        {/* Step 2: Review */}
        {step === "review" && selectedResult && (
          <IdentifyReviewForm
            book={book}
            fileId={selectedFileId}
            onBack={() => {
              setReviewHasChanges(false);
              setStep("search");
            }}
            onClose={() => onOpenChange(false)}
            onHasChangesChange={setReviewHasChanges}
            result={selectedResult}
          />
        )}
      </DialogContent>
    </FormDialog>
  );
}
