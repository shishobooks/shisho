import equal from "fast-deep-equal";
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import { toast } from "sonner";

import ChapterRow from "@/components/files/ChapterRow";
import {
  chaptersToInputArray,
  getNextChapterTitle,
  normalizeChapterOrder,
} from "@/components/files/chapterUtils";
import FetchChaptersDialog from "@/components/files/FetchChaptersDialog";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import QueryError from "@/components/library/QueryError";
import { Button } from "@/components/ui/button";
import {
  useFileChapters,
  useUpdateFileChapters,
} from "@/hooks/queries/chapters";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import {
  FileTypeCBZ,
  FileTypeEPUB,
  FileTypeKePub,
  FileTypePDF,
  IdentifierTypeASIN,
  type Chapter,
  type ChapterInput,
  type File,
} from "@/types";
import { locateTime, timelineTracks } from "@/utils/audioTracks";
import {
  canAddChapters,
  isAudiobookFileType,
  isReflowableFileType,
} from "@/utils/fileTypes";
import { pageThumbnailSize } from "@/utils/pageUrl";

export interface FileChaptersEditorHandle {
  save: () => void;
  cancel: () => void;
  /** Opens the Fetch from Audible dialog; pair with entering edit mode. */
  fetchFromAudible: () => void;
  /** Adds a chapter at the end, in edit mode (page-based files and audiobooks). */
  addChapter: () => void;
  /**
   * Replaces the edited list with `chapters` as an unsaved change, entering
   * edit mode if needed, as Use table of contents page does.
   */
  applyChapters: (chapters: ChapterInput[]) => void;
}

export interface ChaptersActionState {
  isSaving: boolean;
  canSave: boolean;
  hasChanges: boolean;
}

interface FileChaptersEditorProps {
  file: File;
  isEditing: boolean;
  onEditingChange: (editing: boolean) => void;
  onActionStateChange?: (state: ChaptersActionState) => void;
  /**
   * Whether the signed-in user may save chapters (Books Write). When false
   * the uncovered-pages notice is plain text instead of a button.
   */
  canEdit: boolean;
}

/**
 * Chapter shape used inside edit mode. The `_editKey` is a stable client-side
 * identifier assigned when a chapter enters edit state (either by loading from
 * the server or by being added via an Add Chapter button). Using `_editKey` as
 * the React `key` prevents index-based reconciliation bugs where editing one
 * chapter could silently mutate a sibling after a reorder.
 *
 * `_editKey` is stripped before submitting to the server via `stripEditKeys`.
 */
interface EditedChapter extends ChapterInput {
  _editKey: string;
  children: EditedChapter[];
}

// Module-level counter for generating unique edit keys. Keys only need to be
// unique within a single edit session, so a monotonic counter is sufficient.
let editKeyCounter = 0;
const nextEditKey = () => `ek-${++editKeyCounter}`;

// ChapterRow types its chapter as Chapter, but in edit mode every chapter it
// renders, nested ones included, is an EditedChapter carrying its edit key.
const editKeyOf = (chapter: Chapter) =>
  (chapter as unknown as EditedChapter)._editKey;

const toEditedChapters = (chapters: ChapterInput[]): EditedChapter[] =>
  chapters.map((c) => ({
    ...c,
    _editKey: nextEditKey(),
    children: toEditedChapters(c.children ?? []),
  }));

// Destructure-based strip so any future ChapterInput field flows through
// automatically: only _editKey is removed, everything else rides in ...rest.
// children is named explicitly because EditedChapter.children is EditedChapter[]
// while ChapterInput.children is ChapterInput[], so the child list needs its
// own recursive strip to produce a ChapterInput-compatible shape.
const stripEditKeys = (chapters: EditedChapter[]): ChapterInput[] =>
  chapters.map((chapter) => {
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    const { _editKey, children, ...rest } = chapter;
    return {
      ...rest,
      children: stripEditKeys(children),
    };
  });

const FileChaptersEditor = forwardRef<
  FileChaptersEditorHandle,
  FileChaptersEditorProps
