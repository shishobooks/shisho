import equal from "fast-deep-equal";
import { Loader2, Settings2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";

import { SortableEntityList } from "@/components/common/SortableEntityList";
import { SortNameInput } from "@/components/common/SortNameInput";
import { ExtractSubtitleButton } from "@/components/library/ExtractSubtitleButton";
import { ReviewPanel } from "@/components/library/ReviewPanel";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DialogBody,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormDialog } from "@/components/ui/form-dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { MultiSelectCombobox } from "@/components/ui/MultiSelectCombobox";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { useUpdateBook } from "@/hooks/queries/books";
import {
  useAuthorSearch,
  useGenreItemCounts,
  useGenreSearch,
  useSeriesSearch,
  useTagItemCounts,
  useTagSearch,
  type NameWithBookCount,
} from "@/hooks/queries/entity-search";
import { useSetBookReview } from "@/hooks/queries/review";
import { useFormDialogClose } from "@/hooks/useFormDialogClose";
import { isDemoModeError, requestErrorMessage } from "@/libraries/api";
import {
  AuthorRoleWriter,
  DataSourceManual,
  FileRoleMain,
  FileTypeCBZ,
  type AuthorInput,
  type AuthorRole,
  type Book,
  type ReviewOverride,
  type SeriesInput,
} from "@/types";
import { AUTHOR_ROLES } from "@/utils/authorRoles";
import { formatCount } from "@/utils/format";
import { reviewDraftChanged } from "@/utils/review";
import { formatSeriesNumber } from "@/utils/seriesNumber";
import { forTitle } from "@/utils/sortname";

interface BookEditDialogProps {
  book: Book;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Called once a change is saved, not when the dialog closes unchanged. */
  onSaved?: () => void;
}

interface SeriesEntry {
  name: string;
  number: string;
  numberEnd: string;
  unit: "" | "volume" | "chapter"; // "" means unspecified
}

interface SeriesRangeError {
  /** The input the message is about, which is marked invalid. */
  field: "start" | "end";
  message: string;
}

function getSeriesRangeError(entry: SeriesEntry): SeriesRangeError | null {
  if (entry.number === "") {
    if (entry.numberEnd !== "" || entry.unit !== "") {
      return {
        field: "start",
        message: "Enter a start number before setting an end or unit.",
      };
    }
    return null;
  }

  const start = Number(entry.number);
  const end = Number(entry.numberEnd);
  if (!Number.isFinite(start)) {
    return { field: "start", message: "Start must be a valid number." };
  }
  if (entry.numberEnd !== "" && !Number.isFinite(end)) {
    return { field: "end", message: "End must be a valid number." };
  }
  if (entry.numberEnd !== "" && end < start) {
    return {
      field: "end",
      message: "End must be greater than or equal to the start.",
    };
  }
  return null;
}

