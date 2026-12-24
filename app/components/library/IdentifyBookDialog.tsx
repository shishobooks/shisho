import { AlertTriangle, ExternalLink, Loader2, Search } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";

import WordCount from "@/components/common/WordCount";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Badge, BadgeRemoveButton } from "@/components/ui/badge";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { getLanguageName } from "@/constants/languages";
import {
  usePluginIdentifierTypes,
  usePluginOrder,
  usePluginSearch,
  type PluginSearchParams,
  type PluginSearchProvider,
  type PluginSearchResult,
} from "@/hooks/queries/plugins";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { cn } from "@/libraries/utils";
import { PluginHookMetadataEnricher, type Book } from "@/types";
import { formatAuthorCredits } from "@/utils/authorRoles";
import { isAudiobookFileType } from "@/utils/fileTypes";
import {
  confidenceLabels,
  fileLabel,
  fileTypeLabel,
  formatDate,
  formatDuration,
  formatFileSize,
  formatIdentifierType,
  formatList,
  formatPageCount,
  getFilename,
} from "@/utils/format";
import { getIdentifierUrl } from "@/utils/identifiers";
import { pageThumbnailSize, type PageSourceFile } from "@/utils/pageUrl";
import { formatSeriesNumber } from "@/utils/seriesNumber";

