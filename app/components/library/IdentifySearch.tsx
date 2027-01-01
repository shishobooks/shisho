// Identify's search: the fields a search is made from and the results it
// found. The Identify dialog and an Upload's matches both show them.
import { type UseQueryResult } from "@tanstack/react-query";
import { AlertTriangle, ExternalLink, Loader2, Search } from "lucide-react";
import { useEffect, useId, useMemo, useState, type RefObject } from "react";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Badge, BadgeRemoveButton } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { getLanguageName } from "@/constants/languages";
import {
  type PluginSearchParams,
  type PluginSearchProvider,
  type PluginSearchResult,
} from "@/hooks/queries/plugins";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { ShishoAPIError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import type { File, PluginIdentifierType, PluginSearchResponse } from "@/types";
import { formatAuthorCredits } from "@/utils/authorRoles";
import { isAudiobookFileType } from "@/utils/fileTypes";
import {
  confidenceLabels,
  formatDate,
  formatIdentifierType,
  formatList,
} from "@/utils/format";
import { getIdentifierUrl } from "@/utils/identifiers";
import { pageThumbnailSize, type PageSourceFile } from "@/utils/pageUrl";
import { formatSeriesNumber } from "@/utils/seriesNumber";

import {
  computeIdentifyEmptyState,
  pluginFailureReason,
} from "./identify-utils";

export function IdentifySearchFields({
  query,
  onQueryChange,
  author,
  onAuthorChange,
  identifiers,
  onIdentifiersChange,
  onSearch,
  isSearching,
  pluginIdentifierTypes,
  inputRef,
}: {
  query: string;
  onQueryChange: (query: string) => void;
  author: string;
  onAuthorChange: (author: string) => void;
  identifiers: Array<{ type: string; value: string }>;
  onIdentifiersChange: (
    identifiers: Array<{ type: string; value: string }>,
  ) => void;
  onSearch: () => void;
  isSearching: boolean;
  pluginIdentifierTypes?: PluginIdentifierType[];
  inputRef?: RefObject<HTMLInputElement | null>;
}) {
  const authorId = useId();
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Enter") onSearch();
  };
  return (
    <>
      {/* Search bar */}
      <div className="flex gap-2">
        <Input
          aria-label="Search by title, author, or ISBN"
          className="flex-1"
          onChange={(e) => onQueryChange(e.target.value)}
          onKeyDown={onKeyDown}
          placeholder="Search by title, author, ISBN..."
          ref={inputRef}
          value={query}
        />
        <Button
          aria-label="Search"
          disabled={!query.trim()}
          onClick={onSearch}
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
          <Label className="text-xs text-muted-foreground" htmlFor={authorId}>
            Author
          </Label>
          <Input
            className="h-8 text-sm"
            id={authorId}
            onChange={(e) => onAuthorChange(e.target.value)}
            onKeyDown={onKeyDown}
            placeholder="Author name (optional)"
            value={author}
          />
        </div>
        {identifiers.length > 0 && (
          <div className="space-y-1">
            <Label className="text-xs text-muted-foreground">Identifiers</Label>
            <div className="flex flex-wrap gap-1.5">
              {identifiers.map((id, i) => (
                <Badge
                  className="max-w-full gap-1 pr-1"
                  key={`${id.type}-${id.value}-${i}`}
                  variant="secondary"
                >
                  <span className="truncate" title={`${id.type}:${id.value}`}>
                    {formatIdentifierType(id.type, pluginIdentifierTypes)}:{" "}
                    {id.value}
                  </span>
                  <BadgeRemoveButton
                    aria-label={`Remove identifier ${formatIdentifierType(id.type, pluginIdentifierTypes)}: ${id.value}`}
                    onClick={() =>
                      onIdentifiersChange(identifiers.filter((_, j) => j !== i))
                    }
                  />
                </Badge>
              ))}
            </div>
          </div>
        )}
      </div>
    </>
  );
}

