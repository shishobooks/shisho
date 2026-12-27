import equal from "fast-deep-equal";
import {
  ClipboardPaste,
  Image,
  Link as LinkIcon,
  Loader2,
  Upload,
  X,
} from "lucide-react";
import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { toast } from "sonner";

import { EntityCombobox } from "@/components/common/EntityCombobox";
import { IdentifierEditor } from "@/components/common/IdentifierEditor";
import { SortableEntityList } from "@/components/common/SortableEntityList";
import PagePicker from "@/components/files/PagePicker";
import CoverImage from "@/components/library/CoverImage";
import CoverPlaceholder from "@/components/library/CoverPlaceholder";
import { LanguageCombobox } from "@/components/library/LanguageCombobox";
import { ReviewPanel } from "@/components/library/ReviewPanel";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  useSetFileCoverFromURL,
  useSetFileCoverPage,
  useUpdateFile,
  useUploadFileCover,
} from "@/hooks/queries/books";
import {
  usePeopleSearch,
  usePublisherSearch,
  type NameOption,
  type NameWithFileCount,
} from "@/hooks/queries/entity-search";
import { usePluginIdentifierTypes } from "@/hooks/queries/plugins";
import { useSetFileReview } from "@/hooks/queries/review";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { useFormDialogClose } from "@/hooks/useFormDialogClose";
import { isDemoModeError, requestErrorMessage } from "@/libraries/api";
import { cn, isPageBasedFileType } from "@/libraries/utils";
import {
  FileRoleMain,
  FileRoleSupplement,
  ReadingDirectionLTR,
  ReadingDirectionRTL,
  type Book,
  type File,
  type FileRole,
  type ReadingDirection,
  type ReviewOverride,
} from "@/types";
import {
  canReadClipboardImage,
  pickCoverImage,
  readClipboardCoverImage,
} from "@/utils/clipboard";
import { fetchCoverInBrowser } from "@/utils/coverLink";
import { fileCoverUrl } from "@/utils/coverUrl";
import {
  isAudiobookFileType,
  isEbookFileType,
  isMainEligibleFileType,
} from "@/utils/fileTypes";
import {
  fileTypeLabel,
  formatCount,
  readingDirectionLabel,
} from "@/utils/format";
import { pageThumbnailSize } from "@/utils/pageUrl";
import { reviewDraftChanged } from "@/utils/review";

interface FileEditDialogProps {
  file: File;
  /** Parent book — used by ReviewPanel for book-level field checks */
  book?: Book;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Called once a change is saved, not when the dialog closes unchanged. */
  onSaved?: () => void;
}

// Extract YYYY-MM-DD from an ISO 8601 date string
const formatDateForInput = (dateString: string | undefined): string => {
  if (!dateString) return "";
  try {
    const date = new Date(dateString);
    return date.toISOString().split("T")[0];
  } catch {
    return "";
  }
};