import { computeIdentifyEmptyState, pickInitialFile } from "./identify-utils";
import { IdentifyReviewForm } from "./IdentifyReviewForm";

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
  const hasEnricherPlugins = (enricherPlugins?.length ?? 0) > 0;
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
  const isAudiobook =
    selectedFile != null && isAudiobookFileType(selectedFile.file_type);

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

      const initialFile = pickInitialFile(book);
      const initialQuery = initialFile?.name?.trim() || book.title;
      const initialAuthor = book.authors?.[0]?.person?.name ?? "";
      // Only thread an explicit fileId through search when the book has more
      // than one main file — single-file books leave fileId undefined so the
      // backend uses the first file.
      const initialFileId = mainFiles.length > 1 ? initialFile?.id : undefined;
      const initialIds = (initialFile?.identifiers ?? []).map((id) => ({
        type: id.type,
        value: id.value,
      }));

      setQuery(initialQuery);
      setAuthor(initialAuthor);
      setIdentifiers(initialIds);
      setSelectedFileId(initialFileId);

      // Setting the snapshot drives the query; a structurally-equal snapshot
      // from a previous open hits the cache (same query key) instead of
      // refetching.
      setSubmittedParams(
        initialQuery
          ? {
              query: initialQuery,
              bookId: book.id,
              fileId: initialFileId,
              author: initialAuthor || undefined,
              identifiers: initialIds.length > 0 ? initialIds : undefined,
            }
          : null,
      );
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

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Enter") {
      handleSearch();
    }
  };

  // isFetching is true across new searches, Retry, and background refetches
  // after an invalidation; isPaused covers a search waiting for a connection.
  // Together they are every "a search is running" state. They drive the
  // loading indicator and the dimming/disabling of any results kept on screen
  // via keepPreviousData.
  const isSearching = searchQuery.isFetching || searchQuery.isPaused;
  const results = searchQuery.data?.results ?? [];
  const pluginErrors = searchQuery.data?.errors ?? [];
  const sameFile = submittedParams?.fileId === selectedFileId;
  const searched = searchQuery.data?.searched_plugins ?? [];
  const providers = [...searched, ...pluginErrors];
  const providerLabel = (provider: PluginSearchProvider) =>
    providers.some(
      (other) =>
        other !== provider && other.plugin_name === provider.plugin_name,
    )
      ? `${provider.plugin_name} (${provider.plugin_scope}/${provider.plugin_id})`
      : provider.plugin_name || provider.plugin_id;
  const searchedNames = searched.map(providerLabel);
  const totalPlugins = searchQuery.data?.total_plugins ?? 0;
  const selectedFileType = selectedFile?.file_type;

  // Detect plugin IDs that appear under multiple scopes
  const ambiguousIds = useMemo(() => {
    const items = searchQuery.data?.results ?? [];
    const scopesByPluginId = new Map<string, Set<string>>();
    for (const r of items) {
      const scopes = scopesByPluginId.get(r.plugin_id) ?? new Set();
      scopes.add(r.plugin_scope);
      scopesByPluginId.set(r.plugin_id, scopes);
    }
    const ids = new Set<string>();
    for (const [id, scopes] of scopesByPluginId) {
      if (scopes.size > 1) ids.add(id);
    }
    return ids;
  }, [searchQuery.data?.results]);

  const pluginLabel = (result: PluginSearchResult) =>
    ambiguousIds.has(result.plugin_id)
      ? `${result.plugin_scope}/${result.plugin_id}`
      : result.plugin_id;

  const resolveAuthors = (result: PluginSearchResult): string | undefined => {
    if (!result.authors || result.authors.length === 0) return undefined;
    return formatAuthorCredits(result.authors);
  };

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

            {/* Search bar */}
            <div className="flex gap-2">
              <Input
                aria-label="Search by title, author, or ISBN"
                className="flex-1"
                onChange={(e) => {
                  setQuery(e.target.value);
                  queryUserTouched.current = true;
                }}
                onKeyDown={handleKeyDown}
                placeholder="Search by title, author, ISBN..."
                ref={inputRef}
                value={query}
              />
              <Button
                aria-label="Search"
                disabled={!query.trim()}
                onClick={handleSearch}
                variant="outline"
              >
                {isSearching ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <Search className="h-4 w-4" />
                )}
              </Button>
            </div>

            {/* Author and identifier filters */}
            <div className="space-y-3">
              <div className="space-y-1">
                <Label
                  className="text-xs text-muted-foreground"
                  htmlFor="identify-author-filter"
                >
                  Author
                </Label>
                <Input
                  className="h-8 text-sm"
                  id="identify-author-filter"
                  onChange={(e) => setAuthor(e.target.value)}
                  onKeyDown={handleKeyDown}
                  placeholder="Author name (optional)"
                  value={author}
                />
              </div>
              {identifiers.length > 0 && (
                <div className="space-y-1">
                  <Label className="text-xs text-muted-foreground">
                    Identifiers
                  </Label>
                  <div className="flex flex-wrap gap-1.5">
                    {identifiers.map((id, i) => (
                      <Badge
                        className="max-w-full gap-1 pr-1"
                        key={`${id.type}-${id.value}-${i}`}
                        variant="secondary"
                      >
                        <span
                          className="truncate"
                          title={`${id.type}:${id.value}`}
                        >
                          {formatIdentifierType(id.type, pluginIdentifierTypes)}
                          : {id.value}
                        </span>
                        <BadgeRemoveButton
                          aria-label={`Remove identifier ${formatIdentifierType(id.type, pluginIdentifierTypes)}: ${id.value}`}
                          onClick={() =>
                            setIdentifiers(
                              identifiers.filter((_, j) => j !== i),
                            )
                          }
                        />
                      </Badge>
                    ))}
                  </div>
                </div>
              )}
            </div>

            {/* Results. While a search is in flight, any prior results stay
                mounted (keepPreviousData) but are dimmed and made
                non-interactive, with a loading indicator pinned to a stable
                spot, so a stale result can't be selected mid-search. The very
                first search has no prior data, so it shows the centered spinner
                alone. */}
            <div className="relative min-h-[200px] max-h-[60vh] overflow-y-auto">
              {isSearching && !searchQuery.data && <LoadingSpinner />}

              {isSearching && searchQuery.data && (
                <div className="pointer-events-none sticky top-0 z-10 flex items-center justify-center py-2">
                  <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
                </div>
              )}

              {/* inert, not just pointer-events, keeps the keyboard out too. */}
              <div
                className={cn(
                  isSearching &&
                    searchQuery.data &&
                    "pointer-events-none opacity-50",
                )}
                inert={isSearching && !!searchQuery.data}
              >
                {searchQuery.data &&
                  (sameFile || results.length > 0) &&
                  pluginErrors.length > 0 && (
                    <div className="mb-3 space-y-2">
                      {pluginErrors.map((err) => (
                        <div
                          className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/5 p-2.5 text-xs"
                          key={`${err.plugin_scope}-${err.plugin_id}`}
                        >
                          <AlertTriangle className="h-4 w-4 shrink-0 text-destructive mt-0.5" />
                          <div className="min-w-0 flex-1">
                            <p className="font-medium text-destructive wrap-anywhere">
                              {providerLabel(err)} failed
                            </p>
                            <p
                              className="text-muted-foreground break-words"
                              title={err.message}
                            >
                              {err.message}
                            </p>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}

                {searchQuery.data && !sameFile && results.length === 0 && (
                  <p className="text-center py-12 text-muted-foreground">
                    Search again to find matches for this file.
                  </p>
                )}

                {searchQuery.data &&
                  sameFile &&
                  !searchQuery.isPlaceholderData &&
                  // The enricher list loads alongside the automatic search,
                  // so wait for it before saying none are installed.
                  enricherPlugins !== undefined &&
                  results.length === 0 &&
                  (pluginErrors.length === 0 || searchedNames.length > 0) && (
                    <div className="text-center py-12 text-muted-foreground space-y-2">
                      <p>No results found.</p>
                      <p className="text-xs">
                        {computeIdentifyEmptyState({
                          hasEnricherPlugins,
                          totalPlugins,
                          skippedCount:
                            searchQuery.data.skipped_plugins?.length ?? 0,
                          fileType: selectedFileType,
                          hasAuthor: !!submittedParams?.author,
                          hasIdentifiers:
                            !!submittedParams?.identifiers?.length,
                        })}
                      </p>
                      {searchedNames.length > 0 && (
                        <p className="text-xs wrap-anywhere">
                          Searched {formatList(searchedNames)}.
                        </p>
                      )}
                    </div>
                  )}

                {searchQuery.data && results.length > 0 && (
                  <div
                    aria-label="Search results"
                    className="space-y-2"
                    role="group"
                  >
                    {results.map((result, index) => (
                      <Button
                        aria-pressed={selectedResult === result}
                        className={cn(
                          "w-full text-left rounded-lg border-2 p-3 transition-colors",
                          "hover:bg-muted/50",
                          selectedResult === result
                            ? "border-primary bg-primary/5"
                            : "border-border",
                        )}
                        key={`${result.plugin_scope}-${result.plugin_id}-${index}`}
                        onClick={() => handleSelectResult(result)}
                        variant="unstyled"
                      >
                        <div className="flex gap-3">
                          {/* Cover thumbnail */}
                          <ResultCoverThumbnail
                            coverPage={result.cover_page}
                            coverUrl={result.cover_url}
                            isAudiobook={isAudiobook}
                            previewFile={selectedFile}
                            previewFileType={selectedFileType}
                            previewPageCount={selectedFile?.page_count}
                          />

                          {/* Details */}
                          <div className="flex-1 min-w-0">
                            {/* Zone 1: Identity */}
                            <div>
                              {/* Title + subtitle + badges */}
                              <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-1">
                                <div className="min-w-0 flex-1">
                                  <p className="font-medium leading-tight">
                                    {result.title}
                                  </p>
                                  {result.subtitle && (
                                    <p className="text-sm text-muted-foreground/80 leading-tight mt-0.5">
                                      {result.subtitle}
                                    </p>
                                  )}
                                  {result.series && (
                                    <p className="text-xs text-muted-foreground font-medium mt-0.5">
                                      {result.series}
                                      {result.series_number != null &&
                                        ` ${formatSeriesNumber(result.series_number, result.series_number_end, result.series_number_unit, selectedFileType)}`}
                                    </p>
                                  )}
                                </div>
                                {/* On a phone the badges take the next line
                                    when a long plugin id leaves no room. */}
                                <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1">
                                  {result.confidence != null && (
                                    <Badge
                                      className={cn(
                                        "text-xs",
                                        result.confidence >= 0.9
                                          ? "bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-400"
                                          : result.confidence >= 0.7
                                            ? "bg-yellow-100 text-yellow-800 dark:bg-yellow-900/30 dark:text-yellow-400"
                                            : "bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-400",
                                      )}
                                      variant="secondary"
                                    >
                                      {
                                        confidenceLabels(
                                          result.confidence,
                                          result.confidence_threshold,
                                        ).score
                                      }
                                    </Badge>
                                  )}
                                  <Badge
                                    className="max-w-full whitespace-normal break-all text-xs"
                                    variant="outline"
                                  >
                                    {pluginLabel(result)}
                                  </Badge>
                                </div>
                              </div>
                              {result.confidence != null &&
                                result.confidence_threshold != null &&
                                result.confidence <
                                  result.confidence_threshold && (
                                  <p className="mt-1 wrap-anywhere text-xs text-muted-foreground">
                                    Scans skip this result: it's below{" "}
                                    {pluginLabel(result)}'s{" "}
                                    {
                                      confidenceLabels(
                                        result.confidence,
                                        result.confidence_threshold,
                                      ).threshold
                                    }{" "}
                                    confidence threshold. You can still apply it
                                    here.
                                  </p>
                                )}

                              {/* People */}
                              {(() => {
                                const authors = resolveAuthors(result);
                                const narrators = result.narrators;
                                const hasAuthors =
                                  authors && authors.length > 0;
                                const hasNarrators =
                                  narrators && narrators.length > 0;
                                return hasAuthors || hasNarrators ? (
                                  <div className="mt-2 space-y-0.5">
                                    {hasAuthors && (
                                      <p className="text-sm text-muted-foreground">
                                        {authors}
                                      </p>
                                    )}
                                    {hasNarrators && (
                                      <p className="text-xs text-muted-foreground">
                                        Narrated by {narrators.join(", ")}
                                      </p>
                                    )}
                                  </div>
                                ) : null;
                              })()}

                              {/* Date + publisher + language + abridged */}
                              {(() => {
                                const metaItems: string[] = [];
                                if (result.release_date) {
                                  metaItems.push(
                                    formatDate(result.release_date),
                                  );
                                }
                                if (result.publisher) {
                                  metaItems.push(result.publisher);
                                }
                                if (result.language) {
                                  metaItems.push(
                                    getLanguageName(result.language) ||
                                      result.language,
                                  );
                                }
                                if (result.abridged != null) {
                                  metaItems.push(
                                    result.abridged ? "Abridged" : "Unabridged",
                                  );
                                }
                                return metaItems.length > 0 ? (
                                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground/80 mt-2">
                                    {metaItems.map((item, i) => (
                                      <span
                                        className="flex items-center gap-x-2"
                                        key={`${i}-${item}`}
                                      >
                                        {i > 0 && (
                                          <span className="text-muted-foreground/50">
                                            ·
                                          </span>
                                        )}
                                        <span>{item}</span>
                                      </span>
                                    ))}
                                  </div>
                                ) : null;
                              })()}
                            </div>

                            {/* Zone 2: Identifiers */}
                            {result.identifiers &&
                              result.identifiers.filter(
                                (id) => id.type && id.value,
                              ).length > 0 && (
                                <div className="flex flex-wrap gap-1 mt-2.5">
                                  {result.identifiers
                                    .filter((id) => id.type && id.value)
                                    .map((id) => {
                                      const url = getIdentifierUrl(
                                        id.type,
                                        id.value,
                                        pluginIdentifierTypes,
                                      );
                                      return url ? (
                                        <a
                                          className="inline-flex max-w-full"
                                          href={url}
                                          key={`${id.type}-${id.value}`}
                                          onClick={(e) => e.stopPropagation()}
                                          rel="noopener noreferrer"
                                          target="_blank"
                                        >
                                          <Badge
                                            className="max-w-full whitespace-normal break-all text-xs hover:bg-primary/20 transition-colors"
                                            variant="secondary"
                                          >
                                            {formatIdentifierType(
                                              id.type,
                                              pluginIdentifierTypes,
                                            )}
                                            : {id.value}
                                            <ExternalLink className="h-3 w-3 ml-1 shrink-0" />
                                          </Badge>
                                        </a>
                                      ) : (
                                        <Badge
                                          className="max-w-full whitespace-normal break-all text-xs"
                                          key={`${id.type}-${id.value}`}
                                          variant="secondary"
                                        >
                                          {formatIdentifierType(
                                            id.type,
                                            pluginIdentifierTypes,
                                          )}
                                          : {id.value}
                                        </Badge>
                                      );
                                    })}
                                </div>
                              )}

                            {/* Zone 3: Taxonomy */}
                            {(() => {
                              const genres = result.genres ?? [];
                              const tags = result.tags ?? [];
                              return genres.length > 0 || tags.length > 0 ? (
                                <div className="mt-2.5 space-y-1">
                                  {genres.length > 0 && (
                                    <div className="flex flex-wrap items-center gap-1">
                                      <span className="text-[0.65rem] uppercase tracking-wide font-medium text-muted-foreground/50 mr-1">
                                        Genres
                                      </span>
                                      {genres.map((g) => (
                                        <Badge
                                          className="max-w-full whitespace-normal break-words text-xs"
                                          key={`genre-${g}`}
                                          variant="outline"
                                        >
                                          {g}
                                        </Badge>
                                      ))}
                                    </div>
                                  )}
                                  {tags.length > 0 && (
                                    <div className="flex flex-wrap items-center gap-1">
                                      <span className="text-[0.65rem] uppercase tracking-wide font-medium text-muted-foreground/50 mr-1">
                                        Tags
                                      </span>
                                      {tags.map((tag) => (
                                        <Badge
                                          className="max-w-full whitespace-normal break-words text-xs"
                                          key={`tag-${tag}`}
                                          variant="outline"
                                        >
                                          {tag}
                                        </Badge>
                                      ))}
                                    </div>
                                  )}
                                </div>
                              ) : null;
                            })()}

                            {/* Zone 4: Description */}
                            {result.description && (
                              <p className="text-xs text-muted-foreground line-clamp-3 whitespace-pre-line mt-2.5">
                                {result.description}
                              </p>
                            )}
                          </div>
                        </div>
                      </Button>
                    ))}
                  </div>
                )}

                {/* With data, the failure was a background refetch, which
                    keeps the loaded results. */}
                {searchQuery.error && !searchQuery.data && (
                  <QueryError fallback="Search failed" query={searchQuery} />
                )}
              </div>
            </div>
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

/** Cover thumbnail for a single search result. Falls back to a "No cover"
 * placeholder when the plugin's cover_url 404s/errors instead of rendering a
 * broken-image icon. */
function ResultCoverThumbnail({
  coverUrl,
  coverPage,
  isAudiobook,
  previewFile,
  previewFileType,
  previewPageCount,
}: {
  coverUrl?: string;
  coverPage?: number | null;
  isAudiobook: boolean;
  previewFile?: PageSourceFile;
  previewFileType?: string;
  previewPageCount?: number | null;
}) {
  const filePageUrl = useFilePageUrl();
  const [imgError, setImgError] = useState(false);
  const pageUrl =
    previewFile && coverPage != null
      ? filePageUrl(previewFile, coverPage, pageThumbnailSize(96))
      : undefined;
  // Reset on URL change so a previous broken result doesn't latch the
  // placeholder when results swap in.
  useEffect(() => {
    setImgError(false);
  }, [coverUrl, pageUrl]);

  const thumbClass = cn(
    "w-16 object-cover rounded shrink-0 bg-muted",
    isAudiobook ? "h-16" : "h-24",
  );
  const placeholder = (
    <div
      className={cn(
        "w-16 rounded shrink-0 bg-muted flex items-center justify-center text-muted-foreground text-xs",
        isAudiobook ? "h-16" : "h-24",
      )}
    >
      No cover
    </div>
  );

  if (coverUrl && !imgError) {
    return (
      <img
        alt=""
        className={thumbClass}
        onError={() => setImgError(true)}
        src={coverUrl}
      />
    );
  }
  const coverPageInRange =
    coverPage != null &&
    coverPage >= 0 &&
    (previewPageCount == null || coverPage < previewPageCount);
  if (
    !coverUrl &&
    !imgError &&
    coverPageInRange &&
    pageUrl &&
    (previewFileType === "cbz" || previewFileType === "pdf")
  ) {
    return (
      <img
        alt=""
        className={thumbClass}
        onError={() => setImgError(true)}
        src={pageUrl}
      />
    );
  }
  return placeholder;
}
