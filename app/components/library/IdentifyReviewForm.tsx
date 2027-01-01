import equal from "fast-deep-equal";
import {
  ArrowLeft,
  ChevronDown,
  ChevronUp,
  Copy,
  ExternalLink,
  Loader2,
  Maximize2,
  RefreshCcw,
  X,
} from "lucide-react";
import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type Dispatch,
  type SetStateAction,
} from "react";
import { toast } from "sonner";

import { EntityCombobox } from "@/components/common/EntityCombobox";
import FactsLine from "@/components/common/FactsLine";
import { IdentifierEditor } from "@/components/common/IdentifierEditor";
import { SortableEntityList } from "@/components/common/SortableEntityList";
import { StatusBadge } from "@/components/common/StatusBadge";
import WordCount from "@/components/common/WordCount";
import CoverImage from "@/components/library/CoverImage";
import CoverViewer from "@/components/library/CoverViewer";
import { ExtractSubtitleButton } from "@/components/library/ExtractSubtitleButton";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { MultiSelectCombobox } from "@/components/ui/MultiSelectCombobox";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { getLanguageName } from "@/constants/languages";
import {
  useGenreItemCounts,
  useGenreSearch,
  usePeopleSearch,
  usePublisherSearch,
  useSeriesSearch,
  useTagItemCounts,
  useTagSearch,
  type NameOption,
  type NameWithBookCount,
  type NameWithFileCount,
} from "@/hooks/queries/entity-search";
import {
  usePluginApply,
  usePluginIdentifierTypes,
  type PluginSearchResult,
} from "@/hooks/queries/plugins";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import { AuthorRoleWriter, FileTypeCBZ, type Book } from "@/types";
import { AUTHOR_ROLES, formatAuthorCredits } from "@/utils/authorRoles";
import { isAudiobookFileType } from "@/utils/fileTypes";
import {
  fileTypeLabel,
  formatCount,
  formatDuration,
  formatMetadataFieldLabel,
  formatPageCount,
} from "@/utils/format";
import { hasAnyCBZFile } from "@/utils/hasAnyCBZFile";
import { pageThumbnailSize } from "@/utils/pageUrl";
import { formatSeriesNumber } from "@/utils/seriesNumber";

import { aggregateDecisions, defaultDecision } from "./identify-decisions";
import {
  authorsEqual,
  BOOK_FIELDS,
  bookFieldSources,
  coverChoice,
  coverPageOf,
  coverSources,
  currentValues,
  fieldDisabledFor,
  FILE_FIELDS,
  findFile,
  identifyApplyPayload,
  identifyDefaults,
  initialDecisionsFor,
  initialFieldStatuses,
  orderedNamesEqual,
  seriesEntriesEqual,
  validateSeriesEntries,
  type AuthorEntry,
  type FieldKey,
  type IdentifyDraft,
  type SeriesEntry,
} from "./identify-review";
import {
  identifierSetsEqual,
  type FieldStatus,
  type IdentifierEntry,
} from "./identify-utils";
import { IdentifySectionBanner } from "./IdentifySectionBanner";
import { LanguageCombobox } from "./LanguageCombobox";

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

