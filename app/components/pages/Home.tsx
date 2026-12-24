import {
  Book as BookIcon,
  BookOpen,
  CheckSquare,
  Settings,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";

import { ActiveFilterChips } from "@/components/library/ActiveFilterChips";
import EmptyState, { NoMatchesState } from "@/components/library/EmptyState";
import type { SelectedFilter } from "@/components/library/FilterChip";
import { FilterSheet } from "@/components/library/FilterSheet";
import Gallery from "@/components/library/Gallery";
import { LibraryActionsMenu } from "@/components/library/LibraryActionsMenu";
import LibraryLayout from "@/components/library/LibraryLayout";
import { LibraryScanHeader } from "@/components/library/LibraryScanHeader";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { SearchInput } from "@/components/library/SearchInput";
import { SelectableBookItem } from "@/components/library/SelectableBookItem";
import { SelectionToolbar } from "@/components/library/SelectionToolbar";
import { SizeButton, SizePopover } from "@/components/library/SizePopover";
import { SkippedFilesNotice } from "@/components/library/SkippedFilesNotice";
import SortedByChips from "@/components/library/SortedByChips";
import SortSheet, { SortButton } from "@/components/library/SortSheet";
import { UnopenedFilesNotice } from "@/components/library/UnopenedFilesNotice";
import { Button } from "@/components/ui/button";
import {
  AddBooksButton,
  UploadDropTarget,
} from "@/components/uploads/uploadEntry";
import { FILE_TYPE_OPTIONS } from "@/constants/fileTypes";
import { getLanguageName } from "@/constants/languages";
import { BulkSelectionProvider } from "@/contexts/BulkSelection";
import { useBooks } from "@/hooks/queries/books";
import { useGenresByIds, useGenresList } from "@/hooks/queries/genres";
import { useLibraryLanguages, useUserLibrary } from "@/hooks/queries/libraries";
import {
  useLibrarySettings,
  useUpdateLibrarySettings,
} from "@/hooks/queries/librarySettings";
import { useSeries } from "@/hooks/queries/series";
import { useTagsByIds, useTagsList } from "@/hooks/queries/tags";
import { useBulkSelection } from "@/hooks/useBulkSelection";
import { useCan } from "@/hooks/useCan";
import { useDebounce } from "@/hooks/useDebounce";
import { useGallerySizeParam } from "@/hooks/useGallerySizeParam";
import { useLibraryScan } from "@/hooks/useLibraryScan";
import { usePageTitle } from "@/hooks/usePageTitle";
import { useSearchQueryParam } from "@/hooks/useSearchQueryParam";
import { useUpdateSearchParams } from "@/hooks/useUpdateSearchParams";
import { useOffersUploads } from "@/hooks/useUploadEntry";
import {
  isLoadFailure,
  isNotFoundError,
  toastRequestError,
} from "@/libraries/api";
import { resetPaging } from "@/libraries/pagination";
import {
  hasReadingFilters,
  parseReadingFilters,
  readingFilterQuery,
  setRatingRangeParams,
  toggleReadingStatusParam,
  writeReadingFilters,
} from "@/libraries/readingFilters";
import {
  BUILTIN_DEFAULT_SORT,
  CURRENTLY_READING_DEFAULT_SORT,
  parseSortSpec,
  serializeSortSpec,
  SORT_FIELD_LABELS,
  SORT_FIELDS,
  sortSpecsEqual,
  type SortLevel,
} from "@/libraries/sortSpec";
import type {
  Book,
  Genre,
  ReadingStatusFilter,
  ReviewedFilter,
  Tag,
} from "@/types";
import { ROUTE_PERMISSIONS } from "@/utils/permissions";
import {
  ALL_TAGS_SCOPE,
  tagScopeParams,
  type TagScope,
} from "@/utils/tagNamespaces";

const NO_NAMESPACES: string[] = [];

const parseIds = (param: string): number[] =>
  param
    .split(",")
    .map((id) => Number(id))
    .filter((id) => Number.isInteger(id) && id > 0);

// The chips for the selected ids. A deleted or merged one (an old link, or
// one gone since the dropdown loaded) still gets a chip, so the filter can be
// seen and removed; any other failure names it by id.
const selectedFilters = (
  ids: number[],
  cache: Map<number, SelectedFilter>,
  queries: { data?: SelectedFilter; error: unknown }[],
  noun: "genre" | "tag",
): SelectedFilter[] =>
  ids.flatMap((id, i) => {
    const error = queries[i]?.error;
    if (isNotFoundError(error)) return [{ id, name: `Unknown ${noun}` }];
    const item = cache.get(id) ?? queries[i]?.data;
    if (item) return [item];
    if (!error) return [];
    const label = noun === "tag" ? "Tag" : "Genre";
    return [{ id, name: `${label} #${id}` }];
  });

interface HomeProps {
  /** The Currently Reading page: this gallery, of the books being read. */
  currentlyReading?: boolean;
}

const HomeContent = ({ currentlyReading = false }: HomeProps) => {
  const { libraryId } = useParams();
  const [searchParams] = useSearchParams();
  const updateSearchParams = useUpdateSearchParams();
  const libraryQuery = useUserLibrary(libraryId);
  // An empty library's next step is uploading books or checking its
  // folders in its settings.
  const canConfigureLibrary = useCan(ROUTE_PERMISSIONS.librarySettings);
  const canUpload = useOffersUploads();
  const { isSelectionMode, enterSelectionMode, exitSelectionMode } =
    useBulkSelection();
  const seriesIdParam = searchParams.get("series_id");
  const fileTypesParam = searchParams.get("file_types") ?? "";
  const genreIdsParam = searchParams.get("genre_ids") ?? "";
  const tagIdsParam = searchParams.get("tag_ids") ?? "";
  const languageParam = searchParams.get("language") ?? "";
  const reviewedFilterParam = searchParams.get("reviewed_filter") ?? "";
  // The Currently Reading page is one status, whatever the URL names.
  const urlReadingFilters = parseReadingFilters(searchParams);
  const readingFilters = currentlyReading
    ? { ...urlReadingFilters, statuses: [] }
    : urlReadingFilters;
  const readingFiltersActive = hasReadingFilters(readingFilters);
  const sortParam = searchParams.get("sort") ?? "";
  const urlSort: SortLevel[] | null = sortParam
    ? parseSortSpec(sortParam)
    : null;

  const { searchQuery, setSearchQuery } = useSearchQueryParam();

  // Parse file types from URL
  const selectedFileTypes = fileTypesParam
    ? fileTypesParam.split(",").filter(Boolean)
    : [];

  // Parse genre and tag IDs from URL, dropping any that aren't ids
  const selectedGenreIds = parseIds(genreIdsParam);
  const selectedTagIds = parseIds(tagIdsParam);

  // Fetch distinct languages for the library
  const libraryIdNum = libraryId ? parseInt(libraryId, 10) : undefined;
  const languagesQuery = useLibraryLanguages(libraryIdNum);
  // The Currently Reading page lists books already imported, so a scan
  // doesn't concern it.
  const scan = useLibraryScan(currentlyReading ? undefined : libraryIdNum);

  // Fetch per-library sort preference. Hooks can't be called conditionally,
  // so we pass a 0 placeholder when libraryIdNum is undefined. Both hooks
  // are safe under that placeholder:
  //   - useLibrarySettings auto-disables the query via a Boolean(libraryId) gate.
  //   - useUpdateLibrarySettings rejects mutate() calls when libraryId is 0,
  //     and handleSaveSortAsDefault below also early-returns before calling it.
  const librarySettingsQuery = useLibrarySettings(libraryIdNum ?? 0);
  const updateLibrarySettings = useUpdateLibrarySettings(libraryIdNum ?? 0);

  const {
    savedSize,
    effectiveSize,
    isSizeDirty,
    columns,
    itemsPerPage,
    offset,
    currentPage,
    goToPage,
    pageSizeResolved,
    isSaving: isSavingSize,
    applyGallerySize,
    saveSizeAsDefault,
  } = useGallerySizeParam();

  // Resolve effective sort: URL wins if valid; else stored preference; else builtin.
  const storedSort: SortLevel[] | null = librarySettingsQuery.data?.sort_spec
    ? parseSortSpec(librarySettingsQuery.data.sort_spec)
    : null;
  const defaultSort: readonly SortLevel[] = currentlyReading
    ? CURRENTLY_READING_DEFAULT_SORT
    : storedSort && storedSort.length > 0
      ? storedSort
      : BUILTIN_DEFAULT_SORT;
  const effectiveSort: readonly SortLevel[] =
    urlSort && urlSort.length > 0 ? urlSort : defaultSort;

  // "Dirty" = a sort was explicitly provided via URL and differs from default.
  const isSortDirty = urlSort !== null && !sortSpecsEqual(urlSort, defaultSort);

  // Gate gallery render on the settings queries having resolved, so we
  // don't flash the builtin defaults before the stored preferences load.
  const librarySettingsResolved =
    libraryIdNum === undefined ||
    librarySettingsQuery.isSuccess ||
    librarySettingsQuery.isError;
  const settingsResolved = librarySettingsResolved && pageSizeResolved;

  // Group languages by base subtag for the filter dropdown.
  // If a library has both "en" and "en-US", show only "English" (the bare "en" subsumes variants).
  // If it has "en-US" and "en-GB" (but no bare "en"), show them separately.
  const languageOptions = useMemo(() => {
    const rawLanguages = languagesQuery.data ?? [];
    if (rawLanguages.length < 2) return [];

    // Group tags by their base language subtag
    const groups = new Map<string, string[]>();
    for (const tag of rawLanguages) {
      const base = tag.split("-")[0];
      const existing = groups.get(base) ?? [];
      existing.push(tag);
      groups.set(base, existing);
    }

    const options: { value: string; label: string }[] = [];
    for (const [base, tags] of groups) {
      if (tags.includes(base)) {
        // Bare base tag exists — collapse all variants under it
        const label = getLanguageName(base) ?? base;
        options.push({ value: base, label });
      } else {
        // No bare base tag — show each variant separately
        for (const tag of tags) {
          const label = getLanguageName(tag) ?? tag;
          options.push({ value: tag, label });
        }
      }
    }

    return options.sort((a, b) => a.label.localeCompare(b.label));
  }, [languagesQuery.data]);

  // State for genre/tag search inputs
  const [genreSearchInput, setGenreSearchInput] = useState("");
  const [tagSearchInput, setTagSearchInput] = useState("");
  const debouncedGenreSearch = useDebounce(genreSearchInput, 300);
  const debouncedTagSearch = useDebounce(tagSearchInput, 300);

  // Fetch genres and tags for the filter dropdowns
  const genresQuery = useGenresList({
    library_id: libraryId ? parseInt(libraryId, 10) : undefined,
    limit: 50,
    search: debouncedGenreSearch || undefined,
  });
  // The tag picker can narrow to one of the library's tag namespaces. Like
  // the picker's search text, the scope only narrows its options and changes
  // no results, so it stays out of the URL.
  const tagNamespaces = libraryQuery.data?.tag_namespaces ?? NO_NAMESPACES;
  const [chosenTagScope, setTagScope] = useState<TagScope>(ALL_TAGS_SCOPE);
  // A namespace chosen in another library falls back to every tag.
  const tagScope =
    chosenTagScope.kind === "namespace" &&
    !tagNamespaces.includes(chosenTagScope.namespace)
      ? ALL_TAGS_SCOPE
      : chosenTagScope;
  const tagsQuery = useTagsList({
    library_id: libraryId ? parseInt(libraryId, 10) : undefined,
    limit: 50,
    search: debouncedTagSearch || undefined,
    ...(tagNamespaces.length > 0 ? tagScopeParams(tagScope) : {}),
  });

  const genres = useMemo(
    () => genresQuery.data?.items ?? [],
    [genresQuery.data?.items],
  );
  const tags = useMemo(
    () => tagsQuery.data?.items ?? [],
    [tagsQuery.data?.items],
  );

  // Cache genre/tag objects so selected items persist across searches
  const [genreCache, setGenreCache] = useState<Map<number, Genre>>(new Map());
  const [tagCache, setTagCache] = useState<Map<number, Tag>>(new Map());

  // Update cache when genres load
  useEffect(() => {
    if (genres.length > 0) {
      setGenreCache((prev) => {
        const next = new Map(prev);
        genres.forEach((g) => next.set(g.id, g));
        return next;
      });
    }
  }, [genres]);

  // Update cache when tags load
  useEffect(() => {
    if (tags.length > 0) {
      setTagCache((prev) => {
        const next = new Map(prev);
        tags.forEach((t) => next.set(t.id, t));
        return next;
      });
    }
  }, [tags]);

  // The dropdowns list only the first page of matches, so a selection
  // outside it (a long list, or a tag or genre link on a book page) is fetched
  // by id. The cache still answers first, so a pick shows its chip at once.
  const selectedGenreQueries = useGenresByIds(selectedGenreIds);
  const selectedTagQueries = useTagsByIds(selectedTagIds);
  const selectedGenres = selectedFilters(
    selectedGenreIds,
    genreCache,
    selectedGenreQueries,
    "genre",
  );
  const selectedTags = selectedFilters(
    selectedTagIds,
    tagCache,
    selectedTagQueries,
    "tag",
  );

  const seriesId = seriesIdParam ? parseInt(seriesIdParam, 10) : undefined;

  // Filters edit the URL through updateFilters, which builds on any change
  // still on its way, so fast clicks don't drop one another. Each filter
  // change goes back to the first page.
  const updateFilters = (update: (params: URLSearchParams) => void) =>
    updateSearchParams((params) => {
      update(params);
      resetPaging(params);
    });

  // Adds id to the comma-separated list in key, or takes it out.
  const toggleListParam = (
    params: URLSearchParams,
    key: string,
    id: string,
  ) => {
    const ids = (params.get(key) ?? "").split(",").filter(Boolean);
    const next = ids.includes(id) ? ids.filter((v) => v !== id) : [...ids, id];
    if (next.length > 0) params.set(key, next.join(","));
    else params.delete(key);
  };

  const toggleFileType = (fileType: string) =>
    updateFilters((params) => toggleListParam(params, "file_types", fileType));

  const toggleGenreFilter = (genreId: number) =>
    updateFilters((params) =>
      toggleListParam(params, "genre_ids", String(genreId)),
    );

  const toggleTagFilter = (tagId: number) =>
    updateFilters((params) =>
      toggleListParam(params, "tag_ids", String(tagId)),
    );

  // "all" or empty clears a single-value filter.
  const setSingleFilter = (key: string, value: string) =>
    updateFilters((params) => {
      if (value && value !== "all") params.set(key, value);
      else params.delete(key);
    });

  const setLanguageFilter = (value: string) =>
    setSingleFilter("language", value);

  const setReviewedFilter = (value: string) =>
    setSingleFilter("reviewed_filter", value);

  const toggleReadingStatus = (status: ReadingStatusFilter) =>
    updateFilters((params) => toggleReadingStatusParam(params, status));

  const setRatingRange = (min: number | undefined, max: number | undefined) =>
    updateFilters((params) => setRatingRangeParams(params, min, max));

  const clearAllFilters = () =>
    updateFilters((params) => {
      writeReadingFilters(params, { statuses: [] });
      params.delete("file_types");
      params.delete("genre_ids");
      params.delete("tag_ids");
      params.delete("language");
      params.delete("reviewed_filter");
    });

  const handleSaveSortAsDefault = () => {
    if (libraryIdNum === undefined) return;
    const serialized = serializeSortSpec(effectiveSort);
    updateLibrarySettings.mutate(
      { sort_spec: serialized || null },
      {
        onError: (error) =>
          toastRequestError(error, "Failed to save the default sort"),
        // The saved sort is the default now, so the URL drops it, unless
        // the sort changed while saving.
        onSuccess: () =>
          updateSearchParams((params) => {
            if (params.get("sort") === serialized) params.delete("sort");
          }),
      },
    );
  };

  const applySortLevels = (next: readonly SortLevel[]) =>
    updateSearchParams((params) => {
      const serialized = serializeSortSpec(next);
      if (serialized && !sortSpecsEqual(next, defaultSort)) {
        params.set("sort", serialized);
      } else {
        params.delete("sort");
      }
      resetPaging(params);
    });

  const hasActiveFilters =
    readingFiltersActive ||
    selectedFileTypes.length > 0 ||
    selectedGenreIds.length > 0 ||
    selectedTagIds.length > 0 ||
    Boolean(languageParam) ||
    Boolean(reviewedFilterParam && reviewedFilterParam !== "all");

  // Build query with search and file types
  const booksQueryParams: Parameters<typeof useBooks>[0] = {
    limit: itemsPerPage,
    offset,
    library_id: libraryId ? parseInt(libraryId, 10) : undefined,
    series_id: seriesId,
    ...readingFilterQuery(readingFilters),
    ...(currentlyReading && { reading_status: ["currently_reading"] }),
  };

  // Add search if present
  if (searchQuery) {
    booksQueryParams.search = searchQuery;
  }

  // Add file types if present
  if (selectedFileTypes.length > 0) {
    booksQueryParams.file_types = selectedFileTypes;
  }

  // Add genre IDs if present
  if (selectedGenreIds.length > 0) {
    booksQueryParams.genre_ids = selectedGenreIds;
  }

  // Add tag IDs if present
  if (selectedTagIds.length > 0) {
    booksQueryParams.tag_ids = selectedTagIds;
  }

  // Add language filter if present
  if (languageParam) {
    booksQueryParams.language = languageParam;
  }

  // Add reviewed filter if present
  if (reviewedFilterParam && reviewedFilterParam !== "all") {
    booksQueryParams.reviewed_filter = reviewedFilterParam as ReviewedFilter;
  }

  // Sort: serialize only the effective (possibly resolved-from-default) sort.
  // Always sending a sort query param makes server-side sort explicit and deterministic.
  const serializedSort = serializeSortSpec(effectiveSort);
  if (serializedSort) {
    booksQueryParams.sort = serializedSort;
  }

  const booksQuery = useBooks(booksQueryParams, {
    enabled: settingsResolved,
  });

  // Track the filter state that produced the currently displayed data
  // We use a stringified version of all filter params for comparison
  const currentFilterKey = JSON.stringify({
    search: searchQuery,
    fileTypes: selectedFileTypes,
    genreIds: selectedGenreIds,
    tagIds: selectedTagIds,
    language: languageParam,
    reviewedFilter: reviewedFilterParam,
    reading: readingFilters,
    sort: sortParam,
  });
  const [confirmedFilterKey, setConfirmedFilterKey] = useState<string | null>(
    null,
  );

  // Track whether the confirmed query had any filters applied
  const [confirmedHasFilters, setConfirmedHasFilters] = useState(false);

  // A failed query settles the filters too, so the gallery shows its error
  // instead of a spinner that waits for a success.
  const booksSettled = booksQuery.isSuccess || booksQuery.isError;
  useEffect(() => {
    if (booksSettled && !booksQuery.isFetching) {
      setConfirmedFilterKey(currentFilterKey);
      setConfirmedHasFilters(
        searchQuery !== "" ||
          readingFiltersActive ||
          selectedFileTypes.length > 0 ||
          selectedGenreIds.length > 0 ||
          selectedTagIds.length > 0 ||
          languageParam !== "" ||
          (reviewedFilterParam !== "" && reviewedFilterParam !== "all"),
      );
    }
  }, [
    booksSettled,
    booksQuery.isFetching,
    currentFilterKey,
    searchQuery,
    readingFiltersActive,
    selectedFileTypes.length,
    selectedGenreIds.length,
    selectedTagIds.length,
    languageParam,
    reviewedFilterParam,
    sortParam,
  ]);

  // Data is stale if filters changed but query hasn't completed yet
  const isStaleData =
    confirmedFilterKey !== null && currentFilterKey !== confirmedFilterKey;

  const coverAspectRatio = libraryQuery.data?.cover_aspect_ratio ?? "book";

  const seriesQuery = useSeries(seriesId, {
    enabled: Boolean(seriesId),
  });

  const pageBookIds = useMemo(
    () => booksQuery.data?.items?.map((b) => b.id) ?? [],
    [booksQuery.data?.items],
  );

  const renderBookItem = (book: Book) => (
    <SelectableBookItem
      book={book}
      coverAspectRatio={coverAspectRatio}
      key={book.id}
      libraryId={libraryId!}
      pageBookIds={pageBookIds}
      seriesId={seriesId}
      showLastRead={currentlyReading}
    />
  );

  return (
    <LibraryLayout>
      {seriesQuery.data && seriesId && (
        <div className="mb-6">
          <h1 className="text-2xl font-semibold mb-1">
            {seriesQuery.data.name}
          </h1>
          {seriesQuery.data.description && (
            <p className="text-sm text-muted-foreground mb-2">
              {seriesQuery.data.description}
            </p>
          )}
        </div>
      )}

      {scan.scanning && <LibraryScanHeader scan={scan} />}

      {!currentlyReading && !seriesId && libraryIdNum !== undefined && (
        <>
          <UnopenedFilesNotice libraryId={libraryIdNum} />
          <SkippedFilesNotice libraryId={libraryIdNum} />
        </>
      )}

      {/* Search and Filters */}
      <div className="mb-6 space-y-4">
        <div className="flex flex-wrap items-center gap-3">
          <SearchInput
            initialValue={searchQuery}
            label="Search books"
            onDebouncedChange={setSearchQuery}
            placeholder="Search books..."
          />
          <FilterSheet
            fileTypeOptions={FILE_TYPE_OPTIONS}
            genreSearchInput={genreSearchInput}
            genres={genres}
            genresLoading={genresQuery.isLoading}
            genresQuery={genresQuery}
            genresSearchPending={
              genreSearchInput !== debouncedGenreSearch ||
              genresQuery.isPlaceholderData
            }
            hasActiveFilters={hasActiveFilters}
            hideReadingStatus={currentlyReading}
            languageOptions={languageOptions}
            languageParam={languageParam}
            onClearAll={clearAllFilters}
            onGenreSearchChange={setGenreSearchInput}
            onLanguageChange={setLanguageFilter}
            onRatingChange={setRatingRange}
            onReviewedFilterChange={setReviewedFilter}
            onTagScopeChange={setTagScope}
            onTagSearchChange={setTagSearchInput}
            onToggleFileType={toggleFileType}
            onToggleGenre={toggleGenreFilter}
            onToggleReadingStatus={toggleReadingStatus}
            onToggleTag={toggleTagFilter}
            reading={readingFilters}
            reviewedFilter={reviewedFilterParam}
            selectedFileTypes={selectedFileTypes}
            selectedGenreIds={selectedGenreIds}
            selectedGenres={selectedGenres}
            selectedTagIds={selectedTagIds}
            selectedTags={selectedTags}
            tagNamespaces={tagNamespaces}
            tagScope={tagScope}
            tagSearchInput={tagSearchInput}
            tags={tags}
            tagsLoading={tagsQuery.isLoading}
            tagsQuery={tagsQuery}
            tagsSearchPending={
              tagSearchInput !== debouncedTagSearch ||
              tagsQuery.isPlaceholderData
            }
          />
          <SortSheet
            fieldLabels={SORT_FIELD_LABELS}
            fields={SORT_FIELDS}
            isDirty={isSortDirty}
            isSaving={updateLibrarySettings.isPending}
            levels={effectiveSort}
            onChange={(next) => applySortLevels(next)}
            onSaveAsDefault={
              currentlyReading ? undefined : handleSaveSortAsDefault
            }
            trigger={<SortButton isDirty={isSortDirty} />}
          />
          <div className="hidden sm:flex">
            <SizePopover
              effectiveSize={effectiveSize}
              isSaving={isSavingSize}
              onChange={applyGallerySize}
              onSaveAsDefault={saveSizeAsDefault}
              savedSize={savedSize}
              trigger={<SizeButton isDirty={isSizeDirty} />}
            />
          </div>
          <div className="flex-1" />
          {!currentlyReading && libraryIdNum !== undefined && (
            <AddBooksButton libraryId={libraryIdNum} />
          )}
          {!currentlyReading && libraryIdNum !== undefined && (
            <LibraryActionsMenu
              libraryId={libraryIdNum}
              libraryName={libraryQuery.data?.name}
            />
          )}
          {isSelectionMode ? (
            <Button onClick={exitSelectionMode} size="sm" variant="outline">
              Cancel
            </Button>
          ) : (
            <Button onClick={enterSelectionMode} size="sm" variant="outline">
              <CheckSquare className="h-4 w-4" />
              Select
            </Button>
          )}
        </div>
        <ActiveFilterChips
          hasActiveFilters={hasActiveFilters}
          languageParam={languageParam}
          onClearAll={clearAllFilters}
          onClearLanguage={() => setLanguageFilter("all")}
          onClearRating={() => setRatingRange(undefined, undefined)}
          onClearReviewedFilter={() => setReviewedFilter("all")}
          onToggleFileType={toggleFileType}
          onToggleGenre={toggleGenreFilter}
          onToggleReadingStatus={toggleReadingStatus}
          onToggleTag={toggleTagFilter}
          reading={readingFilters}
          reviewedFilter={reviewedFilterParam}
          selectedFileTypes={selectedFileTypes}
          selectedGenres={selectedGenres}
          selectedTags={selectedTags}
        />
        <SortedByChips
          fieldLabels={SORT_FIELD_LABELS}
          levels={isSortDirty ? effectiveSort : []}
          onRemoveLevel={(index) => {
            const next = effectiveSort.filter((_, i) => i !== index);
            applySortLevels(next);
          }}
          onReset={() => updateSearchParams((params) => params.delete("sort"))}
        />
      </div>

      {!settingsResolved ? (
        <div className="flex min-h-[300px] items-center justify-center">
          <LoadingSpinner />
        </div>
      ) : (
        <Gallery
          columns={columns}
          currentPage={currentPage}
          emptyState={
            confirmedHasFilters ? (
              <NoMatchesState itemLabel="books" />
            ) : scan.scanning ? (
              <EmptyState
                description="Books show up here as the scan imports them."
                icon={BookIcon}
                title="Looking for books"
              />
            ) : currentlyReading ? (
              <EmptyState
                action={
                  <Button asChild size="sm" variant="outline">
                    <Link to={`/libraries/${libraryId}`}>Browse Books</Link>
                  </Button>
                }
                description="Books you've started and haven't finished show up here, so you can pick up where you left off."
                icon={BookOpen}
                title="Nothing in progress"
              />
            ) : (
              <EmptyState
                action={
                  (canConfigureLibrary || canUpload) && (
                    <div className="flex flex-wrap justify-center gap-2">
                      {libraryIdNum !== undefined && (
                        <AddBooksButton libraryId={libraryIdNum} />
                      )}
                      {canConfigureLibrary && (
                        <Button asChild size="sm" variant="outline">
                          <Link to={`/libraries/${libraryId}/settings`}>
                            <Settings aria-hidden="true" className="h-4 w-4" />
                            Library Settings
                          </Link>
                        </Button>
                      )}
                    </div>
                  )
                }
                description="Books show up here as Shisho finds them in this library's folders. New files are picked up on the next scan."
                icon={BookIcon}
                title="No books yet"
              />
            )
          }
          // A background refetch (a reading change, an SSE event) keeps the
          // loaded items on screen. A new page or filter shows the spinner,
          // not the previous key's items kept as placeholder data.
          isLoading={
            booksQuery.isLoading || booksQuery.isPlaceholderData || isStaleData
          }
          itemLabel="books"
          itemLabelSingular="book"
          items={booksQuery.data?.items ?? []}
          itemsPerPage={itemsPerPage}
          offset={offset}
          onPageChange={goToPage}
          query={booksQuery}
          renderItem={renderBookItem}
          total={booksQuery.data?.total ?? 0}
        />
      )}
      <SelectionToolbar library={libraryQuery.data} />
      {libraryIdNum !== undefined && (
        <UploadDropTarget libraryId={libraryIdNum} />
      )}
    </LibraryLayout>
  );
};

const Home = ({ currentlyReading }: HomeProps) => {
  const { libraryId } = useParams();
  const libraryQuery = useUserLibrary(libraryId);

  usePageTitle(
    currentlyReading
      ? "Currently Reading"
      : (libraryQuery.data?.name ?? "Books"),
  );

  if (libraryQuery.data) {
    return (
      <BulkSelectionProvider>
        <HomeContent currentlyReading={currentlyReading} />
      </BulkSelectionProvider>
    );
  }

  if (isLoadFailure(libraryQuery)) {
    return (
      <LibraryLayout>
        <QueryError fallback="Failed to load library" query={libraryQuery} />
      </LibraryLayout>
    );
  }

  // A page left open for a library that was deleted, or a link to one this
  // server never had. The route already turned away a library the user
  // can't access.
  if (libraryQuery.isSuccess) {
    return (
      <LibraryLayout>
        <div className="text-center">
          <h1 className="text-2xl font-semibold mb-4">Library Not Found</h1>
          <p className="text-muted-foreground">
            The library you're looking for doesn't exist or may have been
            removed.
          </p>
        </div>
      </LibraryLayout>
    );
  }

  return (
    <LibraryLayout>
      <LoadingSpinner />
    </LibraryLayout>
  );
};

export default Home;