export function BookEditDialog({
  book,
  open,
  onOpenChange,
  onSaved,
}: BookEditDialogProps) {
  const [title, setTitle] = useState(book.title);
  const [sortTitle, setSortTitle] = useState(book.sort_title || "");
  const [subtitle, setSubtitle] = useState(book.subtitle || "");
  const [description, setDescription] = useState(book.description || "");
  const [authors, setAuthors] = useState<AuthorInput[]>(
    book.authors?.map((a) => ({
      name: a.person?.name || "",
      role: a.role,
    })) || [],
  );
  const [seriesEntries, setSeriesEntries] = useState<SeriesEntry[]>(
    book.book_series?.map((bs): SeriesEntry => ({
      name: bs.series?.name || "",
      number: bs.series_number?.toString() || "",
      numberEnd: bs.series_number_end?.toString() || "",
      unit: bs.series_number_unit ?? "",
    })) || [],
  );
  const [genres, setGenres] = useState<string[]>(
    book.book_genres?.map((bg) => bg.genre?.name || "").filter(Boolean) || [],
  );

  const [tags, setTags] = useState<string[]>(
    book.book_tags?.map((bt) => bt.tag?.name || "").filter(Boolean) || [],
  );
  const [genresPending, setGenresPending] = useState(false);
  const [tagsPending, setTagsPending] = useState(false);

  const [saveError, setSaveError] = useState<string | null>(null);
  const updateBookMutation = useUpdateBook();
  const setBookReviewMutation = useSetBookReview();

  // Check if book has CBZ files (determines whether to show role selection)
  const hasCBZFiles = book.files?.some((f) => f.file_type === FileTypeCBZ);

  // Draft review override: undefined until the panel is touched, null after
  // Use automatic. The setBookReview mutation only fires on Save.
  const [draftReviewOverride, setDraftReviewOverride] = useState<
    ReviewOverride | null | undefined
  >(undefined);

  // Store initial values for change detection
  const [initialValues, setInitialValues] = useState<{
    title: string;
    sortTitle: string;
    subtitle: string;
    description: string;
    authors: AuthorInput[];
    series: SeriesEntry[];
    genres: string[];
    tags: string[];
    /** Each main file's saved override; null means "auto". */
    reviewOverrides: Array<ReviewOverride | null>;
  } | null>(null);

  // Track previous open state to detect open transitions.
  // Start with false so that if dialog starts open, we detect it as "just opened".
  const prevOpenRef = useRef(false);

  // Initialize form only when dialog opens (closed->open transition)
  // This preserves user edits when props change while dialog is open
  useEffect(() => {
    const justOpened = open && !prevOpenRef.current;
    prevOpenRef.current = open;

    // Only initialize when dialog just opened, not on every prop change
    if (!justOpened) return;

    setSaveError(null);
    const initialTitle = book.title;
    // Semantic value for state: "" when autogenerate is ON, actual value when manual
    const semanticSortTitle =
      book.sort_title_source === DataSourceManual ? book.sort_title || "" : "";
    // Effective value for comparison: what would be displayed (accounts for generated value)
    const effectiveSortTitle = book.sort_title || forTitle(initialTitle);
    const initialSubtitle = book.subtitle || "";
    const initialDescription = book.description || "";
    const initialAuthors =
      book.authors?.map((a) => ({
        name: a.person?.name || "",
        role: a.role,
      })) || [];
    const initialSeries: SeriesEntry[] =
      book.book_series?.map((bs) => ({
        name: bs.series?.name || "",
        number: bs.series_number?.toString() || "",
        numberEnd: bs.series_number_end?.toString() || "",
        unit: bs.series_number_unit ?? "",
      })) || [];
    const initialGenres =
      book.book_genres?.map((bg) => bg.genre?.name || "").filter(Boolean) || [];
    const initialTags =
      book.book_tags?.map((bt) => bt.tag?.name || "").filter(Boolean) || [];

    // Capture each main file's override (not the aggregate `reviewed`), so
    // ticking a book that is reviewed automatically still saves an override,
    // and Use automatic on a book with mixed overrides clears them all.
    const initialReviewOverrides =
      book.files
        ?.filter((f) => f.file_role === FileRoleMain)
        .map((f) => f.review_override ?? null) ?? [];

    setTitle(initialTitle);
    // Use semantic value for state (what we send to server)
    setSortTitle(semanticSortTitle);
    setSubtitle(initialSubtitle);
    setDescription(initialDescription);
    setAuthors(initialAuthors);
    setSeriesEntries(initialSeries);
    setGenres(initialGenres);
    setTags(initialTags);
    setDraftReviewOverride(undefined);

    // Store initial values for comparison (use effective sort title, not semantic)
    setInitialValues({
      title: initialTitle,
      sortTitle: effectiveSortTitle,
      subtitle: initialSubtitle,
      description: initialDescription,
      authors: initialAuthors,
      series: initialSeries.map((entry) => ({ ...entry })),
      genres: [...initialGenres].sort(),
      tags: [...initialTags].sort(),
      reviewOverrides: initialReviewOverrides,
    });
  }, [open, book]);

  // Compute hasChanges by comparing current values to initial values
  const hasChanges = useMemo(() => {
    if (!initialValues) return false;
    // For sort title, compare effective values (what would be displayed), not semantic values.
    // sortTitle="" means auto mode, so effective value is generated from title.
    const effectiveSortTitle = sortTitle || forTitle(title);
    return (
      title !== initialValues.title ||
      effectiveSortTitle !== initialValues.sortTitle ||
      subtitle !== initialValues.subtitle ||
      description !== initialValues.description ||
      !equal(authors, initialValues.authors) ||
      !equal(seriesEntries, initialValues.series) ||
      !equal([...genres].sort(), initialValues.genres) ||
      !equal([...tags].sort(), initialValues.tags) ||
      genresPending ||
      tagsPending ||
      reviewDraftChanged(draftReviewOverride, initialValues.reviewOverrides)
    );
  }, [
    title,
    sortTitle,
    subtitle,
    description,
    authors,
    seriesEntries,
    genres,
    tags,
    genresPending,
    tagsPending,
    draftReviewOverride,
    initialValues,
  ]);

  const { requestClose } = useFormDialogClose(open, onOpenChange, hasChanges);

  const handleRemoveAuthor = (index: number) => {
    setAuthors(authors.filter((_, i) => i !== index));
  };

  const handleAuthorRoleChange = (
    index: number,
    role: AuthorRole | undefined,
  ) => {
    const updated = [...authors];
    updated[index].role = role;
    setAuthors(updated);
  };

  const handleAppendAuthor = (next: AuthorInput | { __create: string }) => {
    const name = "__create" in next ? next.__create : next.name;
    if (!name.trim()) return;
    if (authors.some((a) => a.name === name)) return;
    setAuthors([...authors, { name, role: AuthorRoleWriter }]);
  };

  const handleAppendSeries = (next: SeriesEntry | { __create: string }) => {
    const name = "__create" in next ? next.__create : next.name;
    if (!name.trim()) return;
    if (seriesEntries.some((s) => s.name === name)) return;
    setSeriesEntries([
      ...seriesEntries,
      { name, number: "", numberEnd: "", unit: "" },
    ]);
  };

  const handleRemoveSeries = (index: number) => {
    setSeriesEntries(seriesEntries.filter((_, i) => i !== index));
  };

  const handleSeriesNumberChange = (index: number, value: string) => {
    const updated = [...seriesEntries];
    updated[index].number = value;
    setSeriesEntries(updated);
  };

  const handleSeriesNumberEndChange = (index: number, value: string) => {
    const updated = [...seriesEntries];
    updated[index].numberEnd = value;
    setSeriesEntries(updated);
  };

  const handleSeriesUnitChange = (
    index: number,
    unit: "" | "volume" | "chapter",
  ) => {
    const updated = [...seriesEntries];
    updated[index].unit = unit;
    setSeriesEntries(updated);
  };

  const hasInvalidSeriesRange = seriesEntries.some(
    (entry) => getSeriesRangeError(entry) !== null,
  );

  const handleSubmit = async () => {
    if (hasInvalidSeriesRange) return;
    setSaveError(null);

    const payload: {
      title?: string;
      sort_title?: string;
      subtitle?: string;
      description?: string;
      authors?: AuthorInput[];
      series?: SeriesInput[];
      genres?: string[];
      tags?: string[];
    } = {};

    // Only include changed fields
    if (title !== book.title) {
      payload.title = title;
    }
    // Compare effective sort title against initialValues.sortTitle (snapshot)
    // This is consistent with hasChanges computation and handles the case where
    // title changes affect the auto-generated sort title even when sortTitle state is ""
    const effectiveSortTitle = sortTitle || forTitle(title);
    if (effectiveSortTitle !== initialValues?.sortTitle) {
      payload.sort_title = sortTitle;
    }
    if (subtitle !== (book.subtitle || "")) {
      payload.subtitle = subtitle;
    }
    if (description !== (book.description || "")) {
      payload.description = description;
    }

    // Check if authors changed (compare name and role)
    const originalAuthors: AuthorInput[] =
      book.authors?.map((a) => ({
        name: a.person?.name || "",
        role: a.role,
      })) || [];
    if (JSON.stringify(authors) !== JSON.stringify(originalAuthors)) {
      payload.authors = authors.filter((a) => a.name.trim());
    }

    // Check if series changed
    const originalSeries: SeriesEntry[] =
      book.book_series?.map((bs): SeriesEntry => ({
        name: bs.series?.name || "",
        number: bs.series_number?.toString() || "",
        numberEnd: bs.series_number_end?.toString() || "",
        unit: bs.series_number_unit ?? "",
      })) || [];
    if (JSON.stringify(seriesEntries) !== JSON.stringify(originalSeries)) {
      payload.series = seriesEntries
        .filter((s) => s.name.trim())
        .map((s) => ({
          name: s.name,
          number: s.number !== "" ? parseFloat(s.number) : undefined,
          number_end: s.numberEnd !== "" ? parseFloat(s.numberEnd) : undefined,
          series_number_unit: s.unit !== "" ? s.unit : undefined,
        }));
    }

    // Check if genres changed
    const originalGenres =
      book.book_genres?.map((bg) => bg.genre?.name || "").filter(Boolean) || [];
    if (
      JSON.stringify([...genres].sort()) !==
      JSON.stringify([...originalGenres].sort())
    ) {
      payload.genres = genres.filter((g) => g.trim());
    }

    // Check if tags changed
    const originalTags =
      book.book_tags?.map((bt) => bt.tag?.name || "").filter(Boolean) || [];
    if (
      JSON.stringify([...tags].sort()) !==
      JSON.stringify([...originalTags].sort())
    ) {
      payload.tags = tags.filter((t) => t.trim());
    }

    const reviewChanged = reviewDraftChanged(
      draftReviewOverride,
      initialValues?.reviewOverrides ?? [],
    );

    // Only submit if something changed
    if (Object.keys(payload).length === 0 && !reviewChanged) {
      onOpenChange(false);
      return;
    }

    try {
      if (Object.keys(payload).length > 0) {
        await updateBookMutation.mutateAsync({
          id: String(book.id),
          payload,
        });
      }

      if (reviewChanged) {
        await setBookReviewMutation.mutateAsync({
          bookId: book.id,
          override: draftReviewOverride ?? null,
        });
      }
    } catch (error) {
      // checkStatus already toasted a Demo Mode rejection; keep the draft
      // open without repeating it inline.
      if (!isDemoModeError(error)) {
        setSaveError(requestErrorMessage(error, "Failed to save book"));
      }
      return;
    }
    onSaved?.();

    // Reset initial values so hasChanges becomes false, then close via effect
    // Use effective sort title (not semantic) to match hasChanges comparison
    setInitialValues({
      title,
      sortTitle: sortTitle || forTitle(title),
      subtitle,
      description,
      authors: [...authors],
      series: seriesEntries.map((entry) => ({ ...entry })),
      genres: [...genres].sort(),
      tags: [...tags].sort(),
      reviewOverrides: (initialValues?.reviewOverrides ?? []).map((saved) =>
        draftReviewOverride === undefined ? saved : draftReviewOverride,
      ),
    });
    toast.success("Book saved");
    requestClose();
  };

  return (
    <FormDialog hasChanges={hasChanges} onOpenChange={onOpenChange} open={open}>
      <DialogContent className="max-w-3xl">
        <DialogHeader>
          <DialogTitle>Edit Book</DialogTitle>
          <DialogDescription>
            Update the book's title, authors, series, genres, tags, and other
            metadata.
          </DialogDescription>
        </DialogHeader>

        <DialogBody className="space-y-6">
          {/* Title */}
          <div className="space-y-2">
            <Label htmlFor="title">Title</Label>
            <Input
              id="title"
              onChange={(e) => setTitle(e.target.value)}
              value={title}
            />
            <ExtractSubtitleButton
              onExtract={(t, s) => {
                setTitle(t);
                setSubtitle(s);
              }}
              title={title}
            />
          </div>

          {/* Sort Title */}
          <div className="space-y-2">
            <SortNameInput
              label="Sort Title"
              nameValue={title}
              onChange={setSortTitle}
              sortValue={book.sort_title}
              source={book.sort_title_source}
              type="title"
            />
          </div>

          {/* Subtitle */}
          <div className="space-y-2">
            <Label htmlFor="subtitle">Subtitle</Label>
            <Textarea
              id="subtitle"
              onChange={(e) => setSubtitle(e.target.value)}
              rows={2}
              value={subtitle}
            />
          </div>

          {/* Description */}
          <div className="space-y-2">
            <Label htmlFor="description">Description</Label>
            <Textarea
              id="description"
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Book description or summary..."
              rows={4}
              value={description}
            />
          </div>

          {/* Authors */}
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <Label id="book-authors-label">Authors</Label>
              {authors.length > 1 && (
                <Button
                  className="text-xs font-normal text-muted-foreground hover:text-destructive hover:no-underline"
                  onClick={() => setAuthors([])}
                  variant="link"
                >
                  Clear all
                </Button>
              )}
            </div>
            <SortableEntityList<AuthorInput>
              comboboxProps={{
                // Author options carry an extra `id` field (see useAuthorSearch);
                // use it as the option key when present, fall back to name.
                getOptionKey: (p) =>
                  (p as AuthorInput & { id?: number }).id ?? p.name,
                getOptionLabel: (p) => p.name,
                getOptionDescription: (p) => {
                  const c = (
                    p as AuthorInput & { authored_book_count?: number }
                  ).authored_book_count;
                  return c != null ? formatCount(c, "book") : undefined;
                },
                hook: function useAuthorOptions(q) {
                  return useAuthorSearch(book.library_id, open, q);
                },
                label: "Author",
                labelId: "book-authors-label",
              }}
              items={authors}
              onAppend={handleAppendAuthor}
              onRemove={handleRemoveAuthor}
              onReorder={setAuthors}
              renderExtras={
                hasCBZFiles
                  ? (author, idx) => (
                      <div className="w-36">
                        <Select
                          onValueChange={(value) =>
                            handleAuthorRoleChange(
                              idx,
                              value === "none"
                                ? undefined
                                : (value as AuthorRole),
                            )
                          }
                          value={author.role || "none"}
                        >
                          <SelectTrigger
                            aria-label={`Role for ${author.name}`}
                            className="cursor-pointer"
                          >
                            <SelectValue placeholder="Role" />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem className="cursor-pointer" value="none">
                              No role
                            </SelectItem>
                            {AUTHOR_ROLES.map((role) => (
                              <SelectItem
                                className="cursor-pointer"
                                key={role.value}
                                value={role.value}
                              >
                                {role.label}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                    )
                  : undefined
              }
            />
          </div>

          {/* Series */}
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <Label id="book-series-label">Series</Label>
              {seriesEntries.length > 1 && (
                <Button
                  className="text-xs font-normal text-muted-foreground hover:text-destructive hover:no-underline"
                  onClick={() => setSeriesEntries([])}
                  variant="link"
                >
                  Clear all
                </Button>
              )}
            </div>
            <SortableEntityList<SeriesEntry>
              comboboxProps={{
                getOptionKey: (s) => s.name,
                getOptionLabel: (s) => s.name,
                getOptionDescription: (s) => {
                  const c = (s as SeriesEntry & { book_count?: number })
                    .book_count;
                  return c != null ? formatCount(c, "book") : undefined;
                },
                hook: function useSeriesOptions(q) {
                  const result = useSeriesSearch(book.library_id, open, q);
                  return result as {
                    data?: SeriesEntry[];
                    isLoading: boolean;
                    isPlaceholderData: boolean;
                    isError: boolean;
                  };
                },
                label: "Series",
                labelId: "book-series-label",
              }}
              items={seriesEntries}
              onAppend={handleAppendSeries}
              onRemove={handleRemoveSeries}
              onReorder={setSeriesEntries}
              renderExtras={(entry, idx) => {
                const showSummary =
                  entry.number !== "" &&
                  (entry.numberEnd !== "" ||
                    (hasCBZFiles && entry.unit !== ""));
                const parsedNumber = parseFloat(entry.number);
                const parsedEnd =
                  entry.numberEnd === ""
                    ? undefined
                    : parseFloat(entry.numberEnd);
                const rangeError = getSeriesRangeError(entry);
                const rangeErrorId = `series-number-error-${idx}`;
                const startInvalid = rangeError?.field === "start";
                const endInvalid = rangeError?.field === "end";
                const summary = Number.isFinite(parsedNumber)
                  ? formatSeriesNumber(
                      parsedNumber,
                      Number.isFinite(parsedEnd) ? parsedEnd : undefined,
                      entry.unit || null,
                      hasCBZFiles ? "cbz" : null,
                    )
                  : "";

                return (
                  <>
                    <Input
                      aria-describedby={startInvalid ? rangeErrorId : undefined}
                      aria-invalid={startInvalid ? true : undefined}
                      aria-label={`Series number for ${entry.name}`}
                      className="w-16 sm:w-24"
                      onChange={(e) =>
                        handleSeriesNumberChange(idx, e.target.value)
                      }
                      placeholder="#"
                      step="any"
                      type="number"
                      value={entry.number}
                    />
                    {/* The range error's copy outside the popover, so Start
                        and End can point at it while the popover is closed. */}
                    {rangeError && (
                      <span className="sr-only" id={rangeErrorId} role="alert">
                        {rangeError.message}
                      </span>
                    )}
                    {showSummary && summary && (
                      <Badge
                        className="max-w-20 sm:max-w-28"
                        variant="secondary"
                      >
                        <span className="truncate" title={summary}>
                          {summary}
                        </span>
                      </Badge>
                    )}
                    <Popover modal>
                      <PopoverTrigger asChild>
                        <Button
                          aria-label={`Advanced settings for ${entry.name}`}
                          size="icon"
                          title="Advanced series settings"
                          type="button"
                          variant="ghost"
                        >
                          <Settings2 className="h-4 w-4" />
                        </Button>
                      </PopoverTrigger>
                      <PopoverContent align="end" className="w-64 space-y-4">
                        <div className="space-y-2">
                          <Label htmlFor={`series-number-end-${idx}`}>
                            End
                          </Label>
                          <Input
                            aria-describedby={
                              endInvalid ? rangeErrorId : undefined
                            }
                            aria-invalid={endInvalid ? true : undefined}
                            id={`series-number-end-${idx}`}
                            onChange={(e) =>
                              handleSeriesNumberEndChange(idx, e.target.value)
                            }
                            placeholder="#"
                            step="any"
                            type="number"
                            value={entry.numberEnd}
                          />
                          {rangeError && (
                            // No id: the copy beside Start holds it. The
                            // modal popover hides that copy while open, so
                            // this one is announced instead.
                            <p
                              className="text-xs text-destructive"
                              role="alert"
                            >
                              {rangeError.message}
                            </p>
                          )}
                        </div>
                        {hasCBZFiles && (
                          <div className="space-y-2">
                            <Label htmlFor={`series-number-unit-${idx}`}>
                              Unit
                            </Label>
                            <Select
                              onValueChange={(value) =>
                                handleSeriesUnitChange(
                                  idx,
                                  value === "unspecified"
                                    ? ""
                                    : (value as "volume" | "chapter"),
                                )
                              }
                              value={
                                entry.unit === "" ? "unspecified" : entry.unit
                              }
                            >
                              <SelectTrigger
                                className="cursor-pointer"
                                disabled={
                                  entry.number === "" && entry.unit === ""
                                }
                                id={`series-number-unit-${idx}`}
                              >
                                <SelectValue placeholder="Unit" />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem
                                  className="cursor-pointer"
                                  value="unspecified"
                                >
                                  Unspecified
                                </SelectItem>
                                <SelectItem
                                  className="cursor-pointer"
                                  value="volume"
                                >
                                  Volume
                                </SelectItem>
                                <SelectItem
                                  className="cursor-pointer"
                                  value="chapter"
                                >
                                  Chapter
                                </SelectItem>
                              </SelectContent>
                            </Select>
                          </div>
                        )}
                      </PopoverContent>
                    </Popover>
                  </>
                );
              }}
            />
          </div>

          {/* Genres */}
          <div className="space-y-2">
            <Label id="book-genres-label">Genres</Label>
            <MultiSelectCombobox<NameWithBookCount>
              getOptionCount={(g) => g.book_count}
              getOptionDescription={(g) => formatCount(g.book_count, "book")}
              getOptionLabel={(g) => g.name}
              hook={function useGenreOptions(q) {
                return useGenreSearch(book.library_id, open, q);
              }}
              label="Genre"
              labelId="book-genres-label"
              onChange={setGenres}
              onPendingChange={setGenresPending}
              placeholder="Add genres..."
              useSelectedItemCounts={function useGenreCounts(v) {
                return useGenreItemCounts(book.library_id, v);
              }}
              values={genres}
            />
          </div>

          {/* Tags */}
          <div className="space-y-2">
            <Label id="book-tags-label">Tags</Label>
            <MultiSelectCombobox<NameWithBookCount>
              getOptionCount={(t) => t.book_count}
              getOptionDescription={(t) => formatCount(t.book_count, "book")}
              getOptionLabel={(t) => t.name}
              hook={function useTagOptions(q) {
                return useTagSearch(book.library_id, open, q);
              }}
              label="Tag"
              labelId="book-tags-label"
              onChange={setTags}
              onPendingChange={setTagsPending}
              placeholder="Add tags..."
              useSelectedItemCounts={function useTagCounts(v) {
                return useTagItemCounts(book.library_id, v);
              }}
              values={tags}
            />
          </div>

          {/* Review Panel: controlled, deferred to the Save button. */}
          <ReviewPanel
            book={book}
            draft={draftReviewOverride}
            files={book.files ?? []}
            isPending={setBookReviewMutation.isPending}
            onChange={(override) => setDraftReviewOverride(override)}
          />
        </DialogBody>

        {saveError && (
          <p
            className="shrink-0 border-t border-destructive/20 bg-destructive/10 px-5 py-3 text-sm text-destructive"
            role="alert"
          >
            {saveError}
          </p>
        )}

        <DialogFooter>
          <DialogClose asChild>
            <Button size="sm" variant="outline">
              Cancel
            </Button>
          </DialogClose>
          <Button
            disabled={
              updateBookMutation.isPending ||
              setBookReviewMutation.isPending ||
              hasInvalidSeriesRange ||
              genresPending ||
              tagsPending
            }
            onClick={handleSubmit}
            size="sm"
          >
            {(updateBookMutation.isPending ||
              setBookReviewMutation.isPending ||
              genresPending ||
              tagsPending) && (
              <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
            )}
            Save Changes
          </Button>
        </DialogFooter>
      </DialogContent>
    </FormDialog>
  );
}