export function FileEditDialog({
  file,
  book,
  open,
  onOpenChange,
  onSaved,
}: FileEditDialogProps) {
  const filePageUrl = useFilePageUrl();
  const [narrators, setNarrators] = useState<string[]>(
    file.narrators?.map((n) => n.person?.name || "") || [],
  );
  // Memoize the {name}-wrapped items so SortableEntityList sees stable
  // references across renders. Without this, the WeakMap-keyed row id
  // tracker (in SortableEntityList) would assign a new key every render
  // and confuse dnd-kit's drag tracking.
  const narratorItems = useMemo(
    () => narrators.map((n) => ({ name: n })),
    [narrators],
  );
  const isPageBased = isPageBasedFileType(file.file_type);
  // Set to the time of the last cover mutation (upload / set-cover-page) so
  // the preview `<img>` refreshes immediately on save, without waiting for the
  // parent query to refetch the file's new updated_at.
  const [coverChangedAt, setCoverChangedAt] = useState<string | null>(null);
  const coverUrl = fileCoverUrl({
    id: file.id,
    updated_at: coverChangedAt ?? file.updated_at,
  });
  const [coverPagePickerOpen, setCoverPagePickerOpen] = useState(false);
  const [pendingCoverPage, setPendingCoverPage] = useState<number | null>(null);
  // A rejected save stays visible in the dialog so the edits are not lost.
  const [saveError, setSaveError] = useState<string | null>(null);
  const [pendingCoverFile, setPendingCoverFile] =
    useState<globalThis.File | null>(null);
  const [pendingCoverPreview, setPendingCoverPreview] = useState<string | null>(
    null,
  );
  const pendingCoverPreviewRef = useRef<string | null>(null);
  // A cover link the server downloads on save. It and pendingCoverFile are
  // never both set: choosing one clears the other.
  const [pendingCoverLink, setPendingCoverLink] = useState<string | null>(null);
  const [coverLinkPreviewFailed, setCoverLinkPreviewFailed] = useState(false);
  const [coverLinkFormOpen, setCoverLinkFormOpen] = useState(false);
  const [coverLinkDraft, setCoverLinkDraft] = useState("");
  const [coverLinkError, setCoverLinkError] = useState<string | null>(null);
  const coverLinkErrorId = useId();
  // Closing the link field removes the focused input, so focus returns to
  // the From URL button that opened it.
  const fromUrlButtonRef = useRef<HTMLButtonElement>(null);
  const refocusFromUrlRef = useRef(false);
  useEffect(() => {
    if (!coverLinkFormOpen && refocusFromUrlRef.current) {
      refocusFromUrlRef.current = false;
      fromUrlButtonRef.current?.focus();
    }
  }, [coverLinkFormOpen]);
  // True for a whole save, including the browser's fetch of a cover URL
  // before any mutation starts: Save shows its spinner and can't run twice,
  // and no cover can be chosen that the save would then clear. The ref is
  // what async handlers check, since they outlive the render they started in.
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);

  // Identifier state
  const [identifiers, setIdentifiers] = useState<
    Array<{ type: string; value: string }>
  >(file.identifiers?.map((id) => ({ type: id.type, value: id.value })) || []);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // New file metadata fields
  const [name, setName] = useState(file.name || "");
  const [url, setUrl] = useState(file.url || "");
  const [publisher, setPublisher] = useState(file.publisher?.name || "");
  const [releaseDate, setReleaseDate] = useState(
    formatDateForInput(file.release_date),
  );
  const [fileRole, setFileRole] = useState(file.file_role ?? FileRoleMain);
  // Whether the cover section offers an image cover: main files that don't
  // take their cover from a page.
  const canSetCoverImage =
    !isPageBased &&
    file.file_role !== FileRoleSupplement &&
    fileRole !== FileRoleSupplement;
  const canPasteCoverButton = canReadClipboardImage();
  const [showDowngradeConfirm, setShowDowngradeConfirm] = useState(false);
  const [language, setLanguage] = useState(file.language || "");
  // Abridged is intentionally a binary checkbox in the UI, not a three-state
  // control, even though the data model supports true/false/null. Rationale:
  // most books are unabridged, so showing an "Unknown" default on every book
  // would be noisy and users would feel pressure to set it. Marking something
  // as explicitly unabridged through the UI is not exposed — parsers and
  // plugins can still set `false` at the data layer, and those values survive
  // round-trips, but UI-driven edits are opt-in to `true` only.
  //
  // Both `false` and `null` are normalized to the empty "clear" state at
  // init so that accidentally toggling the checkbox off and on doesn't clobber
  // a plugin's explicit `false` value. The backend only receives an update
  // when the user actively checks the box (to set it to `true`) or unchecks
  // after checking (which sends `""` to clear to `null`).
  //
  // If you're tempted to "fix" this by adding a three-state dropdown:
  // this was a deliberate UX simplification.
  const [abridged, setAbridged] = useState<string>(
    file.abridged === true ? "true" : "",
  );
  const [isPreferredCover, setIsPreferredCover] = useState(
    file.is_preferred_cover ?? false,
  );
  // A File with no Reading Direction runs left to right, so that's what the
  // field shows, and it's sent only when changed.
  const [readingDirection, setReadingDirection] = useState<ReadingDirection>(
    file.reading_direction ?? ReadingDirectionLTR,
  );

  const updateFileMutation = useUpdateFile();
  const uploadCoverMutation = useUploadFileCover();
  const setCoverFromURLMutation = useSetFileCoverFromURL();
  const setCoverPageMutation = useSetFileCoverPage();
  const setFileReviewMutation = useSetFileReview();

  // Query for plugin-defined identifier types
  const { data: pluginIdentifierTypes } = usePluginIdentifierTypes();

  // All identifier types available for selection, in display order.
  // Memoized so it can be a stable useEffect dependency without causing
  // an infinite update loop. Plugin-defined types include their pattern so
  // IdentifierEditor can use it for validation.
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

  // Helper to set preview URL and handle cleanup of old URL
  const updatePendingCoverPreview = useCallback((url: string | null) => {
    if (pendingCoverPreviewRef.current) {
      URL.revokeObjectURL(pendingCoverPreviewRef.current);
    }
    pendingCoverPreviewRef.current = url;
    setPendingCoverPreview(url);
  }, []);

  // Cleanup pending cover preview URL on unmount
  useEffect(() => {
    return () => {
      if (pendingCoverPreviewRef.current) {
        URL.revokeObjectURL(pendingCoverPreviewRef.current);
      }
    };
  }, []);

  // Draft review override: undefined until the panel is touched, null after
  // Use automatic. The setFileReview mutation only fires on Save.
  const [draftReviewOverride, setDraftReviewOverride] = useState<
    ReviewOverride | null | undefined
  >(undefined);

  // Store initial values for change detection
  const [initialValues, setInitialValues] = useState<{
    narrators: string[];
    name: string;
    url: string;
    publisher: string;
    releaseDate: string;
    identifiers: Array<{ type: string; value: string }>;
    fileRole: string;
    coverPage: number | null;
    language: string;
    abridged: string;
    readingDirection: ReadingDirection;
    isPreferredCover: boolean;
    /** The file's saved override; null means "auto". */
    reviewOverride: ReviewOverride | null;
  } | null>(null);

  // Track previous open state to detect open transitions.
  // Start with false so that if dialog starts open, we detect it as "just opened".
  const prevOpenRef = useRef(false);

  // Initialize form only when dialog opens (closed->open transition)
  // This preserves user edits when props change while dialog is open
  // Also cleanup blob URLs when dialog closes to prevent memory leaks
  useEffect(() => {
    const justOpened = open && !prevOpenRef.current;
    const justClosed = !open && prevOpenRef.current;
    prevOpenRef.current = open;

    // Cleanup blob URL when dialog closes to prevent memory leak
    if (justClosed) {
      updatePendingCoverPreview(null);
      return;
    }

    // Only initialize when dialog just opened, not on every prop change
    if (!justOpened) return;

    const initialNarrators =
      file.narrators?.map((n) => n.person?.name || "") || [];
    const initialName = file.name || "";
    const initialUrl = file.url || "";
    const initialPublisher = file.publisher?.name || "";
    const initialReleaseDate = formatDateForInput(file.release_date);
    const initialIdentifiers =
      file.identifiers?.map((id) => ({ type: id.type, value: id.value })) || [];
    const initialFileRole = file.file_role ?? FileRoleMain;
    const initialLanguage = file.language || "";
    // Normalize both `false` and `null` to "" — see the useState init above
    // for the reasoning.
    const initialAbridged = file.abridged === true ? "true" : "";

    // Capture the actual override (not the aggregate `reviewed`) so the user
    // can toggle a currently-auto-reviewed file and have that intent persist.
    // null = "auto" (no explicit override).
    const initialReviewOverride: ReviewOverride | null =
      file.review_override ?? null;
    const initialIsPreferredCover = file.is_preferred_cover ?? false;
    const initialReadingDirection =
      file.reading_direction ?? ReadingDirectionLTR;

    setSaveError(null);
    setNarrators(initialNarrators);
    setName(initialName);
    setUrl(initialUrl);
    setPublisher(initialPublisher);
    setReleaseDate(initialReleaseDate);
    setIdentifiers(initialIdentifiers);
    setFileRole(initialFileRole);
    setShowDowngradeConfirm(false);
    setLanguage(initialLanguage);
    setAbridged(initialAbridged);
    setReadingDirection(initialReadingDirection);
    setPendingCoverPage(null);
    setPendingCoverFile(null);
    updatePendingCoverPreview(null);
    setPendingCoverLink(null);
    setCoverLinkPreviewFailed(false);
    setCoverLinkFormOpen(false);
    setCoverLinkDraft("");
    setCoverLinkError(null);
    setDraftReviewOverride(undefined);
    setIsPreferredCover(initialIsPreferredCover);

    // Store initial values for comparison
    setInitialValues({
      narrators: initialNarrators,
      name: initialName,
      url: initialUrl,
      publisher: initialPublisher,
      releaseDate: initialReleaseDate,
      identifiers: initialIdentifiers,
      fileRole: initialFileRole,
      coverPage: file.cover_page ?? null,
      language: initialLanguage,
      abridged: initialAbridged,
      readingDirection: initialReadingDirection,
      isPreferredCover: initialIsPreferredCover,
      reviewOverride: initialReviewOverride,
    });
  }, [open, file, updatePendingCoverPreview]);

  // Compute hasChanges by comparing current values to initial values
  const hasChanges = useMemo(() => {
    if (!initialValues) return false;
    return (
      !equal(narrators, initialValues.narrators) ||
      name !== initialValues.name ||
      url !== initialValues.url ||
      publisher !== initialValues.publisher ||
      releaseDate !== initialValues.releaseDate ||
      !equal(identifiers, initialValues.identifiers) ||
      fileRole !== initialValues.fileRole ||
      language !== initialValues.language ||
      abridged !== initialValues.abridged ||
      readingDirection !== initialValues.readingDirection ||
      pendingCoverFile !== null ||
      pendingCoverLink !== null ||
      (coverLinkFormOpen && coverLinkDraft.trim() !== "") ||
      (pendingCoverPage !== null &&
        pendingCoverPage !== initialValues.coverPage) ||
      isPreferredCover !== initialValues.isPreferredCover ||
      (fileRole !== FileRoleSupplement &&
        reviewDraftChanged(draftReviewOverride, [initialValues.reviewOverride]))
    );
  }, [
    narrators,
    name,
    url,
    publisher,
    releaseDate,
    identifiers,
    fileRole,
    language,
    abridged,
    readingDirection,
    pendingCoverFile,
    pendingCoverLink,
    coverLinkFormOpen,
    coverLinkDraft,
    pendingCoverPage,
    isPreferredCover,
    draftReviewOverride,
    initialValues,
  ]);

  const { requestClose } = useFormDialogClose(open, onOpenChange, hasChanges);

  // Stage an image (chosen, pasted, or read from the clipboard) for upload
  // on save, replacing any staged link and any URL typed in the link field.
  const stageCoverFile = (image: globalThis.File) => {
    setPendingCoverFile(image);
    setPendingCoverLink(null);
    setCoverLinkFormOpen(false);
    setCoverLinkDraft("");
    setCoverLinkError(null);
    // Create preview URL (helper handles cleanup of old URL)
    updatePendingCoverPreview(URL.createObjectURL(image));
  };

  const handleCoverUpload = (event: React.ChangeEvent<HTMLInputElement>) => {
    const uploadedFile = event.target.files?.[0];
    if (!uploadedFile || savingRef.current) return;
    stageCoverFile(uploadedFile);

    // Reset the file input
    if (fileInputRef.current) {
      fileInputRef.current.value = "";
    }
  };

  // A paste anywhere in the dialog that carries an image sets the cover. A
  // paste of text carries no image and goes through to the focused field.
  const handleCoverPaste = (event: React.ClipboardEvent) => {
    // A cover chosen while a save runs would be cleared by it.
    if (!canSetCoverImage || savingRef.current) return;
    // Office apps put a picture of copied text beside the text: pasting into
    // a field means the text.
    const target = event.target instanceof HTMLElement ? event.target : null;
    if (
      target?.closest("input, textarea, [contenteditable]") &&
      event.clipboardData?.types.includes("text/plain")
    ) {
      return;
    }
    const picked = pickCoverImage(Array.from(event.clipboardData?.files ?? []));
    if (picked === null) return;
    event.preventDefault();
    if (picked === "unsupported") {
      toast.error("Paste a JPEG, PNG, or WebP image.");
      return;
    }
    stageCoverFile(picked);
  };

  const handlePasteCoverButton = async () => {
    let picked: globalThis.File | "unsupported" | null;
    try {
      picked = await readClipboardCoverImage();
    } catch (error) {
      toast.error(
        error instanceof DOMException && error.name === "NotAllowedError"
          ? "Shisho wasn't allowed to read the clipboard."
          : "Couldn't read the clipboard.",
      );
      return;
    }
    // The read can wait on a permission prompt; a save started meanwhile
    // would clear what it staged.
    if (savingRef.current) return;
    if (picked === null) {
      toast.error("The clipboard has no image.");
    } else if (picked === "unsupported") {
      toast.error("Paste a JPEG, PNG, or WebP image.");
    } else {
      stageCoverFile(picked);
    }
  };

  const closeCoverLinkForm = () => {
    refocusFromUrlRef.current = true;
    setCoverLinkFormOpen(false);
    setCoverLinkDraft("");
    setCoverLinkError(null);
  };

  // The URL typed in the link field, or null with the field's error shown.
  const readCoverLinkDraft = (): string | null => {
    const link = coverLinkDraft.trim();
    let parsed: URL | null = null;
    try {
      parsed = new URL(link);
    } catch {
      parsed = null;
    }
    if (
      !parsed ||
      (parsed.protocol !== "http:" && parsed.protocol !== "https:")
    ) {
      setCoverLinkError("Enter a URL starting with http:// or https://.");
      return null;
    }
    return link;
  };

  // Stage a cover URL to fetch on save. Only the scheme is checked here; the
  // server decides whether the address is allowed.
  const stageCoverLink = (link: string) => {
    setPendingCoverFile(null);
    updatePendingCoverPreview(null);
    setPendingCoverLink(link);
    setCoverLinkPreviewFailed(false);
    closeCoverLinkForm();
  };

  const handleUseCoverLink = () => {
    if (savingRef.current) return;
    const link = readCoverLinkDraft();
    if (link) stageCoverLink(link);
  };

  const handleCoverPageSelect = (page: number) => {
    // Store the selected page for save
    setPendingCoverPage(page);
    setCoverPagePickerOpen(false);
  };

  const handleSubmit = async () => {
    if (savingRef.current) return;
    savingRef.current = true;
    setSaving(true);
    try {
      await saveChanges();
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  };

  const saveChanges = async () => {
    // A URL typed in the link field but not confirmed with Use URL still
    // counts: Save applies it, or stops with the field's error. The staged
    // cover is read into locals, since state set here lands after this run.
    let coverFileToSave = pendingCoverFile;
    let coverLinkToSave = pendingCoverLink;
    if (canSetCoverImage && coverLinkFormOpen && coverLinkDraft.trim()) {
      const link = readCoverLinkDraft();
      if (!link) return;
      stageCoverLink(link);
      coverFileToSave = null;
      coverLinkToSave = link;
    }

    const payload: {
      file_role?: FileRole;
      name?: string;
      narrators?: string[];
      url?: string;
      publisher?: string;
      release_date?: string;
      language?: string;
      abridged?: string;
      reading_direction?: ReadingDirection;
      identifiers?: Array<{ type: string; value: string }>;
      is_preferred_cover?: boolean;
    } = {};

    // Check if file role changed
    if (fileRole !== (file.file_role ?? FileRoleMain)) {
      // If downgrading to supplement, require confirmation
      if (fileRole === FileRoleSupplement && !showDowngradeConfirm) {
        setShowDowngradeConfirm(true);
        return;
      }
      payload.file_role = fileRole;
    }

    // Check if name changed
    const originalName = file.name || "";
    if (name !== originalName) {
      // The server clears the name on "", and ignores a missing field, which
      // is what JSON makes of undefined.
      payload.name = name.trim();
    }

    // Check if narrators changed
    const originalNarrators =
      file.narrators?.map((n) => n.person?.name || "") || [];
    if (JSON.stringify(narrators) !== JSON.stringify(originalNarrators)) {
      payload.narrators = narrators;
    }

    // Check if URL changed
    const originalUrl = file.url || "";
    if (url !== originalUrl) {
      payload.url = url;
    }

    // Check if publisher changed
    const originalPublisher = file.publisher?.name || "";
    if (publisher !== originalPublisher) {
      payload.publisher = publisher;
    }

    // Check if release date changed
    const originalReleaseDate = formatDateForInput(file.release_date);
    if (releaseDate !== originalReleaseDate) {
      payload.release_date = releaseDate;
    }

    // Check if language changed
    if (language !== initialValues?.language) {
      payload.language = language;
    }

    // Check if abridged changed
    if (abridged !== initialValues?.abridged) {
      payload.abridged = abridged;
    }

    if (readingDirection !== initialValues?.readingDirection) {
      payload.reading_direction = readingDirection;
    }

    // Check if identifiers changed
    const originalIdentifiers =
      file.identifiers?.map((id) => ({ type: id.type, value: id.value })) || [];
    if (JSON.stringify(identifiers) !== JSON.stringify(originalIdentifiers)) {
      payload.identifiers = identifiers;
    }

    // Check if preferred cover changed
    if (isPreferredCover !== initialValues?.isPreferredCover) {
      payload.is_preferred_cover = isPreferredCover;
    }

    setSaveError(null);

    // Only submit if something changed
    let updatedFile: File | undefined;
    // Whether anything was saved, for onSaved.
    let saved = false;
    try {
      if (Object.keys(payload).length > 0) {
        updatedFile = await updateFileMutation.mutateAsync({
          id: file.id,
          payload,
        });
        saved = true;

        // The backend canonicalizes the language tag (e.g. "en-us" → "en-US")
        // and the abridged value. Sync local state with the server's response
        // so the dialog reflects the canonical form without needing a reopen.
        if (updatedFile) {
          const canonicalLanguage = updatedFile.language || "";
          if (canonicalLanguage !== language) {
            setLanguage(canonicalLanguage);
          }
          const canonicalAbridged = updatedFile.abridged === true ? "true" : "";
          if (canonicalAbridged !== abridged) {
            setAbridged(canonicalAbridged);
          }
        }
      }

      // Apply pending cover changes. A file that became a supplement has its
      // cover deleted, so a cover staged before the switch is dropped.
      if (canSetCoverImage && coverFileToSave) {
        await uploadCoverMutation.mutateAsync({
          id: file.id,
          file: coverFileToSave,
        });
        saved = true;
        setCoverChangedAt(new Date().toISOString());
        setPendingCoverFile(null);
      } else if (canSetCoverImage && coverLinkToSave) {
        // The browser tries first; the server downloads the link only when
        // the browser can't read it (see fetchCoverInBrowser).
        const fetched = await fetchCoverInBrowser(coverLinkToSave);
        if (fetched) {
          await uploadCoverMutation.mutateAsync({ id: file.id, file: fetched });
          saved = true;
        } else {
          await setCoverFromURLMutation.mutateAsync({
            id: file.id,
            url: coverLinkToSave,
          });
          saved = true;
        }
        setCoverChangedAt(new Date().toISOString());
        setPendingCoverLink(null);
      } else if (!canSetCoverImage) {
        setPendingCoverFile(null);
        setPendingCoverLink(null);
        updatePendingCoverPreview(null);
      }

      // Compare to initialValues.coverPage (snapshot) instead of file.cover_page (live prop)
      // to stay consistent with hasChanges logic and avoid race conditions with refetches
      if (
        pendingCoverPage !== null &&
        pendingCoverPage !== initialValues?.coverPage
      ) {
        await setCoverPageMutation.mutateAsync({
          id: file.id,
          page: pendingCoverPage,
        });
        saved = true;
        setCoverChangedAt(new Date().toISOString());
        setPendingCoverPage(null);
      }

      // Apply a pending review change: an override, or null to go back to
      // the review criteria. A supplement has no review status, and the server
      // rejects one, so the draft is dropped when the role changes to it.
      if (
        fileRole !== FileRoleSupplement &&
        reviewDraftChanged(draftReviewOverride, [
          initialValues?.reviewOverride ?? null,
        ])
      ) {
        await setFileReviewMutation.mutateAsync({
          fileId: file.id,
          override: draftReviewOverride ?? null,
        });
        saved = true;
      }
    } catch (error) {
      // checkStatus already toasted a Demo Mode rejection; keep the draft
      // open without repeating it inline.
      if (!isDemoModeError(error)) {
        setSaveError(requestErrorMessage(error, "Failed to save file"));
      }
      return;
    }
    if (saved) onSaved?.();

    // Reset initial values so hasChanges becomes false, then close via effect.
    // For coverPage, use pendingCoverPage if set, otherwise keep the current
    // initial value. For language/abridged, use the canonicalized values
    // from the server response when available so hasChanges correctly
    // reflects what's actually persisted.
    const canonicalLanguage = updatedFile?.language || language;
    const canonicalAbridged =
      updatedFile !== undefined
        ? updatedFile.abridged === true
          ? "true"
          : ""
        : abridged;
    setInitialValues({
      narrators: [...narrators],
      name,
      url,
      publisher,
      releaseDate,
      identifiers: [...identifiers],
      fileRole,
      coverPage: pendingCoverPage ?? initialValues?.coverPage ?? null,
      language: canonicalLanguage,
      abridged: canonicalAbridged,
      readingDirection,
      isPreferredCover,
      reviewOverride:
        draftReviewOverride === undefined || fileRole === FileRoleSupplement
          ? (initialValues?.reviewOverride ?? null)
          : draftReviewOverride,
    });
    toast.success("File saved");
    requestClose();
  };

  const isLoading =
    saving ||
    updateFileMutation.isPending ||
    uploadCoverMutation.isPending ||
    setCoverFromURLMutation.isPending ||
    setCoverPageMutation.isPending;

  const isSupplement = file.file_role === FileRoleSupplement;
  const isAudiobook = isAudiobookFileType(file.file_type);

  const canBeMainFile = isMainEligibleFileType(file.file_type);

  // Determine if the preferred cover checkbox should be shown:
  // only when 2+ main (non-supplement) files of the same type category exist.
  const bookFiles = book?.files;
  const showPreferredCover = useMemo(() => {
    if (!bookFiles) return false;
    const inCategory = isAudiobook ? isAudiobookFileType : isEbookFileType;
    const sameCategoryCount = bookFiles.filter(
      (f) => f.file_role === FileRoleMain && inCategory(f.file_type),
    ).length;
    return sameCategoryCount >= 2;
  }, [bookFiles, isAudiobook]);
  const preferredCoverLabel = isAudiobook
    ? "Preferred audiobook cover"
    : "Preferred ebook cover";

  return (
    <FormDialog hasChanges={hasChanges} onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="max-w-3xl overflow-x-hidden"
        onPaste={handleCoverPaste}
      >
        <DialogHeader>
          <DialogTitle>Edit File</DialogTitle>
          <DialogDescription>
            Update file metadata including cover, identifiers, and publishing
            details.
          </DialogDescription>
        </DialogHeader>

        <DialogBody className="space-y-6 min-w-0">
          {/* File Info */}
          <div className="space-y-2">
            <Label>File</Label>
            <div className="flex items-center gap-2 min-w-0">
              <Badge className="text-xs shrink-0" variant="secondary">
                {fileTypeLabel(file.file_type)}
              </Badge>
              <span
                className="text-sm text-muted-foreground truncate"
                title={file.filepath.split("/").pop()}
              >
                {file.filepath.split("/").pop()}
              </span>
            </div>
          </div>

          {/* Name */}
          <div className="space-y-2">
            <Label htmlFor="name">Name</Label>
            <Input
              id="name"
              onChange={(e) => setName(e.target.value)}
              value={name}
            />
          </div>

          {/* File Role */}
          <div className="space-y-2">
            <Label htmlFor="file-role">File Role</Label>
            <Select
              onValueChange={(v) => setFileRole(v as FileRole)}
              value={fileRole}
            >
              <SelectTrigger id="file-role">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  disabled={isSupplement && !canBeMainFile}
                  value={FileRoleMain}
                >
                  Main File
                </SelectItem>
                <SelectItem value={FileRoleSupplement}>Supplement</SelectItem>
              </SelectContent>
            </Select>
            {showDowngradeConfirm && (
              <p className="text-sm text-destructive" role="alert">
                Changing to supplement will clear all metadata (narrators,
                identifiers, publisher, etc.). Click Save again to confirm.
              </p>
            )}
            {isSupplement && !canBeMainFile && (
              <p className="text-sm text-muted-foreground">
                This file type ({fileTypeLabel(file.file_type)}) cannot be
                upgraded to a main file.
              </p>
            )}
          </div>

          {/* Main file only sections */}
          {!isSupplement && fileRole !== FileRoleSupplement && (
            <>
              {/* Cover Image Section - Unified for all file types */}
              <div className="space-y-3">
                <Label>Cover Image</Label>
                <div className="flex items-start gap-4">
                  {/* Cover thumbnail */}
                  <div className="relative group w-28 shrink-0">
                    <div
                      className={cn(
                        "rounded-lg overflow-hidden border border-border bg-muted",
                        isAudiobook ? "aspect-square" : "aspect-[2/3]",
                      )}
                    >
                      {/* Non-page-based: Show pending preview or current cover */}
                      {!isPageBased && (
                        <>
                          {pendingCoverPreview ? (
                            <img
                              alt="Pending cover"
                              className="w-full h-full object-cover"
                              src={pendingCoverPreview}
                            />
                          ) : pendingCoverLink ? (
                            // The browser loads the link only to preview it;
                            // no-referrer keeps this server's address from
                            // the image host and gets past most hotlink
                            // checks. The server does the real download.
                            coverLinkPreviewFailed ? (
                              <CoverPlaceholder
                                className="w-full h-full"
                                variant={isAudiobook ? "audiobook" : "book"}
                              />
                            ) : (
                              <img
                                alt="Pending cover"
                                className="w-full h-full object-cover"
                                onError={() => setCoverLinkPreviewFailed(true)}
                                referrerPolicy="no-referrer"
                                src={pendingCoverLink}
                              />
                            )
                          ) : file.cover_mime_type ||
                            file.cover_image_filename ? (
                            <CoverImage
                              alt="File cover"
                              className="w-full h-full object-cover"
                              key={coverUrl}
                              src={coverUrl}
                            />
                          ) : (
                            <CoverPlaceholder
                              className="w-full h-full"
                              variant={isAudiobook ? "audiobook" : "book"}
                            />
                          )}
                        </>
                      )}
                      {/* Page-based: Show pending page or current cover */}
                      {isPageBased && (
                        <>
                          {pendingCoverPage !== null &&
                          pendingCoverPage !== file.cover_page ? (
                            <img
                              alt="Pending cover page"
                              className="w-full h-full object-cover"
                              src={filePageUrl(
                                file,
                                pendingCoverPage,
                                pageThumbnailSize(300),
                              )}
                            />
                          ) : file.cover_mime_type ||
                            file.cover_image_filename ? (
                            <CoverImage
                              alt="File cover"
                              className="w-full h-full object-cover"
                              key={coverUrl}
                              src={coverUrl}
                            />
                          ) : (
                            <CoverPlaceholder
                              className="w-full h-full"
                              variant="book"
                            />
                          )}
                        </>
                      )}
                    </div>
                    {/* Page number badge */}
                    {isPageBased &&
                      (pendingCoverPage ?? file.cover_page) != null && (
                        <div className="absolute bottom-1.5 left-1.5 px-1.5 py-0.5 rounded bg-black/70 text-white text-xs font-medium">
                          Page {(pendingCoverPage ?? file.cover_page)! + 1}
                        </div>
                      )}
                  </div>

                  {/* Action buttons and status */}
                  <div className="flex min-w-0 flex-1 flex-col items-start gap-2 pt-1">
                    {/* Upload button — hidden for files with page-derived covers */}
                    {!isPageBased && (
                      <>
                        <input
                          accept="image/jpeg,image/png,image/webp"
                          className="hidden"
                          onChange={handleCoverUpload}
                          ref={fileInputRef}
                          type="file"
                        />
                        <Button
                          disabled={isLoading}
                          onClick={() => fileInputRef.current?.click()}
                          size="sm"
                          type="button"
                          variant="outline"
                        >
                          {uploadCoverMutation.isPending ? (
                            <Loader2 className="h-4 w-4 mr-2 animate-spin" />
                          ) : (
                            <Upload className="h-4 w-4 mr-2" />
                          )}
                          {file.cover_mime_type ||
                          file.cover_image_filename ||
                          pendingCoverFile ||
                          pendingCoverLink
                            ? "Replace cover"
                            : "Upload cover"}
                        </Button>
                        {coverLinkFormOpen ? (
                          <div className="w-full max-w-md space-y-1.5">
                            {/* On a phone the field takes its own line, with
                                Use URL and the X below it. */}
                            <div className="flex flex-wrap gap-2">
                              <Input
                                aria-describedby={
                                  coverLinkError ? coverLinkErrorId : undefined
                                }
                                aria-invalid={coverLinkError ? true : undefined}
                                aria-label="Cover image URL"
                                autoFocus
                                className={cn(
                                  "h-8 min-w-0 basis-full sm:basis-0 sm:flex-1",
                                  coverLinkError && "border-destructive",
                                )}
                                inputMode="url"
                                onChange={(e) => {
                                  setCoverLinkDraft(e.target.value);
                                  setCoverLinkError(null);
                                }}
                                onKeyDown={(e) => {
                                  if (e.key === "Enter") {
                                    e.preventDefault();
                                    handleUseCoverLink();
                                  }
                                }}
                                placeholder="https://"
                                value={coverLinkDraft}
                              />
                              <Button
                                disabled={isLoading}
                                onClick={handleUseCoverLink}
                                size="sm"
                                type="button"
                              >
                                Use URL
                              </Button>
                              <Button
                                aria-label="Cancel cover URL"
                                onClick={closeCoverLinkForm}
                                size="sm"
                                type="button"
                                variant="ghost"
                              >
                                <X className="h-4 w-4" />
                              </Button>
                            </div>
                            {coverLinkError && (
                              <p
                                className="text-xs text-destructive"
                                id={coverLinkErrorId}
                              >
                                {coverLinkError}
                              </p>
                            )}
                          </div>
                        ) : (
                          <Button
                            disabled={isLoading}
                            onClick={() => setCoverLinkFormOpen(true)}
                            ref={fromUrlButtonRef}
                            size="sm"
                            type="button"
                            variant="outline"
                          >
                            {setCoverFromURLMutation.isPending ? (
                              <Loader2 className="h-4 w-4 mr-2 animate-spin" />
                            ) : (
                              <LinkIcon className="h-4 w-4 mr-2" />
                            )}
                            From URL
                          </Button>
                        )}
                        {canPasteCoverButton ? (
                          <Button
                            disabled={isLoading}
                            onClick={handlePasteCoverButton}
                            size="sm"
                            type="button"
                            variant="outline"
                          >
                            <ClipboardPaste className="h-4 w-4 mr-2" />
                            Paste image
                          </Button>
                        ) : (
                          <span className="text-xs text-muted-foreground">
                            You can also paste a copied image.
                          </span>
                        )}
                        {pendingCoverLink && coverLinkPreviewFailed && (
                          <span className="text-xs text-muted-foreground">
                            No preview available. Shisho will try to download
                            the image when you save.
                          </span>
                        )}
                      </>
                    )}
                    {/* Select page button */}
                    {isPageBased && (
                      <Button
                        disabled={setCoverPageMutation.isPending}
                        onClick={() => setCoverPagePickerOpen(true)}
                        size="sm"
                        type="button"
                        variant="outline"
                      >
                        {setCoverPageMutation.isPending ? (
                          <Loader2 className="h-4 w-4 mr-2 animate-spin" />
                        ) : (
                          <Image className="h-4 w-4 mr-2" />
                        )}
                        Select page
                      </Button>
                    )}
                    {/* Unsaved indicator */}
                    {((!isPageBased &&
                      (pendingCoverFile || pendingCoverLink)) ||
                      (isPageBased &&
                        pendingCoverPage !== null &&
                        pendingCoverPage !== file.cover_page)) && (
                      <span className="text-xs text-orange-500 font-medium">
                        Unsaved changes
                      </span>
                    )}
                  </div>
                </div>
              </div>

              {/* Page Picker Dialog */}
              {isPageBased && file.page_count != null && (
                <PagePicker
                  currentPage={pendingCoverPage ?? file.cover_page ?? null}
                  file={file}
                  onOpenChange={setCoverPagePickerOpen}
                  onSelect={handleCoverPageSelect}
                  open={coverPagePickerOpen}
                  pageCount={file.page_count}
                  title="Select Cover Page"
                />
              )}

              {/* Preferred cover checkbox — only when 2+ main files of the
                  same type category exist on the book */}
              {showPreferredCover && (
                <div className="space-y-2">
                  <div className="flex items-center gap-2">
                    <Checkbox
                      checked={isPreferredCover}
                      id="preferred-cover"
                      onCheckedChange={(checked) =>
                        setIsPreferredCover(Boolean(checked))
                      }
                    />
                    <Label
                      className="cursor-pointer font-normal text-muted-foreground"
                      htmlFor="preferred-cover"
                    >
                      {preferredCoverLabel}
                    </Label>
                  </div>
                </div>
              )}

              {/* Narrators (only for audiobooks) */}
              {isAudiobook && (
                <div className="space-y-2">
                  <div className="flex items-center justify-between">
                    <Label id="file-narrators-label">Narrators</Label>
                    {narrators.length > 1 && (
                      <Button
                        className="text-xs font-normal text-muted-foreground hover:text-destructive hover:no-underline"
                        onClick={() => setNarrators([])}
                        variant="link"
                      >
                        Clear all
                      </Button>
                    )}
                  </div>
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
                        return usePeopleSearch(file.library_id, open, q);
                      },
                      label: "Narrator",
                      labelId: "file-narrators-label",
                    }}
                    items={narratorItems}
                    onAppend={(next) => {
                      const nextName =
                        "__create" in next ? next.__create : next.name;
                      if (!nextName.trim()) return;
                      if (narrators.includes(nextName)) return;
                      setNarrators([...narrators, nextName]);
                    }}
                    onRemove={(idx) =>
                      setNarrators(narrators.filter((_, i) => i !== idx))
                    }
                    onReorder={(next) => setNarrators(next.map((n) => n.name))}
                  />
                </div>
              )}

              {/* URL */}
              <div className="space-y-2">
                <Label htmlFor="url">URL</Label>
                <Input
                  id="url"
                  onChange={(e) => setUrl(e.target.value)}
                  placeholder="https://..."
                  type="url"
                  value={url}
                />
              </div>

              {/* Language */}
              <div className="space-y-2">
                <Label id="file-language-label">Language</Label>
                <LanguageCombobox
                  label="Language"
                  labelId="file-language-label"
                  libraryId={file.library_id}
                  onChange={setLanguage}
                  value={language}
                />
              </div>

              {/* Reading Direction (Page-based Files only) */}
              {isPageBased && (
                <div className="space-y-2">
                  <Label htmlFor="reading-direction">Reading Direction</Label>
                  <Select
                    onValueChange={(v) =>
                      setReadingDirection(v as ReadingDirection)
                    }
                    value={readingDirection}
                  >
                    <SelectTrigger id="reading-direction">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {(
                        [ReadingDirectionLTR, ReadingDirectionRTL] as const
                      ).map((d) => (
                        <SelectItem key={d} value={d}>
                          {readingDirectionLabel(d)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              )}

              {/* Abridged */}
              <div className="space-y-2">
                <Label>Abridged</Label>
                <div className="flex items-center gap-2">
                  <Checkbox
                    checked={abridged === "true"}
                    id="abridged"
                    onCheckedChange={(checked) =>
                      setAbridged(checked ? "true" : "")
                    }
                  />
                  <Label
                    className="cursor-pointer font-normal text-muted-foreground"
                    htmlFor="abridged"
                  >
                    This is an abridged edition
                  </Label>
                </div>
              </div>

              {/* Publisher */}
              <div className="space-y-2">
                <Label id="file-publisher-label">Publisher</Label>
                <div className="flex items-center gap-2">
                  <div className="flex-1">
                    <EntityCombobox<NameOption>
                      getOptionDescription={(p) => {
                        const c = (p as NameWithFileCount).file_count;
                        return c != null ? formatCount(c, "file") : undefined;
                      }}
                      getOptionKey={(item) => item.name}
                      getOptionLabel={(item) => item.name}
                      hook={function usePublisherOptions(q) {
                        return usePublisherSearch(file.library_id, open, q);
                      }}
                      label="Publisher"
                      labelId="file-publisher-label"
                      onChange={(next) => {
                        const nextName =
                          "__create" in next ? next.__create : next.name;
                        setPublisher(nextName);
                      }}
                      value={publisher ? { name: publisher } : null}
                    />
                  </div>
                  {publisher && (
                    <Button
                      aria-label="Clear publisher"
                      className="cursor-pointer shrink-0"
                      onClick={() => setPublisher("")}
                      size="icon"
                      type="button"
                      variant="ghost"
                    >
                      <X className="h-4 w-4" />
                    </Button>
                  )}
                </div>
              </div>

              {/* Release Date */}
              <div className="space-y-2">
                <Label htmlFor="release-date">Release Date</Label>
                <Input
                  id="release-date"
                  onChange={(e) => setReleaseDate(e.target.value)}
                  placeholder="YYYY-MM-DD"
                  value={releaseDate}
                />
              </div>

              {/* Identifiers */}
              <IdentifierEditor
                identifierTypes={availableIdentifierTypes}
                onChange={setIdentifiers}
                value={identifiers}
              />
            </>
          )}

          {/* Review Panel: controlled, deferred to the Save button. */}
          {(book ?? file.book) && fileRole !== FileRoleSupplement && (
            <ReviewPanel
              book={(book ?? file.book)!}
              draft={draftReviewOverride}
              files={[file]}
              isPending={setFileReviewMutation.isPending}
              onChange={(override) => setDraftReviewOverride(override)}
            />
          )}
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
          <Button disabled={isLoading} onClick={handleSubmit} size="sm">
            {isLoading && <Loader2 className="mr-2 h-3.5 w-3.5 animate-spin" />}
            Save Changes
          </Button>
        </DialogFooter>
      </DialogContent>
    </FormDialog>
  );
}