interface IdentifyReviewFormProps {
  result: PluginSearchResult;
  book: Book;
  fileId?: number;
  onBack: () => void;
  onClose: () => void;
  onHasChangesChange?: (hasChanges: boolean) => void;
  /** In a dialog, as from a Book's page, or in a page, as an Upload's
   *  matches are. */
  layout?: "dialog" | "page";
  /** Starts with every Book field unchecked, for a File that only changes
   *  its own fields by default. */
  bookFieldsOff?: boolean;
  /** Where the review starts, as the user left it before. */
  draft?: IdentifyDraft;
  /**
   * Whether the draft is one the user kept, as an Upload's accepted choice,
   * so leaving it as it is loses nothing.
   */
  draftKept?: boolean;
  /** Told the review's values and checked rows as they change, and
   *  undefined once they're back to where the review started. */
  onDraftChange?: (draft: IdentifyDraft | undefined) => void;
  /** Called once applied, instead of onClose. */
  onApplied?: () => void;
  /** Told when applying starts and ends. */
  onApplyingChange?: (applying: boolean) => void;
  /**
   * Applies the review in place of the server, as an Upload keeps it for a
   * Book not added yet. A rejection keeps the review open.
   */
  onApply?: (draft: IdentifyDraft) => Promise<void>;
  /** Says which File this is, in place of the count of the Book's Files. */
  fileCaption?: React.ReactNode;
  /** Shown under the header, as a switcher between a Book's Files. */
  aboveReview?: React.ReactNode;
  /** What the submit button says in place of "Apply", as an Upload's "Accept". */
  submitLabel?: string;
  /**
   * Whether it can be submitted when it changes nothing, as an Upload's
   * Accept, which keeps the choice of a match all the same.
   */
  allowUnchanged?: boolean;
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

/** Load natural dimensions of an image URL. See identify-cover gating notes
 * in the previous implementation: `dims` is non-null only on successful
 * load, `settled` flips true once the load attempt finishes (success OR
 * error). Callers gate the cover picker on `settled` so the default
 * selection doesn't flip after the picker mounts. */
function useImageDimensions(src: string | undefined) {
  const [state, setState] = useState<{
    dims: { w: number; h: number } | null;
    settled: boolean;
  }>(() => ({ dims: null, settled: !src }));

  useEffect(() => {
    if (!src) {
      setState({ dims: null, settled: true });
      return;
    }
    setState({ dims: null, settled: false });
    let cancelled = false;
    const img = new Image();
    img.onload = () => {
      if (!cancelled) {
        setState({
          dims: { w: img.naturalWidth, h: img.naturalHeight },
          settled: true,
        });
      }
    };
    img.onerror = () => {
      if (!cancelled) setState({ dims: null, settled: true });
    };
    img.src = src;
    return () => {
      cancelled = true;
    };
  }, [src]);

  return state;
}

// ---------------------------------------------------------------------------
// Sub-components (inline, single-use)
// ---------------------------------------------------------------------------

// The Changed filter shows a row the review proposed even once it is edited
// back to the saved value (Keep current, a removed identifier), so a row never
// disappears from under the pointer, plus any row edited while showing All.
function isProposedOrEdited(
  initial: Record<FieldKey, FieldStatus>,
  live: Record<FieldKey, FieldStatus>,
  k: FieldKey,
) {
  return initial[k] !== "unchanged" || live[k] !== "unchanged";
}

function FieldRow({
  label,
  controlId,
  labelId,
  status,
  decision,
  onDecisionChange,
  disabled,
  hidden,
  currentValue,
  inlineAction,
  children,
}: {
  label: string;
  /** The id of the row's one control, which the label then names. */
  controlId?: string;
  /** The label's own id, for a control that names itself with it. */
  labelId?: string;
  status: FieldStatus;
  decision: boolean;
  onDecisionChange: (v: boolean) => void;
  disabled?: boolean;
  /** When true the row renders nothing (used by the Changed/All filter
   * to suppress unchanged rows in "Changed" mode). */
  hidden?: boolean;
  currentValue?: React.ReactNode;
  inlineAction?: React.ReactNode;
  children: React.ReactNode;
}) {
  if (hidden) return null;
  const effectiveStatus: FieldStatus = disabled ? "unchanged" : status;
  return (
    <div
      className={cn(
        "grid grid-cols-[24px_minmax(0,1fr)] gap-3.5 border-b px-5 py-4 last:border-b-0",
        disabled && "opacity-50",
        !decision && !disabled && "opacity-60",
      )}
    >
      <div className="pt-0.5">
        <Checkbox
          aria-label={`Apply ${label}`}
          checked={decision && !disabled}
          disabled={disabled}
          onCheckedChange={(v) => onDecisionChange(v === true)}
        />
      </div>
      <div className="min-w-0 space-y-2">
        <div className="flex h-6 items-center gap-2">
          <Label
            className="text-sm font-semibold"
            htmlFor={controlId}
            id={labelId}
          >
            {label}
          </Label>
          <StatusBadge status={effectiveStatus} />
          <div className="ml-auto shrink-0">{inlineAction}</div>
        </div>
        {/* An unchecked row's controls stay usable, and editing a value
            checks the row (see editsField). */}
        <div
          aria-disabled={disabled}
          className={cn(
            "space-y-2",
            disabled && "pointer-events-none opacity-50",
          )}
          // A field the plugin may not set takes no input, from the keyboard
          // either: an edit there would never be applied.
          inert={disabled}
        >
          {children}
        </div>
        {currentValue != null && effectiveStatus !== "unchanged" && (
          <p className="text-xs text-muted-foreground/70">
            <span className="font-medium">Currently:</span>{" "}
            <span className="text-foreground/60">{currentValue}</span>
          </p>
        )}
      </div>
    </div>
  );
}

function CollapsibleCurrentText({ text }: { text: string }) {
  const [expanded, setExpanded] = useState(false);
  return (
    <div className="text-xs text-muted-foreground/70 space-y-1">
      <p className="font-medium">Currently:</p>
      <span
        className={cn(
          "block text-foreground/60 whitespace-pre-line",
          !expanded && "line-clamp-2",
        )}
      >
        {text}
      </span>
      <Button
        aria-expanded={expanded}
        className="gap-1 text-xs font-normal [&_svg]:size-3"
        onClick={() => setExpanded(!expanded)}
        variant="link"
      >
        {expanded ? (
          <>
            Show less <ChevronUp />
          </>
        ) : (
          <>
            Show full <ChevronDown />
          </>
        )}
      </Button>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Main Component
// ---------------------------------------------------------------------------

export function IdentifyReviewForm({
  result,
  book,
  fileId,
  onBack,
  onClose,
  onHasChangesChange,
  layout = "dialog",
  bookFieldsOff,
  draft,
  draftKept = false,
  onDraftChange,
  onApplyingChange,
  onApplied,
  onApply,
  fileCaption,
  aboveReview,
  submitLabel,
  allowUnchanged = false,
}: IdentifyReviewFormProps) {
  const filePageUrl = useFilePageUrl();
  // Prefixes the ids that link each FieldRow label to its control.
  const fieldId = useId();
  const file = findFile(book, fileId);
  const anyCBZ = hasAnyCBZFile(book);
  const applyMutation = usePluginApply();
  const [keeping, setKeeping] = useState(false);
  const applying = applyMutation.isPending || keeping;
  const { data: pluginIdentifierTypes } = usePluginIdentifierTypes();

  // The plugin's field settings as the search result reports them.
  const isDisabled = useMemo(() => fieldDisabledFor(result), [result]);

  // Plugin display name for the source pill in the header. The search result
  // carries it, so an Editor needs no plugin management permission to see it.
  const pluginDisplayName = result.plugin_name || result.plugin_id;

  const [filterMode, setFilterMode] = useState<"changed" | "all">("changed");

  // Map each book-level field key to its current data source on the book.
  // Used by defaultDecision to determine whether the plugin value should
  // default ON (low-priority source) or OFF (high-priority source).
  const bookFieldSource = useMemo(() => bookFieldSources(book), [book]);

  // ---- Extract current values ----
  const current = useMemo(() => currentValues(book, file), [book, file]);
  const {
    authors: currentAuthors,
    narrators: currentNarrators,
    series: currentSeriesEntries,
    genres: currentGenres,
    tags: currentTags,
    identifiers: currentIdentifiers,
  } = current;

  // ---- Compute smart merge defaults ----
  const defaults = useMemo(
    () => identifyDefaults(book, file, result, current),
    [book, file, result, current],
  );

  // ---- Form state (values) ----
  // A draft the user left starts the review where they left it.
  const [title, setTitle] = useState(draft?.title ?? defaults.title.value);
  const [subtitle, setSubtitle] = useState(
    draft?.subtitle ?? defaults.subtitle.value,
  );
  const [description, setDescription] = useState(
    draft?.description ?? defaults.description.value,
  );
  const [authors, setAuthors] = useState<AuthorEntry[]>(
    draft?.authors ?? defaults.authors.value,
  );
  const [narrators, setNarrators] = useState<string[]>(
    draft?.narrators ?? defaults.narrators.value,
  );
  const narratorItems = useMemo(
    () => narrators.map((name) => ({ name })),
    [narrators],
  );
  const [seriesEntries, setSeriesEntries] = useState<SeriesEntry[]>(
    () =>
      draft?.seriesEntries ??
      defaults.series.value.map((entry) => ({ ...entry })),
  );
  const [genres, setGenres] = useState<string[]>(
    draft?.genres ?? defaults.genres.value,
  );
  const [tags, setTags] = useState<string[]>(
    draft?.tags ?? defaults.tags.value,
  );
  const [genresPending, setGenresPending] = useState(false);
  const [tagsPending, setTagsPending] = useState(false);
  const [publisher, setPublisher] = useState(
    draft?.publisher ?? defaults.publisher.value,
  );
  const [releaseDate, setReleaseDate] = useState(
    draft?.releaseDate ?? defaults.releaseDate.value,
  );
  const [url, setUrl] = useState(draft?.url ?? defaults.url.value);
  const [language, setLanguage] = useState(
    draft?.language ?? defaults.language.value,
  );
  const [abridged, setAbridged] = useState<boolean | null>(
    draft ? draft.abridged : defaults.abridged.value,
  );
  const [identifiers, setIdentifiers] = useState<IdentifierEntry[]>(
    draft?.identifiers ?? defaults.identifiers.value,
  );

  // ---- Name field (file.Name) ----
  // Surfaced as a real per-field decision. Source attribution: `"plugin"`
  // when the saved value matches the proposal, `"user"` otherwise.
  const initialName = defaults.name.value;
  const [name, setName] = useState(draft?.name ?? initialName);

  // ---- Identifier types ----
  const availableIdentifierTypes = useMemo(
    () => [
      { id: "isbn_10", label: "ISBN-10" },
      { id: "isbn_13", label: "ISBN-13" },
      { id: "asin", label: "ASIN" },
      { id: "uuid", label: "UUID" },
      { id: "goodreads", label: "Goodreads" },
      { id: "google", label: "Google" },
      { id: "other", label: "Other" },
      ...(pluginIdentifierTypes
        ?.filter(
          (pt) =>
            ![
              "isbn_10",
              "isbn_13",
              "asin",
              "uuid",
              "goodreads",
              "google",
              "other",
            ].includes(pt.id),
        )
        .map((pt) => ({ id: pt.id, label: pt.name, pattern: pt.pattern })) ??
        []),
    ],
    [pluginIdentifierTypes],
  );

  const isCbz = file?.file_type === FileTypeCBZ;
  const isAudiobook = file != null && isAudiobookFileType(file.file_type);

  // ---- Cover state ----
  const cover = coverSources(file, result, (f, page) =>
    filePageUrl(f, page, pageThumbnailSize(144)),
  );
  const {
    newCoverPage,
    newCoverPreviewUrl,
    currentCoverUrl,
    currentCoverPage,
    isPageBasedCoverChoice,
  } = cover;
  // The covers side by side, large; a page as a large thumbnail. The
  // current cover's page is drawn as the new one is, not as the cover made
  // from it on import, so the two compare alike.
  // The button that opened it, while it's open.
  const [comparingCovers, setComparingCovers] = useState<HTMLElement | null>(
    null,
  );
  const newCoverLargeUrl =
    file && isPageBasedCoverChoice && newCoverPage != null
      ? filePageUrl(file, newCoverPage, pageThumbnailSize(1024))
      : newCoverPreviewUrl;
  const currentCoverDrawnPage = isPageBasedCoverChoice
    ? coverPageOf(file)
    : undefined;
  const currentCoverIsPage = currentCoverDrawnPage !== undefined;
  const currentCoverLargeUrl =
    file && currentCoverDrawnPage !== undefined
      ? filePageUrl(file, currentCoverDrawnPage, pageThumbnailSize(1024))
      : currentCoverUrl;
  const currentCover = useImageDimensions(
    isPageBasedCoverChoice ? undefined : currentCoverUrl,
  );
  const newCover = useImageDimensions(
    isPageBasedCoverChoice ? undefined : newCoverPreviewUrl,
  );
  const currentCoverDims = currentCover.dims;
  const newCoverDims = newCover.dims;
  const {
    hasCoverChoice,
    preferCurrentCover,
    defaultCoverSelection,
    coverStatus: initialCoverStatus,
  } = coverChoice(cover, currentCover, newCover, isDisabled("cover"));
  // Until both covers have loaded, a URL cover may still turn out to be a
  // proposed change.
  const coverPending =
    !isDisabled("cover") &&
    !isPageBasedCoverChoice &&
    !!newCoverPreviewUrl &&
    !(newCover.settled && currentCover.settled);
  const [userCoverSelection, setUserCoverSelection] = useState<
    "current" | "new" | null
  >(draft?.coverSelection ?? null);
  const coverSelection: "current" | "new" =
    userCoverSelection ?? defaultCoverSelection;

  // ---- Initial field statuses (plugin vs saved — for default decisions) ----
  const initialFieldStatus: Record<FieldKey, FieldStatus> = useMemo(
    () => initialFieldStatuses(defaults, initialCoverStatus),
    [defaults, initialCoverStatus],
  );

  // ---- Live field statuses (form state vs saved — updates as user edits) ----
  const fieldStatus: Record<FieldKey, FieldStatus> = useMemo(() => {
    const scalarStatus = (
      saved: string | undefined | null,
      current: string,
    ): FieldStatus => {
      const s = saved?.trim() ?? "";
      const c = current.trim();
      if (!s && c) return "new";
      if (s === c) return "unchanged";
      return "changed";
    };

    const seriesMatch = seriesEntriesEqual(currentSeriesEntries, seriesEntries);
    const seriesStatus: FieldStatus = seriesMatch
      ? "unchanged"
      : currentSeriesEntries.length === 0 && seriesEntries.length > 0
        ? "new"
        : "changed";

    const arrayStatus = (saved: string[], current: string[]): FieldStatus => {
      if (saved.length === 0 && current.length > 0) return "new";
      const s = [...saved].sort();
      const c = [...current].sort();
      if (s.length === c.length && s.every((v, i) => v === c[i]))
        return "unchanged";
      return "changed";
    };

    const authorsStatus = (): FieldStatus => {
      if (currentAuthors.length === 0 && authors.length > 0) return "new";
      if (authorsEqual(currentAuthors, authors)) return "unchanged";
      return "changed";
    };

    const narratorsStatus = (): FieldStatus => {
      if (currentNarrators.length === 0 && narrators.length > 0) return "new";
      return orderedNamesEqual(currentNarrators, narrators)
        ? "unchanged"
        : "changed";
    };

    const abridgedStatus = (): FieldStatus => {
      const saved = file?.abridged ?? null;
      if (saved === null && abridged !== null) return "new";
      if (saved === abridged) return "unchanged";
      return "changed";
    };

    const identifiersStatus = (): FieldStatus => {
      if (currentIdentifiers.length === 0 && identifiers.length > 0)
        return "new";
      return identifierSetsEqual(currentIdentifiers, identifiers)
        ? "unchanged"
        : "changed";
    };

    // Picking the page that is already the cover changes nothing; the server
    // skips it too.
    const samePageCover = isPageBasedCoverChoice && preferCurrentCover;
    const coverStatus: FieldStatus =
      hasCoverChoice && coverSelection === "new" && !samePageCover
        ? currentCoverUrl
          ? "changed"
          : "new"
        : "unchanged";

    return {
      title: scalarStatus(book.title, title),
      subtitle: scalarStatus(book.subtitle, subtitle),
      authors: authorsStatus(),
      series: seriesStatus,
      genres: arrayStatus(currentGenres, genres),
      tags: arrayStatus(currentTags, tags),
      description: scalarStatus(book.description, description),
      cover: coverStatus,
      name: scalarStatus(file?.name, name),
      narrators: narratorsStatus(),
      publisher: scalarStatus(file?.publisher?.name, publisher),
      language: scalarStatus(file?.language, language),
      release_date: scalarStatus(
        file?.release_date ? file.release_date.split("T")[0] : undefined,
        releaseDate,
      ),
      url: scalarStatus(file?.url, url),
      identifiers: identifiersStatus(),
      abridged: abridgedStatus(),
    };
  }, [
    book,
    file,
    title,
    subtitle,
    description,
    authors,
    narrators,
    seriesEntries,
    genres,
    tags,
    publisher,
    releaseDate,
    url,
    language,
    abridged,
    identifiers,
    name,
    currentAuthors,
    currentNarrators,
    currentSeriesEntries,
    currentGenres,
    currentTags,
    currentIdentifiers,
    hasCoverChoice,
    coverSelection,
    currentCoverUrl,
    isPageBasedCoverChoice,
    preferCurrentCover,
  ]);

  // ---- Decision state ----
  const initialDecisions: Record<FieldKey, boolean> = useMemo(
    () =>
      initialDecisionsFor({
        statuses: initialFieldStatus,
        bookFieldSource,
        isDisabled,
        bookFieldsOff,
      }),
    [initialFieldStatus, bookFieldSource, isDisabled, bookFieldsOff],
  );

  const [decisions, setDecisions] = useState<Record<FieldKey, boolean>>(
    draft?.decisions ?? initialDecisions,
  );
  const seriesValidation = decisions.series
    ? validateSeriesEntries(seriesEntries)
    : undefined;
  const seriesValidationError = seriesValidation?.message;
  const isSeriesInputInvalid = (index: number, field: "start" | "end") =>
    seriesValidation?.index === index && seriesValidation.field === field;
  const titleValidationError =
    decisions.title && !title.trim() ? "Title cannot be blank" : undefined;

  const setDecision = (k: FieldKey, v: boolean) => {
    if (isDisabled(k)) return;
    setDecisions((prev) => ({ ...prev, [k]: v }));
  };

  const setSectionDecisions = (keys: FieldKey[], v: boolean) => {
    setDecisions((prev) => {
      const next = { ...prev };
      for (const k of keys) {
        if (!isDisabled(k)) next[k] = v;
      }
      return next;
    });
  };

  // ---- Section / Apply-all aggregations ----
  const visibleFileFields = useMemo(() => {
    // Narrators only render for audiobooks; exclude from counts otherwise.
    return FILE_FIELDS.filter((k) => {
      if (k === "narrators") return isAudiobook;
      if (k === "cover") return hasCoverChoice;
      return true;
    });
  }, [isAudiobook, hasCoverChoice]);

  const bookApplicableKeys = useMemo(
    () => BOOK_FIELDS.filter((k) => !isDisabled(k)),
    [isDisabled],
  );
  const fileApplicableKeys = useMemo(
    () => visibleFileFields.filter((k) => !isDisabled(k)),
    [visibleFileFields, isDisabled],
  );
  const allApplicableKeys: FieldKey[] = useMemo(
    () => [...bookApplicableKeys, ...fileApplicableKeys],
    [bookApplicableKeys, fileApplicableKeys],
  );

  const bookVisibleKeys = useMemo(
    () =>
      filterMode === "all"
        ? bookApplicableKeys
        : bookApplicableKeys.filter((k) =>
            isProposedOrEdited(initialFieldStatus, fieldStatus, k),
          ),
    [filterMode, bookApplicableKeys, fieldStatus, initialFieldStatus],
  );
  const fileVisibleKeys = useMemo(
    () =>
      filterMode === "all"
        ? fileApplicableKeys
        : fileApplicableKeys.filter((k) =>
            isProposedOrEdited(initialFieldStatus, fieldStatus, k),
          ),
    [filterMode, fileApplicableKeys, fieldStatus, initialFieldStatus],
  );
  const allVisibleKeys: FieldKey[] = useMemo(
    () => [...bookVisibleKeys, ...fileVisibleKeys],
    [bookVisibleKeys, fileVisibleKeys],
  );

  const bookSelectedCount = bookVisibleKeys.filter((k) => decisions[k]).length;
  const fileSelectedCount = fileVisibleKeys.filter((k) => decisions[k]).length;
  const totalSelected = bookSelectedCount + fileSelectedCount;
  // The footer and Apply count checked rows that still change something, the
  // same rows the header's proposed count uses, so a row edited back to its
  // saved value counts in neither.
  const isSelectedChange = (k: FieldKey) =>
    decisions[k] && fieldStatus[k] !== "unchanged";
  const bookChangeCount = bookVisibleKeys.filter(isSelectedChange).length;
  const fileChangeCount = fileVisibleKeys.filter(isSelectedChange).length;
  const totalChanges = bookChangeCount + fileChangeCount;
  const totalVisible = allVisibleKeys.length;

  const bookCheckboxState = aggregateDecisions(
    bookVisibleKeys.map((k) => decisions[k]),
  );
  const fileCheckboxState = aggregateDecisions(
    fileVisibleKeys.map((k) => decisions[k]),
  );
  const globalCheckboxState = aggregateDecisions(
    allVisibleKeys.map((k) => decisions[k]),
  );

  // ---- Section collapse state (initial: collapsed iff selected count is 0) ----
  const startDecisions = draft?.decisions ?? initialDecisions;
  const initialBookCollapsed =
    bookApplicableKeys.length > 0 &&
    bookApplicableKeys.every((k) => !startDecisions[k]);
  const initialFileCollapsed =
    fileApplicableKeys.length > 0 &&
    fileApplicableKeys.every((k) => !startDecisions[k]);
  const [bookCollapsed, setBookCollapsed] = useState(initialBookCollapsed);
  const [fileCollapsed, setFileCollapsed] = useState(initialFileCollapsed);

  // The cover image dimensions load asynchronously, so `hasCoverChoice` and
  // therefore `fieldStatus.cover` can flip from "unchanged" to "new"/"changed"
  // after the dialog has already mounted. The initial `decisions.cover` was
  // computed against the pre-load state (false), leaving the user with an
  // unchecked cover row that should have defaulted ON. When the cover row
  // becomes available and the user hasn't explicitly chosen yet, sync the
  // decision to match the smart default.
  // Only the first time: a background refresh of the book can reload the
  // current cover and flip hasCoverChoice again, and by then the user may
  // have unchecked the cover or collapsed the section on purpose.
  // A draft already holds the user's cover decision.
  const coverDefaultAppliedRef = useRef(hasCoverChoice || draft !== undefined);
  useEffect(() => {
    if (
      !coverDefaultAppliedRef.current &&
      hasCoverChoice &&
      !isDisabled("cover") &&
      userCoverSelection === null
    ) {
      const desired = defaultDecision({
        scope: "file",
        status: initialFieldStatus.cover,
        fieldSource: undefined,
      });
      setDecisions((prev) =>
        prev.cover === desired ? prev : { ...prev, cover: desired },
      );
      // The File section started collapsed if nothing in it was proposed
      // before the cover loaded; open it so the new cover shows.
      if (desired) setFileCollapsed(false);
    }
    if (hasCoverChoice) coverDefaultAppliedRef.current = true;
  }, [
    hasCoverChoice,
    initialFieldStatus.cover,
    userCoverSelection,
    isDisabled,
  ]);

  // ---- File section hint ----
  const fileSectionHint = useMemo(() => {
    if (!file) return null;
    const parts: React.ReactNode[] = [];
    parts.push(fileTypeLabel(file.file_type));
    const trimmedName = file.name?.trim();
    if (trimmedName) parts.push(trimmedName);
    if (file.audiobook_duration_seconds != null) {
      parts.push(formatDuration(file.audiobook_duration_seconds));
    }
    if (file.audiobook_bitrate_bps != null) {
      parts.push(`${Math.round(file.audiobook_bitrate_bps / 1000)} kbps`);
    }
    if (file.page_count != null) {
      parts.push(formatPageCount(file.page_count));
    }
    if (file.word_count) {
      parts.push(<WordCount count={file.word_count} />);
    }
    return <FactsLine facts={parts} />;
  }, [file]);

  // ---- Restore suggestions ----
  const restoreSuggestions = () => {
    // The sections stay open or closed as they are: collapsing them would
    // hide the rows the user just restored.
    setDecisions(initialDecisions);
    setTitle(defaults.title.value);
    setSubtitle(defaults.subtitle.value);
    setDescription(defaults.description.value);
    setAuthors(defaults.authors.value);
    setNarrators(defaults.narrators.value);
    setSeriesEntries(defaults.series.value.map((entry) => ({ ...entry })));
    setGenres(defaults.genres.value);
    setTags(defaults.tags.value);
    setPublisher(defaults.publisher.value);
    setReleaseDate(defaults.releaseDate.value);
    setUrl(defaults.url.value);
    setLanguage(defaults.language.value);
    setAbridged(defaults.abridged.value);
    setIdentifiers(defaults.identifiers.value);
    setUserCoverSelection(null);
    setName(initialName);
  };

  // ---- Unsaved changes tracking ----
  const hasChanges = useMemo(() => {
    if (name !== initialName) return true;
    for (const k of [...BOOK_FIELDS, ...FILE_FIELDS] as FieldKey[]) {
      if (decisions[k] !== initialDecisions[k]) return true;
    }
    return (
      title !== defaults.title.value ||
      subtitle !== defaults.subtitle.value ||
      description !== defaults.description.value ||
      !equal(authors, defaults.authors.value) ||
      !equal(narrators, defaults.narrators.value) ||
      !equal(seriesEntries, defaults.series.value) ||
      !equal(genres, defaults.genres.value) ||
      !equal(tags, defaults.tags.value) ||
      publisher !== defaults.publisher.value ||
      releaseDate !== defaults.releaseDate.value ||
      url !== defaults.url.value ||
      language !== defaults.language.value ||
      abridged !== defaults.abridged.value ||
      !equal(identifiers, defaults.identifiers.value) ||
      coverSelection !== defaultCoverSelection
    );
  }, [
    name,
    initialName,
    decisions,
    initialDecisions,
    title,
    subtitle,
    description,
    authors,
    narrators,
    seriesEntries,
    genres,
    tags,
    publisher,
    releaseDate,
    url,
    language,
    abridged,
    identifiers,
    coverSelection,
    defaults,
    defaultCoverSelection,
  ]);

  // ---- The draft, as the user leaves it ----
  const liveDraft: IdentifyDraft = useMemo(
    () => ({
      title,
      subtitle,
      description,
      authors,
      narrators,
      seriesEntries,
      genres,
      tags,
      publisher,
      releaseDate,
      url,
      language,
      abridged,
      identifiers,
      name,
      decisions,
      coverSelection: userCoverSelection,
    }),
    [
      title,
      subtitle,
      description,
      authors,
      narrators,
      seriesEntries,
      genres,
      tags,
      publisher,
      releaseDate,
      url,
      language,
      abridged,
      identifiers,
      name,
      decisions,
      userCoverSelection,
    ],
  );
  // What would be lost: changes from the draft the user kept, or else from
  // the suggestions. Compared as kept, which drops what's undefined.
  const kept = draftKept ? draft : undefined;
  const unsaved = useMemo(
    () =>
      kept ? !equal(JSON.parse(JSON.stringify(liveDraft)), kept) : hasChanges,
    [kept, liveDraft, hasChanges],
  );
  useEffect(() => {
    onHasChangesChange?.(unsaved || genresPending || tagsPending);
  }, [unsaved, genresPending, tagsPending, onHasChangesChange]);

  const onDraftChangeRef = useRef(onDraftChange);
  useEffect(() => {
    onDraftChangeRef.current = onDraftChange;
  });
  // Nothing once the review is back to its defaults, so a review opened and
  // left as it was, or undone, follows them.
  useEffect(() => {
    onDraftChangeRef.current?.(hasChanges ? liveDraft : undefined);
  }, [liveDraft, hasChanges]);

  // ---- Submit ----
  const handleSubmit = async () => {
    if (titleValidationError || seriesValidationError) {
      toast.error(titleValidationError ?? seriesValidationError);
      return;
    }
    const payload = identifyApplyPayload({
      book,
      fileId,
      result,
      draft: liveDraft,
      coverSelection,
      defaultIdentifiers: defaults.identifiers.value,
      cover,
    });

    if (onApply) {
      setKeeping(true);
      onApplyingChange?.(true);
      try {
        await onApply(liveDraft);
        (onApplied ?? onClose)();
      } catch (err) {
        toastRequestError(err, "Failed to keep the match");
      } finally {
        setKeeping(false);
        onApplyingChange?.(false);
      }
      return;
    }

    onApplyingChange?.(true);
    try {
      const result = await applyMutation.mutateAsync(payload);
      onApplyingChange?.(false);
      toast.success(`Updated ${formatCount(totalChanges, "field")}.`);
      // The apply succeeded, but a selected value can still be skipped
      // (a proposed cover that could not be downloaded or decoded). Say so,
      // or the user takes the success toast at face value.
      for (const warning of result.warnings) {
        toast.warning(warning);
      }
      (onApplied ?? onClose)();
    } catch (err) {
      onApplyingChange?.(false);
      toastRequestError(err, "Failed to apply metadata");
    }
  };

  // The controls below edit through these, so editing a value checks its
  // row: opening a picker, selecting text, or tabbing past leaves it as it
  // is. Loading and Restore suggestions use the plain setters.
  const editsField =
    <T,>(k: FieldKey, set: Dispatch<SetStateAction<T>>) =>
    (value: SetStateAction<T>) => {
      set(value);
      setDecision(k, true);
    };
  const editTitle = editsField("title", setTitle);
  const editSubtitle = editsField("subtitle", setSubtitle);
  const editAuthors = editsField("authors", setAuthors);
  const editSeriesEntries = editsField("series", setSeriesEntries);
  const editGenres = editsField("genres", setGenres);
  const editTags = editsField("tags", setTags);
  const editDescription = editsField("description", setDescription);
  const editName = editsField("name", setName);
  const editNarrators = editsField("narrators", setNarrators);
  const editPublisher = editsField("publisher", setPublisher);
  const editLanguage = editsField("language", setLanguage);
  const editReleaseDate = editsField("release_date", setReleaseDate);
  const editUrl = editsField("url", setUrl);
  const editIdentifiers = editsField("identifiers", setIdentifiers);
  const editAbridged = editsField("abridged", setAbridged);

  // ---- Render rows ----
  const titleInlineAction =
    !isDisabled("title") && !isDisabled("subtitle") ? (
      <ExtractSubtitleButton
        onExtract={(t, s) => {
          editTitle(t);
          editSubtitle(s);
        }}
        title={title}
      />
    ) : null;

  const nameInlineAction =
    !isDisabled("name") && title.trim() && title !== name ? (
      <Button
        className="h-6 px-2 text-xs"
        onClick={() => editName(title)}
        size="sm"
        type="button"
        variant="ghost"
      >
        <Copy className="h-3 w-3" />
        Copy from book title
      </Button>
    ) : null;

  // Header subtitle bits
  const mainFileCount = (book.files ?? []).filter(
    (f) => f.file_role === "main",
  ).length;
  const proposedChangesCount = allApplicableKeys.filter(
    (k) => fieldStatus[k] !== "unchanged",
  ).length;

  // "Changed" / "All" filter: only changes which rows render. Disabled
  // rows are treated as unchanged for this purpose.
  const isRowVisible = (k: FieldKey) => {
    if (filterMode === "all") return true;
    if (isDisabled(k)) return false;
    return isProposedOrEdited(initialFieldStatus, fieldStatus, k);
  };

  const Header = layout === "dialog" ? DialogHeader : PageHeader;
  const Footer = layout === "dialog" ? DialogFooter : PageFooter;

  return (
    <>
      <Header className="flex-row items-center gap-3 pl-10">
        {layout === "dialog" && (
          <>
            <DialogTitle className="sr-only">Identify {book.title}</DialogTitle>
            <DialogDescription className="sr-only">
              Review and apply metadata from {pluginDisplayName}
            </DialogDescription>
          </>
        )}
        {/* Back button mirrors the close button's positioning (absolute, same
            offset and styling) so they appear symmetric across the header. */}
        <Button
          aria-label={layout === "dialog" ? "Back" : "Other matches"}
          className="absolute left-3 top-1/2 -translate-y-1/2 rounded-sm opacity-70 ring-offset-background transition-opacity hover:opacity-100 focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-offset-2"
          onClick={onBack}
          variant="unstyled"
        >
          <ArrowLeft className="h-4 w-4" />
        </Button>
        <div className="min-w-0 flex-1">
          <h3 aria-hidden className="truncate text-sm font-semibold">
            Identify {book.title}
          </h3>
          <p className="truncate text-xs text-muted-foreground">
            {fileCaption ?? formatCount(mainFileCount, "file")} ·{" "}
            {formatCount(proposedChangesCount, "change")} proposed
          </p>
        </div>
        {/* Source pill */}
        <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full border border-primary/30 bg-primary/15 px-2.5 py-1 text-[11px] font-semibold text-primary">
          <span className="h-1.5 w-1.5 rounded-full bg-primary shadow-[0_0_8px_var(--primary)]" />
          {pluginDisplayName}
        </span>
      </Header>

      {aboveReview}

      {/* Select-all bar — sits outside the scroll body so there is no gap
          between the dialog header and this bar. */}
      <div className="flex shrink-0 items-center gap-3.5 border-b bg-muted px-5 py-2.5">
        {/* The label wraps the checkbox so clicking its text toggles it. */}
        <Label
          className={cn(
            "flex items-center gap-3.5",
            allVisibleKeys.length > 0 && "cursor-pointer",
          )}
          variant="unstyled"
        >
          <Checkbox
            checked={globalCheckboxState}
            disabled={allVisibleKeys.length === 0}
            onCheckedChange={(v) =>
              setSectionDecisions(allVisibleKeys, v === true)
            }
          />
          <span
            className={cn(
              "whitespace-nowrap text-xs font-medium",
              allVisibleKeys.length === 0 && "opacity-50",
            )}
          >
            Apply all
          </span>
        </Label>
        <span className="whitespace-nowrap text-[11.5px] tabular-nums text-muted-foreground">
          <span className="font-semibold text-foreground">{totalSelected}</span>{" "}
          of {totalVisible} selected
        </span>
        <div className="ml-auto flex items-center gap-1 rounded-md bg-background p-0.5">
          <Button
            aria-pressed={filterMode === "changed"}
            className={cn(
              "rounded px-2 py-1 text-[11px] font-medium transition-colors",
              filterMode === "changed"
                ? "bg-muted text-foreground"
                : "text-muted-foreground hover:text-foreground",
            )}
            onClick={() => setFilterMode("changed")}
            variant="unstyled"
          >
            Changed
          </Button>
          <Button
            aria-pressed={filterMode === "all"}
            className={cn(
              "rounded px-2 py-1 text-[11px] font-medium transition-colors",
              filterMode === "all"
                ? "bg-muted text-foreground"
                : "text-muted-foreground hover:text-foreground",
            )}
            onClick={() => setFilterMode("all")}
            variant="unstyled"
          >
            All
          </Button>
        </div>
      </div>

      {/* Scroll body — section banners stick to top-0 since the select-all
          bar is outside the scroll container. */}
      <div className="relative min-h-0 flex-1 overflow-y-auto">
        {/* Book section */}
        {bookVisibleKeys.length > 0 && (
          <>
            <IdentifySectionBanner
              checkboxState={bookCheckboxState}
              collapsed={bookCollapsed}
              hint="applies to all files"
              label="BOOK"
              onCheckedChange={(v) => setSectionDecisions(bookVisibleKeys, v)}
              onToggleCollapse={() => setBookCollapsed((c) => !c)}
              selectedCount={bookSelectedCount}
              totalCount={bookVisibleKeys.length}
            />
            {!bookCollapsed && (
              <div id="identify-section-book">
                {/* Title */}
                <FieldRow
                  controlId={`${fieldId}-title`}
                  currentValue={book.title || undefined}
                  decision={decisions.title}
                  disabled={isDisabled("title")}
                  hidden={!isRowVisible("title")}
                  inlineAction={titleInlineAction}
                  label={formatMetadataFieldLabel("title")}
                  onDecisionChange={(v) => setDecision("title", v)}
                  status={fieldStatus.title}
                >
                  <div className="space-y-1">
                    <Input
                      aria-describedby={
                        titleValidationError
                          ? `${fieldId}-title-error`
                          : undefined
                      }
                      aria-invalid={titleValidationError ? true : undefined}
                      disabled={isDisabled("title")}
                      id={`${fieldId}-title`}
                      onChange={(e) => editTitle(e.target.value)}
                      value={title}
                    />
                    {titleValidationError && (
                      <p
                        className="text-xs text-destructive"
                        id={`${fieldId}-title-error`}
                        role="alert"
                      >
                        {titleValidationError}
                      </p>
                    )}
                  </div>
                </FieldRow>

                {/* Subtitle */}
                <FieldRow
                  controlId={`${fieldId}-subtitle`}
                  currentValue={book.subtitle || undefined}
                  decision={decisions.subtitle}
                  disabled={isDisabled("subtitle")}
                  hidden={!isRowVisible("subtitle")}
                  label={formatMetadataFieldLabel("subtitle")}
                  onDecisionChange={(v) => setDecision("subtitle", v)}
                  status={fieldStatus.subtitle}
                >
                  <Input
                    disabled={isDisabled("subtitle")}
                    id={`${fieldId}-subtitle`}
                    onChange={(e) => editSubtitle(e.target.value)}
                    value={subtitle}
                  />
                </FieldRow>

                {/* Authors */}
                <FieldRow
                  currentValue={
                    currentAuthors.length > 0
                      ? formatAuthorCredits(currentAuthors)
                      : undefined
                  }
                  decision={decisions.authors}
                  disabled={isDisabled("authors")}
                  hidden={!isRowVisible("authors")}
                  label={formatMetadataFieldLabel("authors")}
                  labelId={`${fieldId}-authors-label`}
                  onDecisionChange={(v) => setDecision("authors", v)}
                  status={fieldStatus.authors}
                >
                  <SortableEntityList<AuthorEntry>
                    comboboxProps={{
                      getOptionKey: (p) => p.name,
                      getOptionLabel: (p) => p.name,
                      getOptionDescription: (p) => {
                        const c = (
                          p as AuthorEntry & { authored_book_count?: number }
                        ).authored_book_count;
                        return c != null ? formatCount(c, "book") : undefined;
                      },
                      hook: function useAuthorOptions(q) {
                        return usePeopleSearch(book.library_id, true, q);
                      },
                      label: "Author",
                      labelId: `${fieldId}-authors-label`,
                    }}
                    items={authors}
                    onAppend={(next) => {
                      const n = "__create" in next ? next.__create : next.name;
                      if (!n.trim()) return;
                      // Case-insensitive duplicate check.
                      if (
                        authors.some(
                          (a) => a.name.toLowerCase() === n.toLowerCase(),
                        )
                      ) {
                        return;
                      }
                      const role = isCbz ? AuthorRoleWriter : undefined;
                      editAuthors([...authors, { name: n, role }]);
                    }}
                    onRemove={(idx) =>
                      editAuthors(authors.filter((_, i) => i !== idx))
                    }
                    onReorder={editAuthors}
                    renderExtras={
                      isCbz
                        ? (author, idx) => (
                            <div className="w-36">
                              <Select
                                onValueChange={(value) => {
                                  const next = [...authors];
                                  next[idx] = {
                                    ...next[idx],
                                    role: value === "none" ? undefined : value,
                                  };
                                  editAuthors(next);
                                }}
                                value={author.role || "none"}
                              >
                                <SelectTrigger
                                  aria-label={`Role for ${author.name}`}
                                  className="cursor-pointer"
                                >
                                  <SelectValue placeholder="Role" />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem
                                    className="cursor-pointer"
                                    value="none"
                                  >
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
                    status={undefined}
                  />
                </FieldRow>

                {/* Series */}
                <FieldRow
                  currentValue={
                    currentSeriesEntries.length > 0
                      ? currentSeriesEntries
                          .map(
                            (s) =>
                              `${s.name}${
                                s.number
                                  ? ` ${formatSeriesNumber(parseFloat(s.number), s.numberEnd ? parseFloat(s.numberEnd) : null, s.unit || null, anyCBZ ? "cbz" : null)}`
                                  : ""
                              }`,
                          )
                          .join(", ")
                      : undefined
                  }
                  decision={decisions.series}
                  disabled={isDisabled("series")}
                  hidden={!isRowVisible("series")}
                  label={formatMetadataFieldLabel("series")}
                  labelId={`${fieldId}-series-label`}
                  onDecisionChange={(v) => setDecision("series", v)}
                  status={fieldStatus.series}
                >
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
                        const result = useSeriesSearch(
                          book.library_id,
                          true,
                          q,
                        );
                        return result as {
                          data?: SeriesEntry[];
                          isLoading: boolean;
                          isPlaceholderData: boolean;
                          isError: boolean;
                        };
                      },
                      label: "Series",
                      labelId: `${fieldId}-series-label`,
                    }}
                    items={seriesEntries}
                    onAppend={(next) => {
                      const name =
                        "__create" in next ? next.__create : next.name;
                      if (!name.trim()) return;
                      if (seriesEntries.some((s) => s.name === name)) return;
                      editSeriesEntries([
                        ...seriesEntries,
                        { name, number: "", numberEnd: "", unit: "" },
                      ]);
                    }}
                    onRemove={(index) => {
                      editSeriesEntries(
                        seriesEntries.filter((_, i) => i !== index),
                      );
                    }}
                    onReorder={editSeriesEntries}
                    renderExtras={(entry, idx) => (
                      <div className="flex min-w-0 flex-wrap items-center gap-2">
                        <Input
                          aria-describedby={
                            isSeriesInputInvalid(idx, "start")
                              ? `${fieldId}-series-error`
                              : undefined
                          }
                          aria-invalid={
                            isSeriesInputInvalid(idx, "start")
                              ? true
                              : undefined
                          }
                          aria-label="Series start"
                          className="w-20"
                          onChange={(e) => {
                            const updated = [...seriesEntries];
                            updated[idx].number = e.target.value;
                            editSeriesEntries(updated);
                          }}
                          placeholder="Start"
                          type="number"
                          value={entry.number}
                        />
                        <Input
                          aria-describedby={
                            isSeriesInputInvalid(idx, "end")
                              ? `${fieldId}-series-error`
                              : undefined
                          }
                          aria-invalid={
                            isSeriesInputInvalid(idx, "end") ? true : undefined
                          }
                          aria-label="Series end"
                          className="w-20"
                          onChange={(e) => {
                            const updated = [...seriesEntries];
                            updated[idx].numberEnd = e.target.value;
                            editSeriesEntries(updated);
                          }}
                          placeholder="End"
                          type="number"
                          value={entry.numberEnd}
                        />
                        <div className="w-32">
                          <Select
                            onValueChange={(value) => {
                              const updated = [...seriesEntries];
                              updated[idx].unit =
                                value === "unspecified"
                                  ? ""
                                  : (value as "volume" | "chapter");
                              editSeriesEntries(updated);
                            }}
                            value={
                              entry.unit === "" ? "unspecified" : entry.unit
                            }
                          >
                            <SelectTrigger aria-label="Series unit">
                              <SelectValue placeholder="Unit" />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="unspecified">
                                Unspecified
                              </SelectItem>
                              <SelectItem value="volume">Volume</SelectItem>
                              <SelectItem value="chapter">Chapter</SelectItem>
                            </SelectContent>
                          </Select>
                        </div>
                      </div>
                    )}
                  />
                  {seriesValidationError && (
                    <p
                      className="text-sm text-destructive"
                      id={`${fieldId}-series-error`}
                      role="alert"
                    >
                      {seriesValidationError}
                    </p>
                  )}
                </FieldRow>

                {/* Genres */}
                <FieldRow
                  currentValue={
                    currentGenres.length > 0
                      ? currentGenres.join(", ")
                      : undefined
                  }
                  decision={decisions.genres}
                  disabled={isDisabled("genres")}
                  hidden={!isRowVisible("genres")}
                  label={formatMetadataFieldLabel("genres")}
                  labelId={`${fieldId}-genres-label`}
                  onDecisionChange={(v) => setDecision("genres", v)}
                  status={fieldStatus.genres}
                >
                  <MultiSelectCombobox<NameWithBookCount>
                    getOptionCount={(g) => g.book_count}
                    getOptionDescription={(g) =>
                      formatCount(g.book_count, "book")
                    }
                    getOptionLabel={(g) => g.name}
                    hook={function useGenreOptions(q) {
                      return useGenreSearch(book.library_id, true, q);
                    }}
                    label="Genre"
                    labelId={`${fieldId}-genres-label`}
                    onChange={editGenres}
                    onPendingChange={setGenresPending}
                    placeholder="Add genres..."
                    useSelectedItemCounts={function useGenreCounts(v) {
                      return useGenreItemCounts(book.library_id, v);
                    }}
                    values={genres}
                  />
                </FieldRow>

                {/* Tags */}
                <FieldRow
                  currentValue={
                    currentTags.length > 0 ? currentTags.join(", ") : undefined
                  }
                  decision={decisions.tags}
                  disabled={isDisabled("tags")}
                  hidden={!isRowVisible("tags")}
                  label={formatMetadataFieldLabel("tags")}
                  labelId={`${fieldId}-tags-label`}
                  onDecisionChange={(v) => setDecision("tags", v)}
                  status={fieldStatus.tags}
                >
                  <MultiSelectCombobox<NameWithBookCount>
                    getOptionCount={(t) => t.book_count}
                    getOptionDescription={(t) =>
                      formatCount(t.book_count, "book")
                    }
                    getOptionLabel={(t) => t.name}
                    hook={function useTagOptions(q) {
                      return useTagSearch(book.library_id, true, q);
                    }}
                    label="Tag"
                    labelId={`${fieldId}-tags-label`}
                    onChange={editTags}
                    onPendingChange={setTagsPending}
                    placeholder="Add tags..."
                    useSelectedItemCounts={function useTagCounts(v) {
                      return useTagItemCounts(book.library_id, v);
                    }}
                    values={tags}
                  />
                </FieldRow>

                {/* Description */}
                <FieldRow
                  controlId={`${fieldId}-description`}
                  decision={decisions.description}
                  disabled={isDisabled("description")}
                  hidden={!isRowVisible("description")}
                  label={formatMetadataFieldLabel("description")}
                  onDecisionChange={(v) => setDecision("description", v)}
                  status={fieldStatus.description}
                >
                  <Textarea
                    className="min-h-[100px]"
                    disabled={isDisabled("description")}
                    id={`${fieldId}-description`}
                    onChange={(e) => editDescription(e.target.value)}
                    value={description}
                  />
                  {(book.description ?? "").trim() &&
                    fieldStatus.description !== "unchanged" && (
                      <CollapsibleCurrentText text={book.description ?? ""} />
                    )}
                </FieldRow>
              </div>
            )}
          </>
        )}

        {/* File section */}
        {fileVisibleKeys.length > 0 && (
          <>
            <IdentifySectionBanner
              checkboxState={fileCheckboxState}
              collapsed={fileCollapsed}
              hint={fileSectionHint}
              label="FILE"
              onCheckedChange={(v) => setSectionDecisions(fileVisibleKeys, v)}
              onToggleCollapse={() => setFileCollapsed((c) => !c)}
              selectedCount={fileSelectedCount}
              totalCount={fileVisibleKeys.length}
            />
            {!fileCollapsed && (
              <div id="identify-section-file">
                {/* Cover */}
                {hasCoverChoice && (
                  <FieldRow
                    decision={decisions.cover}
                    disabled={isDisabled("cover")}
                    hidden={!isRowVisible("cover")}
                    inlineAction={
                      currentCoverUrl &&
                      newCoverLargeUrl && (
                        <Button
                          className="h-6 px-2 text-xs"
                          onClick={(e) => setComparingCovers(e.currentTarget)}
                          size="sm"
                          variant="ghost"
                        >
                          <Maximize2 className="h-3 w-3" />
                          Compare covers
                        </Button>
                      )
                    }
                    label={formatMetadataFieldLabel("cover")}
                    onDecisionChange={(v) => setDecision("cover", v)}
                    status={fieldStatus.cover}
                  >
                    <div className="flex gap-4">
                      {currentCoverUrl && (
                        <Button
                          aria-pressed={coverSelection === "current"}
                          className={cn(
                            "relative overflow-hidden rounded-md border-2 transition-colors disabled:opacity-60",
                            coverSelection === "current"
                              ? "border-primary"
                              : "border-border hover:border-muted-foreground/50",
                          )}
                          disabled={isDisabled("cover")}
                          onClick={() => {
                            setUserCoverSelection("current");
                          }}
                          variant="unstyled"
                        >
                          <CoverImage
                            alt="Current cover"
                            className={cn(
                              "w-24 bg-muted object-cover",
                              isAudiobook ? "h-24" : "h-36",
                            )}
                            src={currentCoverUrl}
                          />
                          <span className="absolute inset-x-0 bottom-0 bg-black/60 py-0.5 text-center text-[0.6rem] text-white">
                            Keep current
                          </span>
                        </Button>
                      )}
                      <Button
                        aria-pressed={coverSelection === "new"}
                        className={cn(
                          "relative overflow-hidden rounded-md border-2 transition-colors disabled:opacity-60",
                          coverSelection === "new"
                            ? "border-primary"
                            : "border-border hover:border-muted-foreground/50",
                        )}
                        disabled={isDisabled("cover")}
                        onClick={() => {
                          setUserCoverSelection("new");
                          // Picking "Use new" should apply the cover. Sync
                          // the row checkbox to match. setDecision is a
                          // no-op when isDisabled, so no extra guard needed.
                          setDecision("cover", true);
                        }}
                        variant="unstyled"
                      >
                        <img
                          alt="New cover"
                          className={cn(
                            "w-24 bg-muted object-cover",
                            isAudiobook ? "h-24" : "h-36",
                          )}
                          src={newCoverPreviewUrl}
                        />
                        <span className="absolute inset-x-0 bottom-0 bg-black/60 py-0.5 text-center text-[0.6rem] text-white">
                          Use new
                        </span>
                      </Button>
                    </div>
                    <div className="flex gap-4 text-xs text-muted-foreground">
                      {currentCoverUrl && (
                        <span className="w-[calc(6rem+4px)] text-center">
                          {isPageBasedCoverChoice
                            ? currentCoverPage !== null
                              ? `Page ${(currentCoverPage + 1).toLocaleString()}`
                              : " "
                            : currentCoverDims
                              ? `${currentCoverDims.w} × ${currentCoverDims.h}`
                              : " "}
                        </span>
                      )}
                      <span className="w-[calc(6rem+4px)] text-center">
                        {isPageBasedCoverChoice
                          ? `Page ${(newCoverPage ?? 0) + 1}`
                          : newCoverDims
                            ? `${newCoverDims.w} × ${newCoverDims.h}`
                            : " "}
                      </span>
                    </div>
                  </FieldRow>
                )}
                {comparingCovers && currentCoverUrl && newCoverLargeUrl && (
                  <CoverViewer
                    images={[
                      {
                        label: "Current",
                        src: currentCoverLargeUrl ?? currentCoverUrl,
                        alt: "Current cover",
                        page: currentCoverIsPage,
                      },
                      {
                        label: "New",
                        src: newCoverLargeUrl,
                        alt: "New cover",
                        page: isPageBasedCoverChoice,
                      },
                    ]}
                    onOpenChange={(o) => !o && setComparingCovers(null)}
                    opener={comparingCovers}
                    title={book.title}
                  />
                )}

                {/* Name (file.Name) */}
                <FieldRow
                  controlId={`${fieldId}-name`}
                  currentValue={file?.name || undefined}
                  decision={decisions.name}
                  disabled={isDisabled("name")}
                  hidden={!isRowVisible("name")}
                  inlineAction={nameInlineAction}
                  label="Name"
                  onDecisionChange={(v) => setDecision("name", v)}
                  status={fieldStatus.name}
                >
                  <Input
                    disabled={isDisabled("name")}
                    id={`${fieldId}-name`}
                    onChange={(e) => editName(e.target.value)}
                    value={name}
                  />
                </FieldRow>

                {/* Narrators (audiobooks only) */}
                {isAudiobook && (
                  <FieldRow
                    currentValue={
                      currentNarrators.length > 0
                        ? currentNarrators.join(", ")
                        : undefined
                    }
                    decision={decisions.narrators}
                    disabled={isDisabled("narrators")}
                    hidden={!isRowVisible("narrators")}
                    label={formatMetadataFieldLabel("narrators")}
                    labelId={`${fieldId}-narrators-label`}
                    onDecisionChange={(v) => setDecision("narrators", v)}
                    status={fieldStatus.narrators}
                  >
                    <SortableEntityList<NameOption>
                      comboboxProps={{
                        getOptionKey: (p) => p.name,
                        getOptionLabel: (p) => p.name,
                        getOptionDescription: (p) => {
                          const c = (
                            p as NameOption & { narrated_file_count?: number }
                          ).narrated_file_count;
                          return c != null ? formatCount(c, "file") : undefined;
                        },
                        hook: function useNarratorOptions(q) {
                          return usePeopleSearch(book.library_id, true, q);
                        },
                        label: "Narrator",
                        labelId: `${fieldId}-narrators-label`,
                      }}
                      items={narratorItems}
                      onAppend={(next) => {
                        const n =
                          "__create" in next ? next.__create : next.name;
                        if (!n.trim()) return;
                        // Case-insensitive duplicate check.
                        if (
                          narrators.some(
                            (x) => x.toLowerCase() === n.toLowerCase(),
                          )
                        ) {
                          return;
                        }
                        editNarrators([...narrators, n]);
                      }}
                      onRemove={(idx) =>
                        editNarrators(narrators.filter((_, i) => i !== idx))
                      }
                      onReorder={(next) =>
                        editNarrators(next.map((n) => n.name))
                      }
                      status={undefined}
                    />
                  </FieldRow>
                )}

                {/* Publisher */}
                <FieldRow
                  currentValue={file?.publisher?.name || undefined}
                  decision={decisions.publisher}
                  disabled={isDisabled("publisher")}
                  hidden={!isRowVisible("publisher")}
                  label={formatMetadataFieldLabel("publisher")}
                  labelId={`${fieldId}-publisher-label`}
                  onDecisionChange={(v) => setDecision("publisher", v)}
                  status={fieldStatus.publisher}
                >
                  <div className="flex items-center gap-2">
                    <div className="flex-1">
                      <EntityCombobox<NameOption>
                        getOptionDescription={(p) => {
                          const c = (p as NameWithFileCount).file_count;
                          return c != null ? formatCount(c, "file") : undefined;
                        }}
                        getOptionKey={(p) => p.name}
                        getOptionLabel={(p) => p.name}
                        hook={function usePublisherOptions(q) {
                          return usePublisherSearch(book.library_id, true, q);
                        }}
                        label="Publisher"
                        labelId={`${fieldId}-publisher-label`}
                        onChange={(next) =>
                          editPublisher(
                            "__create" in next ? next.__create : next.name,
                          )
                        }
                        value={publisher ? { name: publisher } : null}
                      />
                    </div>
                    {publisher && !isDisabled("publisher") && (
                      <Button
                        aria-label="Clear publisher"
                        className="shrink-0 cursor-pointer"
                        onClick={() => editPublisher("")}
                        size="icon"
                        type="button"
                        variant="ghost"
                      >
                        <X className="h-4 w-4" />
                      </Button>
                    )}
                  </div>
                </FieldRow>

                {/* Language */}
                <FieldRow
                  currentValue={
                    file?.language
                      ? getLanguageName(file.language)
                        ? `${getLanguageName(file.language)} (${file.language})`
                        : file.language
                      : undefined
                  }
                  decision={decisions.language}
                  disabled={isDisabled("language")}
                  hidden={!isRowVisible("language")}
                  label={formatMetadataFieldLabel("language")}
                  labelId={`${fieldId}-language-label`}
                  onDecisionChange={(v) => setDecision("language", v)}
                  status={fieldStatus.language}
                >
                  <LanguageCombobox
                    disabled={isDisabled("language")}
                    label={formatMetadataFieldLabel("language")}
                    labelId={`${fieldId}-language-label`}
                    libraryId={book.library_id}
                    onChange={editLanguage}
                    value={language}
                  />
                </FieldRow>

                {/* Release date */}
                <FieldRow
                  controlId={`${fieldId}-release-date`}
                  currentValue={
                    file?.release_date
                      ? file.release_date.split("T")[0]
                      : undefined
                  }
                  decision={decisions.release_date}
                  disabled={isDisabled("release_date")}
                  hidden={!isRowVisible("release_date")}
                  label={formatMetadataFieldLabel("releaseDate")}
                  onDecisionChange={(v) => setDecision("release_date", v)}
                  status={fieldStatus.release_date}
                >
                  <Input
                    disabled={isDisabled("release_date")}
                    id={`${fieldId}-release-date`}
                    onChange={(e) => editReleaseDate(e.target.value)}
                    placeholder="YYYY-MM-DD"
                    value={releaseDate}
                  />
                </FieldRow>

                {/* URL */}
                <FieldRow
                  controlId={`${fieldId}-url`}
                  currentValue={file?.url || undefined}
                  decision={decisions.url}
                  disabled={isDisabled("url")}
                  hidden={!isRowVisible("url")}
                  label={formatMetadataFieldLabel("url")}
                  onDecisionChange={(v) => setDecision("url", v)}
                  status={fieldStatus.url}
                >
                  <div className="flex gap-2">
                    <Input
                      className="flex-1"
                      disabled={isDisabled("url")}
                      id={`${fieldId}-url`}
                      onChange={(e) => editUrl(e.target.value)}
                      value={url}
                    />
                    <Button
                      aria-label="Open URL in a new tab"
                      asChild={!!url.trim()}
                      disabled={!url.trim()}
                      size="icon"
                      type="button"
                      variant="outline"
                    >
                      {url.trim() ? (
                        <a
                          href={url.trim()}
                          rel="noopener noreferrer"
                          target="_blank"
                        >
                          <ExternalLink className="h-4 w-4" />
                        </a>
                      ) : (
                        <span>
                          <ExternalLink className="h-4 w-4" />
                        </span>
                      )}
                    </Button>
                  </div>
                </FieldRow>

                {/* Identifiers */}
                <FieldRow
                  currentValue={
                    currentIdentifiers.length > 0
                      ? currentIdentifiers
                          .map((id) => {
                            const label =
                              availableIdentifierTypes.find(
                                (t) => t.id === id.type,
                              )?.label ?? id.type;
                            return `${label}: ${id.value}`;
                          })
                          .join(", ")
                      : undefined
                  }
                  decision={decisions.identifiers}
                  disabled={isDisabled("identifiers")}
                  hidden={!isRowVisible("identifiers")}
                  label={formatMetadataFieldLabel("identifiers")}
                  onDecisionChange={(v) => setDecision("identifiers", v)}
                  status={fieldStatus.identifiers}
                >
                  <IdentifierEditor
                    hideHeader
                    identifierTypes={availableIdentifierTypes}
                    onChange={editIdentifiers}
                    value={identifiers}
                  />
                </FieldRow>

                {/* Abridged */}
                <FieldRow
                  currentValue={
                    file?.abridged != null
                      ? file.abridged
                        ? "Abridged"
                        : "Unabridged"
                      : undefined
                  }
                  decision={decisions.abridged}
                  disabled={isDisabled("abridged")}
                  hidden={!isRowVisible("abridged")}
                  label={formatMetadataFieldLabel("abridged")}
                  onDecisionChange={(v) => setDecision("abridged", v)}
                  status={fieldStatus.abridged}
                >
                  {/* Abridged is a nullable boolean. Unlike the Edit form's
                      opt-in checkbox, Identify must distinguish an
                      explicit `false` (a plugin can propose one, and
                      restoring that proposal is a Proposal Acceptance)
                      from an Explicit Clear, which removes the value and
                      protects the empty field from later Scans. */}
                  <div className="w-40">
                    <Select
                      disabled={isDisabled("abridged")}
                      onValueChange={(value) =>
                        editAbridged(
                          value === "abridged"
                            ? true
                            : value === "unabridged"
                              ? false
                              : null,
                        )
                      }
                      value={
                        abridged === true
                          ? "abridged"
                          : abridged === false
                            ? "unabridged"
                            : "unset"
                      }
                    >
                      <SelectTrigger
                        aria-label="Abridged value"
                        className="cursor-pointer"
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem className="cursor-pointer" value="abridged">
                          Abridged
                        </SelectItem>
                        <SelectItem
                          className="cursor-pointer"
                          value="unabridged"
                        >
                          Unabridged
                        </SelectItem>
                        <SelectItem className="cursor-pointer" value="unset">
                          Not set
                        </SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                </FieldRow>
              </div>
            )}
          </>
        )}

        {allVisibleKeys.length === 0 &&
          filterMode === "changed" &&
          coverPending && <LoadingSpinner />}
        {allVisibleKeys.length === 0 &&
          filterMode === "changed" &&
          !coverPending && (
            // A dialog keeps a one-line note rather than an EmptyState.
            <div className="flex flex-col items-center gap-3 px-5 py-10 text-center">
              <p className="text-sm text-muted-foreground">
                Nothing to change: {pluginDisplayName}'s result matches what
                this book already has.
              </p>
              {/* Nothing starts selected, so both sections start collapsed. */}
              <Button
                onClick={() => {
                  setFilterMode("all");
                  setBookCollapsed(false);
                  setFileCollapsed(false);
                }}
                size="sm"
                variant="outline"
              >
                Show all fields
              </Button>
            </div>
          )}
      </div>

      <Footer className="flex-row flex-wrap items-center justify-between gap-3 sm:justify-between">
        <Button
          className="text-xs"
          disabled={!hasChanges}
          onClick={restoreSuggestions}
          size="sm"
          type="button"
          variant="ghost"
        >
          <RefreshCcw className="mr-1.5 h-3.5 w-3.5" />
          Restore suggestions
        </Button>
        <div className="ml-auto flex items-center gap-3">
          <span className="hidden text-xs text-muted-foreground sm:block">
            <strong className="font-semibold text-foreground">
              {formatCount(bookChangeCount, "book change")}
            </strong>{" "}
            ·{" "}
            <strong className="font-semibold text-foreground">
              {formatCount(fileChangeCount, "file change")}
            </strong>
          </span>
          <Button
            disabled={applying}
            onClick={onClose}
            size="sm"
            type="button"
            variant="outline"
          >
            Cancel
          </Button>
          <Button
            disabled={
              applying ||
              (totalChanges === 0 && !allowUnchanged) ||
              titleValidationError !== undefined ||
              seriesValidationError !== undefined ||
              genresPending ||
              tagsPending
            }
            onClick={handleSubmit}
            size="sm"
            type="button"
          >
            {genresPending || tagsPending ? (
              <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
            ) : null}
            {applying ? (
              <>
                <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />
                Applying…
              </>
            ) : submitLabel ? (
              submitLabel
            ) : totalChanges === 0 ? (
              "Apply changes"
            ) : (
              `Apply ${formatCount(totalChanges, "change")}`
            )}
          </Button>
        </div>
      </Footer>
    </>
  );
}

// In a page, the review's header and footer are bands like a dialog's,
// without its close button.
function PageHeader({
  className,
  ...props
}: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      className={cn(
        "relative flex shrink-0 flex-col border-b bg-muted px-5 py-4 text-left",
        className,
      )}
      {...props}
    />
  );
}

function PageFooter({
  className,
  ...props
}: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      className={cn(
        "flex shrink-0 gap-2 border-t bg-muted px-5 py-4",
        className,
      )}
      {...props}
    />
  );
}