export function IdentifySearchResults({
  searchQuery,
  submittedParams,
  sameFile,
  selectedFile,
  selectedResult,
  onSelect,
  enricherPlugins,
  pluginIdentifierTypes,
}: {
  searchQuery: UseQueryResult<PluginSearchResponse, ShishoAPIError>;
  submittedParams: PluginSearchParams | null;
  /** Whether the results are for the File now chosen. */
  sameFile: boolean;
  selectedFile?: File;
  selectedResult: PluginSearchResult | null;
  onSelect: (result: PluginSearchResult) => void;
  /** The metadata enrichers, once loaded. */
  enricherPlugins: unknown[] | undefined;
  pluginIdentifierTypes?: PluginIdentifierType[];
}) {
  const hasEnricherPlugins = (enricherPlugins?.length ?? 0) > 0;
  const isAudiobook =
    selectedFile != null && isAudiobookFileType(selectedFile.file_type);
  // isFetching is true across new searches, Retry, and background refetches
  // after an invalidation; isPaused covers a search waiting for a connection.
  // Together they are every "a search is running" state. They drive the
  // loading indicator and the dimming/disabling of any results kept on screen
  // via keepPreviousData.
  const isSearching = searchQuery.isFetching || searchQuery.isPaused;
  const results = searchQuery.data?.results ?? [];
  const pluginErrors = searchQuery.data?.errors ?? [];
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

  // Named as the plugin names itself, with its scope where two scopes have
  // a plugin of that id.
  const pluginLabel = (result: PluginSearchResult) => {
    const name = result.plugin_name || result.plugin_id;
    return ambiguousIds.has(result.plugin_id)
      ? `${name} (${result.plugin_scope})`
      : name;
  };

  const resolveAuthors = (result: PluginSearchResult): string | undefined => {
    if (!result.authors || result.authors.length === 0) return undefined;
    return formatAuthorCredits(result.authors);
  };

  return (
    <>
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
            isSearching && searchQuery.data && "pointer-events-none opacity-50",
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
                        {pluginFailureReason(err.message)}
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
                    skippedCount: searchQuery.data.skipped_plugins?.length ?? 0,
                    fileType: selectedFileType,
                    hasAuthor: !!submittedParams?.author,
                    hasIdentifiers: !!submittedParams?.identifiers?.length,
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
            <div aria-label="Search results" className="space-y-2" role="group">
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
                  onClick={() => onSelect(result)}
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
                            <ConfidenceBadge result={result} />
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
                          result.confidence < result.confidence_threshold && (
                            <p className="mt-1 wrap-anywhere text-xs text-muted-foreground">
                              Scans skip this result: it's below{" "}
                              {pluginLabel(result)}'s{" "}
                              {
                                confidenceLabels(
                                  result.confidence,
                                  result.confidence_threshold,
                                ).threshold
                              }{" "}
                              confidence threshold. You can still apply it here.
                            </p>
                          )}

                        {/* People */}
                        {(() => {
                          const authors = resolveAuthors(result);
                          const narrators = result.narrators;
                          const hasAuthors = authors && authors.length > 0;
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
                            metaItems.push(formatDate(result.release_date));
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
                        result.identifiers.filter((id) => id.type && id.value)
                          .length > 0 && (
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
    </>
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

/** A result's confidence, coloured by how sure it is. */
export const ConfidenceBadge = ({
  className,
  result,
}: {
  className?: string;
  result: PluginSearchResult;
}) =>
  result.confidence == null ? null : (
    <Badge
      className={cn(
        "text-xs",
        // Green when a scan would apply it: at or past its plugin's
        // threshold, else from 90%.
        result.confidence >= (result.confidence_threshold ?? 0.9)
          ? "bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-400"
          : result.confidence >= 0.7
            ? "bg-yellow-100 text-yellow-800 dark:bg-yellow-900/30 dark:text-yellow-400"
            : "bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-400",
        className,
      )}
      variant="secondary"
    >
      {confidenceLabels(result.confidence, result.confidence_threshold).score}
    </Badge>
  );