>((props, ref) => {
  const { file, isEditing, onEditingChange, onActionStateChange, canEdit } =
    props;
  const chaptersQuery = useFileChapters(file.id);
  const updateChaptersMutation = useUpdateFileChapters(file.id);
  const filePageUrl = useFilePageUrl();

  // State for edited chapters (used in edit mode)
  const [editedChapters, setEditedChapters] = useState<EditedChapter[]>([]);

  // Track validation errors by chapter index (for audiobook timestamp validation)
  const [validationErrors, setValidationErrors] = useState<
    Map<number, boolean>
  >(new Map());

  // Track whether we've initialized edit mode for this editing session
  const editInitializedRef = useRef(false);

  // Store initial chapters for change detection
  const [initialChapters, setInitialChapters] = useState<EditedChapter[]>([]);

  // Audiobook audio playback state
  const audioRef = useRef<HTMLAudioElement>(null);
  const [playingChapterIndex, setPlayingChapterIndex] = useState<number | null>(
    null,
  );
  const playbackTimeoutRef = useRef<number | null>(null);
  // Counts previews, so the waits of one that was stopped or replaced give up.
  const previewRunRef = useRef(0);
  // Removes the listener that plays on into the next Track, so a stopped
  // preview's Track ending later doesn't start another.
  const stopPlayingOnRef = useRef<(() => void) | null>(null);

  const isAudiobook = isAudiobookFileType(file.file_type);
  // Chapter times are the File's; a preview plays the Track a chapter
  // starts in, from the right moment of it.
  const timeline = useMemo(() => timelineTracks(file), [file]);
  // Given to the rows only when there are several, to name each chapter's.
  const rowTracks = timeline.length > 1 ? timeline : undefined;

  // Whether the Fetch from Audible dialog is open, and its key, which each
  // open changes so the dialog starts fresh and looks its ASIN up again
  // rather than showing the last lookup, a failed one included.
  const [isFetchDialogOpen, setIsFetchDialogOpen] = useState(false);
  const [fetchDialogKey, setFetchDialogKey] = useState(0);

  const chapters = useMemo(
    () => chaptersQuery.data ?? [],
    [chaptersQuery.data],
  );

  // ASIN from the file's identifiers, used to prefill the Fetch dialog
  const audibleAsin = useMemo(() => {
    const asinIdentifier = file.identifiers?.find(
      (id) => id.type === IdentifierTypeASIN,
    );
    return asinIdentifier?.value;
  }, [file.identifiers]);

  // Initialize editedChapters when entering edit mode
  useEffect(() => {
    if (isEditing && !editInitializedRef.current && chapters.length > 0) {
      const chaptersAsInput = toEditedChapters(chaptersToInputArray(chapters));
      setEditedChapters(chaptersAsInput);
      setInitialChapters(chaptersAsInput);
      editInitializedRef.current = true;
    }
    if (!isEditing) {
      editInitializedRef.current = false;
      setInitialChapters([]);
      setValidationErrors(new Map()); // Clear validation errors when exiting edit mode
    }
    // chapters reference changes when chaptersQuery.data changes, which is what we want
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isEditing, chaptersQuery.data]);

  // Compute whether any validation errors exist
  const hasValidationErrors = Array.from(validationErrors.values()).some(
    (hasError) => hasError,
  );

  // Edit keys of EPUB and KePub headings (chapters without an href) whose chapters
  // were all deleted in this edit. A nav heading cannot stand with nothing
  // under it, so downloads would drop it; saving waits until the user
  // deletes it instead of the heading disappearing on its own. A heading
  // the book already leaves empty is not flagged. Chapters from a sidecar
  // or plugin can lack an href without being headings; they are flagged
  // too, which only asks for an extra delete.
  const emptiedHeadings = useMemo(() => {
    const emptied = new Set<string>();
    if (
      !isEditing ||
      (file.file_type !== FileTypeEPUB && file.file_type !== FileTypeKePub)
    )
      return emptied;
    const hadChildren = new Set<string>();
    const index = (chapters: EditedChapter[]) => {
      for (const c of chapters) {
        if (c.children.length > 0) hadChildren.add(c._editKey);
        index(c.children);
      }
    };
    const walk = (chapters: EditedChapter[]) => {
      for (const c of chapters) {
        if (!c.href && c.children.length === 0 && hadChildren.has(c._editKey)) {
          emptied.add(c._editKey);
        }
        walk(c.children);
      }
    };
    index(initialChapters);
    walk(editedChapters);
    return emptied;
  }, [isEditing, file.file_type, initialChapters, editedChapters]);
  const canSave =
    isEditing && !hasValidationErrors && emptiedHeadings.size === 0;

  /**
   * Stops audio playback and clears the playback timeout.
   */
  const handleAudioStop = useCallback(() => {
    previewRunRef.current += 1;
    if (playbackTimeoutRef.current) {
      clearTimeout(playbackTimeoutRef.current);
      playbackTimeoutRef.current = null;
    }
    stopPlayingOnRef.current?.();
    stopPlayingOnRef.current = null;
    if (audioRef.current) {
      audioRef.current.pause();
    }
    setPlayingChapterIndex(null);
  }, []);

  /**
   * Starts audio playback at a chapter's timestamp, in the Track the
   * timestamp falls in, and stops it after 10 seconds. A Track that ends
   * before then hands on to the next one, from its start, so a preview
   * crossing a Track boundary keeps playing.
   *
   * Note: Setting currentTime triggers a seek operation. The audio may not
   * have enough data buffered at the target position to play immediately.
   * We need to wait for both the seek to complete AND the audio to have
   * enough data (canplay event) before calling play(). A Track the element
   * doesn't hold yet loads first, since it can't seek before its metadata.
   */
  const handleAudioPlay = useCallback(
    (chapterIndex: number, timestampMs: number) => {
      // Stop any current playback first
      handleAudioStop();

      const audio = audioRef.current;
      if (!audio) return;
      const run = previewRunRef.current;
      const isCurrent = () => previewRunRef.current === run;

      // Gives up on a preview that never got going.
      const failPreview = () => {
        setPlayingChapterIndex(null);
        toast.error("Unable to play audio preview", {
          description: "The audio codec may not be supported by your browser.",
        });
      };

      // Plays the Track at index from offsetSeconds.
      const playTrack = (index: number, offsetSeconds: number) => {
        // Starts playback, and with the first Track the auto-stop timer.
        const startPlayback = () => {
          audio.play().catch((error: Error) => {
            // Ignore AbortError - this happens when pause() interrupts play()
            if (error.name !== "AbortError") {
              console.error("Audio playback error:", error);
            }
          });

          // Auto-stop after 10 seconds
          if (playbackTimeoutRef.current === null) {
            playbackTimeoutRef.current = window.setTimeout(() => {
              handleAudioStop();
            }, 10000);
          }
        };

        // Track if playback has started to avoid duplicate starts
        let playbackStarted = false;

        // Try to play, waiting for audio to be ready if needed. readyState >= 3
        // (HAVE_FUTURE_DATA) means we have enough data to play.
        const tryPlay = () => {
          if (playbackStarted || !isCurrent()) return;

          if (audio.readyState >= 3) {
            playbackStarted = true;
            startPlayback();
          } else {
            // Wait for canplay event which fires when readyState >= 3
            const onCanPlay = () => {
              audio.removeEventListener("canplay", onCanPlay);
              if (playbackStarted || !isCurrent()) return;
              playbackStarted = true;
              startPlayback();
            };
            audio.addEventListener("canplay", onCanPlay);

            // Timeout fallback: if canplay doesn't fire within 5 seconds,
            // the audio codec may not be supported. Reset and show error.
            setTimeout(() => {
              audio.removeEventListener("canplay", onCanPlay);
              if (!playbackStarted && isCurrent()) failPreview();
            }, 5000);
          }
        };

        // Go to the moment in the Track, then play once the seek completes.
        const seekAndPlay = () => {
          audio.currentTime = offsetSeconds;

          // If seeking, wait for seek to complete first, then check if playable
          if (audio.seeking) {
            const onSeeked = () => {
              audio.removeEventListener("seeked", onSeeked);
              tryPlay();
            };
            audio.addEventListener("seeked", onSeeked);

            // Timeout fallback: if seeking doesn't complete within 5 seconds,
            // the audio codec may not be supported. Reset and show error.
            setTimeout(() => {
              if (!playbackStarted && audio.seeking) {
                audio.removeEventListener("seeked", onSeeked);
                if (isCurrent()) failPreview();
              }
            }, 5000);
          } else {
            // Not seeking, try to play immediately
            tryPlay();
          }
        };

        // When this Track ends, the next one plays on from its start.
        const onEnded = () => {
          audio.removeEventListener("ended", onEnded);
          stopPlayingOnRef.current = null;
          if (isCurrent() && index + 1 < timeline.length) {
            playTrack(index + 1, 0);
          }
        };
        audio.addEventListener("ended", onEnded);
        stopPlayingOnRef.current = () =>
          audio.removeEventListener("ended", onEnded);

        const url = timeline[index]?.url;
        if (url && audio.getAttribute("src") !== url) audio.src = url;
        if (audio.readyState >= audio.HAVE_METADATA) {
          seekAndPlay();
        } else {
          // Whether this Track loaded, not the element: by the time the
          // wait runs out, it may be loading the next Track.
          let loaded = false;
          const onLoadedMetadata = () => {
            loaded = true;
            audio.removeEventListener("loadedmetadata", onLoadedMetadata);
            if (isCurrent()) seekAndPlay();
          };
          audio.addEventListener("loadedmetadata", onLoadedMetadata);
          setTimeout(() => {
            if (!loaded) {
              audio.removeEventListener("loadedmetadata", onLoadedMetadata);
              if (isCurrent()) failPreview();
            }
          }, 5000);
        }
      };

      const { index, offsetSeconds } = locateTime(timeline, timestampMs / 1000);
      playTrack(index, offsetSeconds);
      setPlayingChapterIndex(chapterIndex);
    },
    [handleAudioStop, timeline],
  );

  /**
   * Handles play from ChapterRow, which passes both chapterIndex and timestampMs.
   * Uses the passed timestamp directly (no lookup needed).
   */
  const handleChapterPlay = useCallback(
    (chapterIndex: number, timestampMs: number) => {
      handleAudioPlay(chapterIndex, timestampMs);
    },
    [handleAudioPlay],
  );

  // Cleanup playback timeout on unmount
  useEffect(() => {
    return () => {
      if (playbackTimeoutRef.current) {
        clearTimeout(playbackTimeoutRef.current);
      }
    };
  }, []);

  // Stop playback when entering edit mode
  useEffect(() => {
    if (isEditing) {
      handleAudioStop();
    }
  }, [isEditing, handleAudioStop]);

  /**
   * Handles validation state changes from ChapterRow.
   * Updates the validationErrors map with the chapter's validation state.
   */
  const handleValidationChange = (index: number, hasError: boolean) => {
    setValidationErrors((prev) => {
      const next = new Map(prev);
      if (hasError) {
        next.set(index, true);
      } else {
        next.delete(index);
      }
      return next;
    });
  };

  /**
   * Applies chapters from the Fetch from Audible or Use table of contents page
   * dialog. Replaces editedChapters with the incoming chapters, and enters
   * edit mode if not already editing. Sets initialChapters so Cancel
   * reverts correctly.
   */
  const handleApplyChapters = useCallback(
    (chapters: ChapterInput[]) => {
      const newEdited = toEditedChapters(chapters);
      setEditedChapters(newEdited);
      // Every row is replaced, so errors typed into the old rows go too.
      setValidationErrors(new Map());
      // The applied rows are the draft now, so a refetch of the list (which
      // starts edit mode over only when it isn't marked as started) can't
      // replace them, even when the list was empty.
      editInitializedRef.current = true;
      if (!isEditing) {
        setInitialChapters(
          toEditedChapters(chaptersToInputArray(chaptersQuery.data ?? [])),
        );
        onEditingChange(true);
      }
    },
    [isEditing, chaptersQuery.data, onEditingChange],
  );

  /**
   * Handles clicking the uncovered pages warning for page-based files.
   * Adds a new chapter at page 0 and enters edit mode.
   */
  const handleAddChapterAtPageZero = () => {
    const newChapter: EditedChapter = {
      title: "",
      start_page: 0,
      children: [],
      _editKey: nextEditKey(),
    };
    // Prepend the new chapter to existing chapters
    const existingChaptersAsInputs = toEditedChapters(
      chaptersToInputArray(chapters),
    );
    setEditedChapters([newChapter, ...existingChaptersAsInputs]);
    setInitialChapters(existingChaptersAsInputs); // Initial is the existing chapters
    editInitializedRef.current = true;
    onEditingChange(true);
  };

  /**
   * Handles saving edited chapters. Normalizes chapter order (page-based
   * sorted by start_page, audiobooks sorted by start_timestamp_ms) before the
   * mutation fires so out-of-order edits can't land in the DB, then strips
   * client-only `_editKey` fields before sending to the server.
   */
  const handleSave = () => {
    if (!canSave) return;
    const normalized = normalizeChapterOrder(
      stripEditKeys(editedChapters),
      file.file_type,
    );
    updateChaptersMutation.mutate(
      { chapters: normalized },
      {
        onSuccess: () => {
          toast.success("Chapters saved");
          onEditingChange(false);
        },
        onError: (error) => {
          toastRequestError(error, "Failed to save chapters");
        },
      },
    );
  };

  /**
   * Handles canceling edit mode.
   */
  const handleCancel = () => {
    // A Fetch from Audible still waiting for the chapters to load is
    // canceled too, so it doesn't open once they arrive.
    setIsFetchDialogOpen(false);
    setEditedChapters([]);
    editInitializedRef.current = false;
    onEditingChange(false);
  };

  // Expose save/cancel methods to parent via ref
  useImperativeHandle(
    ref,
    () => ({
      save: handleSave,
      cancel: handleCancel,
      fetchFromAudible: () => {
        setFetchDialogKey((key) => key + 1);
        setIsFetchDialogOpen(true);
      },
      addChapter: () => {
        if (!canAddChapters(file.file_type)) return;
        if (isAudiobook) handleAddAudioChapter();
        else handleAddChapter();
      },
      applyChapters: handleApplyChapters,
    }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [editedChapters, canSave, handleApplyChapters],
  );

  // Compute whether chapters have been modified
  const hasChanges = useMemo(() => {
    if (!isEditing) return false;
    return !equal(editedChapters, initialChapters);
  }, [isEditing, editedChapters, initialChapters]);

  // Report action state changes to parent
  useEffect(() => {
    onActionStateChange?.({
      isSaving: updateChaptersMutation.isPending,
      canSave,
      hasChanges,
    });
  }, [
    updateChaptersMutation.isPending,
    canSave,
    hasChanges,
    isEditing,
    onActionStateChange,
  ]);

  /**
   * Reorders edited chapters by start_page. Fired from ChapterRow's `onBlur`
   * only on "commit" actions: the page input's real onBlur, and picker
   * selection. The +/- buttons intentionally do NOT trigger this, so rapid
   * button clicks don't swap chapter positions mid-stream (which made the
   * next click land on a different chapter; see the regression test).
   */
  const handleBlurReorder = useCallback(() => {
    setEditedChapters((prev) => {
      const sorted = [...prev].sort(
        (a, b) => (a.start_page ?? 0) - (b.start_page ?? 0),
      );
      return sorted;
    });
  }, []);

  /**
   * Reorders edited chapters by start_timestamp_ms on an audiobook timestamp commit.
   * Also stops playback since reordering invalidates playingChapterIndex.
   */
  const handleTimestampBlurReorder = useCallback(() => {
    handleAudioStop();
    setEditedChapters((prev) =>
      [...prev].sort(
        (a, b) => (a.start_timestamp_ms ?? 0) - (b.start_timestamp_ms ?? 0),
      ),
    );
  }, [handleAudioStop]);

  /**
   * Handles adding a new chapter for page-based files.
   * Defaults:
   * - Start page: last chapter's start_page + 1 (or 0 if no chapters),
   *   never past the file's last page
   * - Title: pattern detection from last chapter title
   */
  const handleAddChapter = () => {
    const lastChapter = editedChapters[editedChapters.length - 1];
    let startPage = lastChapter ? (lastChapter.start_page ?? 0) + 1 : 0;
    if (file.page_count) {
      startPage = Math.min(startPage, file.page_count - 1);
    }
    const title = lastChapter ? getNextChapterTitle(lastChapter.title) : "";

    const newChapter: EditedChapter = {
      title,
      start_page: startPage,
      children: [],
      _editKey: nextEditKey(),
    };

    setEditedChapters((prev) => [...prev, newChapter]);
  };

  /**
   * Handles adding a new chapter for audiobook files.
   * Defaults:
   * - Start timestamp: last chapter's start_timestamp_ms + 1000 (or 0 if no chapters)
   * - Title: pattern detection from last chapter title
   */
  const handleAddAudioChapter = () => {
    const lastChapter = editedChapters[editedChapters.length - 1];
    const startTimestampMs = lastChapter
      ? (lastChapter.start_timestamp_ms ?? 0) + 1000
      : 0;
    const title = lastChapter ? getNextChapterTitle(lastChapter.title) : "";

    const newChapter: EditedChapter = {
      title,
      start_timestamp_ms: startTimestampMs,
      children: [],
      _editKey: nextEditKey(),
    };

    setEditedChapters((prev) => [...prev, newChapter]);
  };

  /**
   * Updates a chapter's title at a specific path in the tree.
   * For Reflowable files, chapters can be nested, so we need to handle the path.
   */
  const updateChapterTitle = (
    chapters: EditedChapter[],
    index: number,
    title: string,
  ): EditedChapter[] => {
    return chapters.map((chapter, i) => {
      if (i === index) {
        return { ...chapter, title };
      }
      return chapter;
    });
  };

  /**
   * Updates a chapter's start_page at a specific index.
   */
  const updateChapterStartPage = (
    chapters: EditedChapter[],
    index: number,
    startPage: number,
  ): EditedChapter[] => {
    return chapters.map((chapter, i) => {
      if (i === index) {
        return { ...chapter, start_page: startPage };
      }
      return chapter;
    });
  };

  /**
   * Updates a chapter's start_timestamp_ms at a specific index.
   */
  const updateChapterStartTimestamp = (
    chapters: EditedChapter[],
    index: number,
    startTimestampMs: number,
  ): EditedChapter[] => {
    return chapters.map((chapter, i) => {
      if (i === index) {
        return { ...chapter, start_timestamp_ms: startTimestampMs };
      }
      return chapter;
    });
  };

  /**
   * Deletes a chapter at a specific index from the array.
   * For Reflowable chapters with children, this also removes all descendants.
   */
  const deleteChapter = (
    chapters: EditedChapter[],
    index: number,
  ): EditedChapter[] => {
    return chapters.filter((_, i) => i !== index);
  };

  /**
   * Applies update to the chapter at path (child indexes from the top
   * level down), replacing it with the result or removing it when the
   * result is null. Reflowable chapters nest to any depth.
   */
  const updateChapterAt = (
    chapters: EditedChapter[],
    path: number[],
    update: (chapter: EditedChapter) => EditedChapter | null,
  ): EditedChapter[] => {
    const [index, ...rest] = path;
    return chapters.flatMap((chapter, i) => {
      if (i !== index) return [chapter];
      if (rest.length > 0) {
        return [
          {
            ...chapter,
            children: updateChapterAt(chapter.children, rest, update),
          },
        ];
      }
      const updated = update(chapter);
      return updated ? [updated] : [];
    });
  };

  const handleTitleChangeAt = (path: number[], title: string) => {
    setEditedChapters((prev) =>
      updateChapterAt(prev, path, (chapter) => ({ ...chapter, title })),
    );
  };

  const handleDeleteAt = (path: number[]) => {
    setEditedChapters((prev) => updateChapterAt(prev, path, () => null));
  };

  /**
   * The notice that pages before the first chapter are in no chapter
   * (display uses 1-indexed page numbers). Clicking it adds a chapter for
   * them, so read-only users get a plain notice instead of a button. It
   * shows while editing too, so a new list's gap shows before Save.
   */
  const renderUncoveredPages = (firstStartPage: number, onAdd: () => void) => {
    const content = (
      <>
        <img
          alt="Page 1"
          className="h-[60px] w-auto rounded border border-border object-contain bg-muted"
          src={filePageUrl(file, 0, pageThumbnailSize(90))}
        />
        <div className="flex-1 min-w-0">
          <span className="text-amber-600 dark:text-amber-400 font-medium">
            Pages 1-{firstStartPage.toLocaleString()} not in any chapter
          </span>
          {canEdit && (
            <p className="text-muted-foreground text-sm mt-0.5">
              Click to add chapter
            </p>
          )}
        </div>
      </>
    );
    const baseClass =
      "w-full flex items-center gap-3 py-2 px-3 mb-2 border border-amber-500/50 bg-amber-500/10 rounded-md text-left";
    return canEdit ? (
      <Button
        className={cn(baseClass, "hover:bg-amber-500/20 transition-colors")}
        onClick={onAdd}
        variant="unstyled"
      >
        {content}
      </Button>
    ) : (
      <div className={baseClass}>{content}</div>
    );
  };

  /**
   * Renders the edit-mode UI: optional Reflowable notice, hidden audio
   * element for audiobooks, and the mapped ChapterRow list. Add chapter and Fetch
   * from Audible live in the file page's chapter bar, through the handle.
   * Shared between two call sites, the main `isEditing` branch and the
   * empty-state branch once a chapter is added or fetched, so prop changes
   * only need to land in one place.
   */
  const renderEditedChapters = () => {
    const isReflowable = isReflowableFileType(file.file_type);
    const isPageBased =
      file.file_type === FileTypeCBZ || file.file_type === FileTypePDF;
    // The edited list is sorted by start page only on blur, so its first
    // chapter is the one with the lowest start page.
    const editedFirstStartPage = Math.min(
      Infinity,
      ...editedChapters.map((c) => c.start_page ?? Infinity),
    );
    const maxDurationMs = file.audiobook_duration_seconds
      ? file.audiobook_duration_seconds * 1000
      : undefined;

    return (
      <div>
        {/* Reflowable limitation notice */}
        {isReflowable && (
          <div className="mb-4 p-3 rounded-md bg-muted border border-border text-sm text-muted-foreground">
            Currently, only renaming and deleting existing chapters is supported
            for EPUB, MOBI, and AZW3 files. Adding new chapters and reordering
            chapters is on the roadmap.
          </div>
        )}

        {/* Hidden audio element for audiobook previews, pointed at a Track
            as each preview starts */}
        {isAudiobook && <audio ref={audioRef} />}

        {editedChapters.length === 0 && (
          <p className="py-8 text-center text-sm text-muted-foreground">
            No chapters
          </p>
        )}

        {isPageBased &&
          Number.isFinite(editedFirstStartPage) &&
          editedFirstStartPage > 0 &&
          renderUncoveredPages(editedFirstStartPage, () =>
            setEditedChapters((prev) => [
              {
                title: "",
                start_page: 0,
                children: [],
                _editKey: nextEditKey(),
              },
              ...prev,
            ]),
          )}

        {editedChapters.map((chapter, index) => (
          <ChapterRow
            chapter={chapter as unknown as Chapter}
            chapterIndex={isAudiobook ? index : undefined}
            depth={0}
            editKeyOf={editKeyOf}
            file={file}
            fileType={file.file_type}
            isEditing={true}
            isEmptiedHeading={
              isReflowable
                ? (c) => emptiedHeadings.has(editKeyOf(c))
                : undefined
            }
            key={chapter._editKey}
            maxDurationMs={isAudiobook ? maxDurationMs : undefined}
            onBlur={
              isPageBased
                ? handleBlurReorder
                : isAudiobook
                  ? handleTimestampBlurReorder
                  : undefined
            }
            onDelete={() =>
              setEditedChapters((prev) => deleteChapter(prev, index))
            }
            onDeleteAt={isReflowable ? handleDeleteAt : undefined}
            onPlay={isAudiobook ? handleChapterPlay : undefined}
            onStartPageChange={
              isPageBased
                ? (page) =>
                    setEditedChapters((prev) =>
                      updateChapterStartPage(prev, index, page),
                    )
                : undefined
            }
            onStartTimestampChange={
              isAudiobook
                ? (ms) =>
                    setEditedChapters((prev) =>
                      updateChapterStartTimestamp(prev, index, ms),
                    )
                : undefined
            }
            onStop={isAudiobook ? handleAudioStop : undefined}
            onTitleChange={(title) =>
              setEditedChapters((prev) =>
                updateChapterTitle(prev, index, title),
              )
            }
            onTitleChangeAt={isReflowable ? handleTitleChangeAt : undefined}
            onValidationChange={
              isAudiobook
                ? (_chapterId, hasError) =>
                    handleValidationChange(index, hasError)
                : undefined
            }
            pageCount={isPageBased ? (file.page_count ?? 0) : undefined}
            path={[index]}
            playingChapterIndex={isAudiobook ? playingChapterIndex : undefined}
            tracks={rowTracks}
          />
        ))}
      </div>
    );
  };

  // The Fetch from Audible dialog (audiobooks only) sits beside whichever view
  // renders, so it stays mounted through its exit animation when applying
  // swaps the empty state for the edited rows. It waits for the chapters to
  // load: rows applied before they arrive would be replaced by them.
  const fetchDialog = isAudiobook && canEdit && chaptersQuery.data && (
    <FetchChaptersDialog
      editedChapters={
        isEditing
          ? stripEditKeys(editedChapters)
          : chaptersToInputArray(chaptersQuery.data ?? [])
      }
      fileDurationMs={(file.audiobook_duration_seconds ?? 0) * 1000}
      hasChanges={hasChanges}
      initialAsin={audibleAsin}
      key={fetchDialogKey}
      onApply={handleApplyChapters}
      onOpenChange={setIsFetchDialogOpen}
      open={isFetchDialogOpen}
    />
  );

  const renderView = () => {
    // Loading state
    if (chaptersQuery.isLoading) {
      return (
        <div className="py-8 flex justify-center">
          <LoadingSpinner />
        </div>
      );
    }

    // Error state
    if (chaptersQuery.error && !chaptersQuery.data) {
      return (
        <QueryError
          className="my-4"
          fallback="Failed to load chapters"
          query={chaptersQuery}
        />
      );
    }

    // Empty state (or edit mode once a chapter is added or fetched). The
    // file page's chapter bar holds Add chapter and Fetch from Audible.
    if (chapters.length === 0) {
      if (isEditing && editedChapters.length > 0) {
        return renderEditedChapters();
      }

      return (
        <p className="py-8 text-center text-sm text-muted-foreground">
          No chapters
        </p>
      );
    }

    // Check for uncovered pages (first chapter starts after page 0)
    const isPageBased =
      file.file_type === FileTypeCBZ || file.file_type === FileTypePDF;
    const firstChapterStartPage =
      isPageBased && chapters.length > 0 ? chapters[0].start_page : null;
    const hasUncoveredPages =
      firstChapterStartPage != null && firstChapterStartPage > 0;

    // Edit mode rendering
    if (isEditing) {
      return renderEditedChapters();
    }

    // Chapter list (view mode)
    return (
      <div>
        {/* Hidden audio element for audiobook previews, pointed at a Track
            as each preview starts */}
        {isAudiobook && <audio ref={audioRef} />}

        {hasUncoveredPages &&
          renderUncoveredPages(
            firstChapterStartPage,
            handleAddChapterAtPageZero,
          )}

        {chapters.map((chapter, index) => (
          <ChapterRow
            bookId={file.book_id}
            chapter={chapter}
            chapterIndex={isAudiobook ? index : undefined}
            depth={0}
            file={file}
            fileType={file.file_type}
            isEditing={false}
            key={chapter.id}
            libraryId={file.library_id}
            onPlay={isAudiobook ? handleChapterPlay : undefined}
            onStop={isAudiobook ? handleAudioStop : undefined}
            playingChapterIndex={isAudiobook ? playingChapterIndex : undefined}
            tracks={rowTracks}
          />
        ))}
      </div>
    );
  };

  return (
    <>
      {renderView()}
      {fetchDialog}
    </>
  );
});

FileChaptersEditor.displayName = "FileChaptersEditor";

export default FileChaptersEditor;
