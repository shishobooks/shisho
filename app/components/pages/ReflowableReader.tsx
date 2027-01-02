import {
  AlertCircle,
  Bookmark,
  BookmarkPlus,
  ChevronLeft,
  ChevronRight,
  NotebookPen,
  Redo2,
  Settings,
  Undo2,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { toast } from "sonner";

import { useTheme } from "@/components/contexts/Theme/context";
import AnnotationNoteDialog from "@/components/library/AnnotationNoteDialog";
import AnnotationsSheet from "@/components/library/AnnotationsSheet";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import ProgressMarks from "@/components/library/ProgressMarks";
import {
  HighlightPopover,
  OVER_BOOK,
  SelectionToolbar,
} from "@/components/library/ReaderAnnotationPopovers";
import ReaderChapterSelect from "@/components/library/ReaderChapterSelect";
import ReaderHeaderTitle from "@/components/library/ReaderHeaderTitle";
import ReaderSearch, {
  type ReaderSearchHandle,
} from "@/components/library/ReaderSearch";
import ReaderSettingsPanel from "@/components/library/ReaderSettingsPanel";
import ReaderTooltip from "@/components/library/ReaderTooltip";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Popover,
  PopoverAnchor,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Switch } from "@/components/ui/switch";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  useCreateAnnotation,
  useDeleteAnnotation,
  useFileAnnotations,
  useUpdateAnnotation,
} from "@/hooks/queries/annotations";
import { useFileTextLengths } from "@/hooks/queries/reading";
import {
  useReflowableBook,
  type ReflowableBook,
} from "@/hooks/queries/reflowable";
import {
  useUpdateUserSettings,
  useUserSettings,
} from "@/hooks/queries/settings";
import { isMouseMove, useAutoHideChrome } from "@/hooks/useAutoHideChrome";
import { useFoliateHighlights } from "@/hooks/useFoliateHighlights";
import { useImportedFonts, useImportedFontUrl } from "@/hooks/useImportedFonts";
import { useLocationHistory } from "@/hooks/useLocationHistory";
import { usePageTitle } from "@/hooks/usePageTitle";
import { useReaderSettings } from "@/hooks/useReaderSettings";
import { useReadingProgress } from "@/hooks/useReadingProgress";
import { useSavedPosition } from "@/hooks/useSavedPosition";
import { createSwipeHandlers, isZoomed } from "@/hooks/useSwipeTurn";
import {
  annotationText,
  annotationTitle,
  bookmarkText,
  frameRectToScreen,
  isBookmark,
  isHighlight,
  isUnfound,
  newClientId,
  textBoundRange,
  type ScreenRect,
} from "@/libraries/annotations";
import {
  requestErrorMessage,
  ShishoAPIError,
  toastRequestError,
} from "@/libraries/api";
import type { FoliateEPUB } from "@/libraries/foliate/epub.js";
import * as CFI from "@/libraries/foliate/epubcfi.js";
import type { FoliateMOBI } from "@/libraries/foliate/mobi.js";
import { openRangeEPUB } from "@/libraries/rangeEpub";
import { BuildTimeoutError, RangeFile } from "@/libraries/rangeFile";
import { openRangeMOBI } from "@/libraries/rangeMobi";
import {
  chapterMarks as findChapterMarks,
  type ChapterMark,
  type FoliateBook,
} from "@/libraries/readerChapterMarks";
import { fontFaceFor } from "@/libraries/readerFonts";
import { footnoteText, isFootnoteReference } from "@/libraries/readerFootnotes";
import {
  footnoteStyle,
  IMPORTED_FONT_PREFIX,
  pageSettingsFor,
  readerCSS,
  readerLayout,
  recordBookAlignment,
  SEARCH_PANEL_BAND,
} from "@/libraries/readerSettings";
import { measureByText } from "@/libraries/readerTextLengths";
import { ACTIVITY_EVENTS } from "@/libraries/readingSession";
import { cn } from "@/libraries/utils";
import { canKeepWholeBook } from "@/libraries/wholeBook";
import {
  AnnotationColorYellow,
  AnnotationKindBookmark,
  AnnotationKindHighlight,
  FileTypeEPUB,
  FileTypeKePub,
  type AnnotationColor,
  type AnnotationResponse,
  type File,
  type ReadingPosition,
  type UserSettingsPayload,
} from "@/types";
import { fileTitle } from "@/utils/format";
import {
  readerAtEnd,
  withinFirstScreen,
  type EndRenderer,
} from "@/utils/readerEnd";
import { pageTurnForKey, searchShortcutForKey } from "@/utils/readerKeys";
import { reflowableOpenTarget } from "@/utils/readingPosition";

import "@/libraries/foliate/view.js";

interface ReflowableReaderProps {
  file: File;
  bookTitle?: string;
}

interface TocEntry {
  label: string;
  // Empty for a heading, which has no location to jump to.
  href: string;
  depth: number;
}

interface RelocateDetail {
  fraction: number;
  tocItem?: { label?: string; href?: string } | null;
  cfi?: string;
  section?: { current?: number } | null;
  // Why foliate moved (a Shisho patch in view.js). "anchor" is a re-layout
  // that keeps the place, such as a resize or a font change.
  reason?: string;
}

// What foliate draws a section's annotations with (overlayer.js).
interface FoliateOverlayer {
  hitTestAll?: (point: { x: number; y: number }) => Array<[string, Range]>;
}

type FoliateRenderer = EndRenderer & {
  page?: number;
  getContents?: () => Array<{
    doc: Document;
    index?: number;
    overlayer?: FoliateOverlayer;
  }>;
  setStyles?: (styles: string | [string, string]) => void;
  getAttribute?: (name: string) => string | null;
  setAttribute?: (name: string, value: string) => void;
  // Lays the shown section out again, keeping the place.
  render?: () => void;
  // Gives the keys to the shown section's frame.
  focusView?: () => void;
};

// What foliate's resolveHref gives for a link: the section, and a function
// finding the place in the section's document.
type FoliateBookView = HTMLElement & {
  renderer?: FoliateRenderer;
  goTo?: (target: string) => unknown;
  // The CFI of a range in a section.
  getCFI?: (index: number, range?: Range) => string;
  // Where the reader is: the CFI of what the screen shows, and its range.
  lastLocation?: { cfi?: string; range?: Range | null } | null;
  book?: FoliateBook;
  // Where each section starts along the book, from 0 to 1.
  getSectionFractions?: () => number[];
};

// A footnote open in a popover, beside the reference that opened it.
interface OpenFootnote {
  href: string;
  paragraphs: string[];
  // The book's own font around the reference, for a note when the reader
  // keeps the book's fonts.
  bookFontFamily: string;
  // The reference's box on screen.
  rect: { left: number; top: number; width: number; height: number };
}

// Things in a book that a tap operates, which shouldn't also turn the page.
const BOOK_CONTROLS =
  "button, input, select, textarea, label, summary, audio, video";

// The screen foliate shows, which a scroll moves only once it passes a
// screen's height: reading time counts per screen.
const screenOf = (section: number | undefined, renderer?: FoliateRenderer) =>
  `${section}:${renderer?.page}`;

// Flattens foliate's table of contents into menu entries, keeping headings
// (entries without an href) so the menu shows the book's structure.
const flattenToc = (
  nodes:
    Array<{ label: string; href: string; subitems?: unknown[] }> | undefined,
  depth = 0,
): TocEntry[] => {
  if (!nodes) return [];
  const out: TocEntry[] = [];
  for (const n of nodes) {
    out.push({ label: n.label, href: n.href ?? "", depth });
    if (Array.isArray(n.subitems)) {
      out.push(...flattenToc(n.subitems as typeof nodes, depth + 1));
    }
  }
  return out;
};

// A Back or Forward button, with a tooltip saying what it does. A disabled
// button gets no pointer events, so the tooltip hangs from what holds it and
// explains the button before there's anywhere to go. The 16px keeps it in the
// page gutter on a phone.
function LocationButton({
  label,
  hint,
  disabled,
  onClick,
  children,
}: {
  label: string;
  hint: string;
  disabled: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        {/* A disabled button can't take focus either, so while it's
            disabled its wrapper does, letting the keyboard reach the
            tooltip too. */}
        <span
          className="inline-flex rounded-md focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
          tabIndex={disabled ? 0 : undefined}
        >
          <Button
            aria-label={label}
            disabled={disabled}
            onClick={onClick}
            size="icon"
            variant="ghost"
          >
            {children}
          </Button>
        </span>
      </TooltipTrigger>
      <TooltipContent className="max-w-60" collisionPadding={16} side="bottom">
        {hint}
      </TooltipContent>
    </Tooltip>
  );
}

// What the error screen says for a failure while opening or reading the
// book. A request's failure reads through requestErrorMessage. The reader's
// own say what went wrong: the server's copy changed, the build never
// finished, or foliate couldn't make sense of the file.
const loadErrorMessage = (err: Error) =>
  err instanceof ShishoAPIError || err instanceof TypeError
    ? requestErrorMessage(err, "Failed to load book")
    : err.message;

// The File Types this reader opens that are zips, which foliate reads as
// EPUBs; the others are MOBI and AZW3.
const ZIPPED_TYPES = new Set<string>([FileTypeEPUB, FileTypeKePub]);

// How much of the text at a Bookmark goes with it, for a File the server
// can't read itself.
const BOOKMARK_TEXT_LENGTH = 120;

// How long a click on a word waits for a second one, which selects the
// word, before it turns the page.
const DOUBLE_CLICK_MS = 200;

// Whether a point in doc's viewport is on a character of its text, rather
// than the space around it.
const onText = (doc: Document, x: number, y: number) => {
  const withCaret = doc as Document & {
    caretPositionFromPoint?: (
      x: number,
      y: number,
    ) => { offsetNode: Node; offset: number } | null;
  };
  const caret = withCaret.caretPositionFromPoint?.(x, y);
  const range = caret ? null : doc.caretRangeFromPoint?.(x, y);
  const node = caret?.offsetNode ?? range?.startContainer;
  const offset = caret?.offset ?? range?.startOffset ?? 0;
  if (node?.nodeType !== Node.TEXT_NODE) return false;
  const around = doc.createRange();
  around.setStart(node, Math.max(0, offset - 1));
  around.setEnd(node, Math.min((node as Text).length, offset + 1));
  return Array.from(around.getClientRects()).some(
    (r) => x >= r.left && x <= r.right && y >= r.top && y <= r.bottom,
  );
};

// Whether cfi is on the screen whose CFI range is shown.
const onScreen = (cfi: string, shown: string) => {
  try {
    return (
      CFI.compare(CFI.collapse(shown), cfi) <= 0 &&
      CFI.compare(cfi, CFI.collapse(shown, true)) <= 0
    );
  } catch {
    return false;
  }
};

// Text selected in the book, for the selection toolbar.
interface BookSelection {
  doc: Document;
  cfi: string;
  text: string;
  rect: ScreenRect;
}

// Highlights under a tap, for the Highlight popover.
interface TappedHighlights {
  cfis: string[];
  rect: ScreenRect;
}

export default function ReflowableReader({
  file,
  bookTitle,
}: ReflowableReaderProps) {
  const title = fileTitle(file, bookTitle);
  usePageTitle(title ? `Reading: ${title}` : "Reader");

  const {
    data: source,
    isLoading,
    error,
    isEnabled,
    refetch,
  } = useReflowableBook(file.id);
  const fileType = file.file_type;

  const { data: settings, isLoading: settingsLoading } = useUserSettings();
  const updateSettings = useUpdateUserSettings();
  const settingsReady = !settingsLoading && settings != null;

  // Display settings are kept in this browser; only auto-hide is saved to
  // the account, since the other readers share it.
  const [readerSettings, updateReaderSettings] = useReaderSettings(settings);
  // What the page is drawn with: System follows the app's light or dark mode
  // as it changes.
  const { resolvedTheme } = useTheme();
  const pageSettings = useMemo(
    () => pageSettingsFor(readerSettings, resolvedTheme),
    [readerSettings, resolvedTheme],
  );
  const flow = readerSettings.layout;
  const hideChrome = settings?.viewer_hide_chrome ?? false;

  const {
    fonts: importedFonts,
    ready: importedFontsReady,
    add: importFont,
    remove: removeFont,
  } = useImportedFonts();
  const chosenImportedFont = importedFonts.find(
    (font) => IMPORTED_FONT_PREFIX + font.id === readerSettings.font,
  );
  const chosenImportedUrl = useImportedFontUrl(chosenImportedFont);
  const fontFace = useMemo(
    () => fontFaceFor(readerSettings.font, chosenImportedUrl),
    [readerSettings.font, chosenImportedUrl],
  );
  // The same font for a footnote popover, which this page draws itself. A
  // private name keeps it from replacing any font the app page declares.
  const noteFontFace = useMemo(
    () =>
      fontFaceFor(readerSettings.font, chosenImportedUrl, "Shisho Note Font"),
    [readerSettings.font, chosenImportedUrl],
  );
  // Until an imported font's bytes are ready, the book waits rather than
  // laying out once in its own font and again in the chosen one.
  const fontPending =
    readerSettings.font.startsWith(IMPORTED_FONT_PREFIX) &&
    (!importedFontsReady || (chosenImportedFont && !chosenImportedUrl));

  // Search stays open while the reader turns pages, and its panel hangs from
  // the header, so the controls stay while it's open.
  const [searchOpen, setSearchOpen] = useState(false);
  // Auto-hide lays the controls over the book. While searching they stay,
  // and sit beside the book instead, so the search panel hanging from them
  // covers only the page's top margin.
  const overlayChrome = hideChrome && !searchOpen;
  const { chromeVisible, revealChrome, toggleChrome } =
    useAutoHideChrome(overlayChrome);

  const {
    saved,
    settled: positionSettled,
    failed: positionFailed,
  } = useSavedPosition(file.id);
  // Read when the book opens, so a later refetch doesn't move the reader.
  const savedRef = useRef<ReadingPosition | null>(null);
  useEffect(() => {
    savedRef.current = saved;
  }, [saved]);
  // An EPUB waits for its text to be counted, or for the count to fail,
  // and then measures how far through it is by text (measureByText). A MOBI
  // or AZW3 has no count and opens at once.
  const textLengths = useFileTextLengths(file.id, {
    retry: 1,
    enabled: ZIPPED_TYPES.has(fileType),
  });
  const lengthsSettled =
    textLengths.isFetched || textLengths.isError || !textLengths.isEnabled;
  const lengthsRef = useRef<Record<string, number> | null>(null);
  useEffect(() => {
    lengthsRef.current = textLengths.data?.lengths ?? null;
  }, [textLengths.data]);
  const { opened, moved, recordActivity, setAway } = useReadingProgress(
    file.id,
    { enabled: !positionFailed },
  );
  // True while the book opens at its saved location, which isn't reading.
  const restoringRef = useRef(true);
  // The section it opened in, whose first screen isn't past the start yet.
  const openedSectionRef = useRef<number | undefined>(undefined);

  const commitSettings = useCallback(
    (partial: UserSettingsPayload) => {
      updateSettings.mutate(partial, {
        onError: (error) =>
          toastRequestError(error, "Failed to save reader settings"),
      });
    },
    [updateSettings],
  );

  const [showExtendedHint, setShowExtendedHint] = useState(false);
  useEffect(() => {
    if (!isLoading) {
      setShowExtendedHint(false);
      return;
    }
    const timer = setTimeout(() => setShowExtendedHint(true), 10_000);
    return () => clearTimeout(timer);
  }, [isLoading]);

  const viewRef = useRef<HTMLElement | null>(null);
  // Retrying after a failed load mounts a new element, so listeners on it
  // follow this rather than the ref.
  const [viewElement, setViewElement] = useState<HTMLElement | null>(null);
  const attachView = useCallback((el: HTMLElement | null) => {
    viewRef.current = el;
    setViewElement(el);
  }, []);
  // Back and forward through the places the reader jumped from. Every jump
  // below goes through `jump`.
  const locations = useLocationHistory(viewElement);
  const { jump, reset: resetLocations } = locations;
  const jumpTo = useCallback(
    (go: () => unknown) => {
      jump(go).catch((err: unknown) => {
        console.warn("ReflowableReader: couldn't jump", err);
      });
    },
    [jump],
  );
  // Bookmarks and Highlights. Making, editing, or jumping to one isn't
  // reading: none of it saves a Reading Position or counts as a move.
  const annotationsQuery = useFileAnnotations(file.id);
  const annotations = annotationsQuery.data?.annotations;
  const highlightsOffered = annotationsQuery.data?.highlights ?? false;
  const createAnnotation = useCreateAnnotation(file.id);
  const updateAnnotation = useUpdateAnnotation(file.id);
  const deleteAnnotation = useDeleteAnnotation(file.id);
  const [annotationsOpen, setAnnotationsOpen] = useState(false);
  const [selection, setSelection] = useState<BookSelection | null>(null);
  const [selectionOpen, setSelectionOpen] = useState(false);
  const [tapped, setTapped] = useState<TappedHighlights | null>(null);
  const [tappedOpen, setTappedOpen] = useState(false);
  const [chosenId, setChosenId] = useState<number | null>(null);
  // The Annotation whose note is open, which stays set while the dialog
  // closes.
  const [noteFor, setNoteFor] = useState<AnnotationResponse | null>(null);
  const [noteOpen, setNoteOpen] = useState(false);
  // The CFI range of what the screen shows.
  const [shownCfi, setShownCfi] = useState<string | null>(null);
  // A jump to an Annotation starts a detour, which lasts until the reader
  // moves on its own, as by turning a page: no move saves meanwhile, not
  // the jump's, nor Back's or Forward's among the places the detour went,
  // and while the reader isn't home, where it jumped from, no reading time
  // counts. skipMoveRef is set while one of those moves lands.
  const skipMoveRef = useRef(false);
  const homeRef = useRef<string | null>(null);
  // How many steps Back and Forward can take within the detour.
  const detourBackRef = useRef(0);
  const detourForwardRef = useRef(0);
  const [away, setAwayState] = useState(false);
  const awayRef = useRef(false);
  const setAwayNow = useCallback((value: boolean) => {
    awayRef.current = value;
    setAwayState(value);
  }, []);
  const endDetour = useCallback(() => {
    homeRef.current = null;
    detourBackRef.current = 0;
    detourForwardRef.current = 0;
    setAwayNow(false);
  }, [setAwayNow]);
  // An Annotation the page was opened at, as the Book page links to one.
  // It's taken from the URL once, so a reload opens at the saved place.
  const [searchParams, setSearchParams] = useSearchParams();
  const [openAnnotationId] = useState(
    () => Number(searchParams.get("annotation")) || null,
  );
  useEffect(() => {
    if (!searchParams.has("annotation")) return;
    const rest = new URLSearchParams(searchParams);
    rest.delete("annotation");
    setSearchParams(rest, { replace: true });
  }, [searchParams, setSearchParams]);
  const openedAnnotationRef = useRef(false);

  const tappedHighlights = useMemo(
    () =>
      // Each Highlight there, two on the same words included.
      (tapped?.cfis ?? []).flatMap(
        (cfi) =>
          annotations?.filter((a) => isHighlight(a) && a.cfi === cfi) ?? [],
      ),
    [tapped, annotations],
  );
  const chosenHighlight =
    tappedHighlights.find((a) => a.id === chosenId) ?? null;
  // The Bookmarks on the screen shown, which fill the Bookmark button.
  const shownBookmarks = useMemo(
    () =>
      shownCfi
        ? (annotations ?? []).filter(
            (a) => isBookmark(a) && a.cfi && onScreen(a.cfi, shownCfi),
          )
        : [],
    [annotations, shownCfi],
  );

  const jumpToAnnotation = useCallback(
    (cfi: string) => {
      const view = viewRef.current as FoliateBookView | null;
      const before = {
        home: homeRef.current,
        away: awayRef.current,
      };
      const home = before.home ?? view?.lastLocation?.cfi ?? null;
      homeRef.current = home;
      // Away from when it's asked for, however long the section takes.
      setAwayNow(home != null && !onScreen(cfi, home));
      jump(async () => {
        skipMoveRef.current = true;
        try {
          await view?.goTo?.(cfi);
        } finally {
          skipMoveRef.current = false;
        }
      })
        .then((recorded) => {
          if (!recorded) return;
          detourBackRef.current += 1;
          detourForwardRef.current = 0;
        })
        .catch((err: unknown) => {
          console.warn("ReflowableReader: couldn't jump", err);
          homeRef.current = before.home;
          setAwayNow(before.away);
        });
    },
    [jump, setAwayNow],
  );

  // Back or Forward within a detour saves nothing, and is home again only
  // at the place the detour started from. Whether it's within one is
  // settled once the moves before it have landed.
  const { goBackThen, goForwardThen } = locations;
  const detourMove = useCallback(
    (direction: "back" | "forward") => {
      const [from, to] =
        direction === "back"
          ? [detourBackRef, detourForwardRef]
          : [detourForwardRef, detourBackRef];
      const step = { home: null as string | null };
      const prepare = () => {
        step.home = from.current > 0 ? homeRef.current : null;
        skipMoveRef.current = step.home != null;
      };
      const go = direction === "back" ? goBackThen : goForwardThen;
      void go(prepare).then((target) => {
        skipMoveRef.current = false;
        if (step.home == null || target == null) return;
        from.current -= 1;
        to.current += 1;
        setAwayNow(target !== step.home);
      });
    },
    [goBackThen, goForwardThen, setAwayNow],
  );
  const goBack = useCallback(() => detourMove("back"), [detourMove]);
  const goForward = useCallback(() => detourMove("forward"), [detourMove]);

  // Time making, editing, or jumping among Annotations isn't reading.
  useEffect(() => {
    setAway(away || annotationsOpen || noteOpen || selectionOpen || tappedOpen);
  }, [setAway, away, annotationsOpen, noteOpen, selectionOpen, tappedOpen]);

  // The section and page foliate last reported.
  const placeRef = useRef("");
  const headerRef = useRef<HTMLElement | null>(null);
  const footerRef = useRef<HTMLElement | null>(null);
  const [toc, setToc] = useState<TocEntry[]>([]);
  // Where each chapter starts along the progress bar.
  const [chapterMarks, setChapterMarks] = useState<ChapterMark[]>([]);
  const [fraction, setFraction] = useState(0);
  const [currentTocHref, setCurrentTocHref] = useState<string | null>(null);
  const [currentTocLabel, setCurrentTocLabel] = useState<string | null>(null);
  const [bookReady, setBookReady] = useState(false);
  // In a right-to-left book foliate's goLeft() moves forward, so the footer
  // buttons, which turn by side, swap labels.
  const [rtl, setRtl] = useState(false);
  const [loadError, setLoadError] = useState<Error | null>(null);
  // The book whose opening or reading failed. Retry opens it again, and
  // until a new copy arrives this one isn't shown.
  const [failedSource, setFailedSource] = useState<ReflowableBook | null>(null);
  // The last footnote stays after the popover closes, so it keeps its text
  // and colors while it fades out.
  const [footnote, setFootnote] = useState<OpenFootnote | null>(null);
  const [footnoteOpen, setFootnoteOpen] = useState(false);
  const closeFootnote = useCallback(() => setFootnoteOpen(false), []);
  const [settingsOpen, setSettingsOpen] = useState(false);
  // Whether the last press in the book closed a popover. A tap that closes
  // one does only that, as a tap outside one on the rest of the page does:
  // it doesn't also turn the page or follow a link.
  const dismissedAtPressRef = useRef(false);
  // A press in the book's frame never reaches this page, where a popover
  // listens for presses outside it, so the book's listeners close them.
  const popoverOpen =
    settingsOpen || footnoteOpen || selectionOpen || tappedOpen;
  const closePopovers = useCallback(() => {
    setSettingsOpen(false);
    setFootnoteOpen(false);
    setSelectionOpen(false);
    setTappedOpen(false);
  }, []);
  // An open footnote is part of the book, so it looks like the page.
  const noteStyle =
    footnote &&
    footnoteStyle(pageSettings, noteFontFace, footnote.bookFontFamily);

  useFoliateHighlights(viewElement, bookReady, annotations);

  // Opened at an Annotation, the reader goes there from the saved place, so
  // Back returns to it.
  useEffect(() => {
    if (!bookReady || !openAnnotationId || !annotations) return;
    if (openedAnnotationRef.current) return;
    openedAnnotationRef.current = true;
    const target = annotations.find((a) => a.id === openAnnotationId);
    if (target?.cfi) jumpToAnnotation(target.cfi);
    else if (target) {
      toast.info("Couldn't find this passage in this edition of the book.");
    }
  }, [bookReady, openAnnotationId, annotations, jumpToAnnotation]);

  // Load the book into foliate once both it and the saved location are
  // available.
  useEffect(() => {
    if (!source || !positionSettled || !lengthsSettled) return;
    const view = viewRef.current as
      | (HTMLElement & {
          open?: (book: Blob | FoliateEPUB | FoliateMOBI) => Promise<void>;
          book?: {
            toc?: Array<{ label: string; href: string; subitems?: unknown[] }>;
            dir?: string;
          };
        })
      | null;
    if (!view) return;
    if (typeof view.open !== "function") {
      setLoadError(
        new Error(
          "Book renderer did not register: the <foliate-view> custom element is missing its open() method.",
        ),
      );
      return;
    }
    const viewInit = (
      view as HTMLElement & {
        init?: (opts: {
          lastLocation?: unknown;
          showTextStart?: boolean;
        }) => Promise<void>;
      }
    ).init;
    const saved = savedRef.current;
    const savedTarget = reflowableOpenTarget(saved);

    let cancelled = false;
    setBookReady(false);
    resetLocations();
    endDetour();
    setRtl(false);
    setLoadError(null);

    (async () => {
      // A book read by part is parsed here, and foliate opens the parsed
      // book; a whole file foliate parses itself, and measures by size, as
      // only a server that ignores Range sends one.
      let book: Blob | FoliateEPUB | FoliateMOBI;
      if (source instanceof RangeFile) {
        if (ZIPPED_TYPES.has(fileType)) {
          const epub = await openRangeEPUB(source);
          measureByText(epub, lengthsRef.current);
          book = epub;
        } else {
          book = await openRangeMOBI(source);
        }
        if (cancelled) return;
      } else {
        // Hardcoded name. foliate doesn't surface the synthetic File's name
        // anywhere user-visible, and using bookTitle would just cause the
        // effect to re-fire when useBook resolves (undefined → real value),
        // launching a second overlapping open() on the same element. foliate
        // picks EPUB or MOBI from the bytes, so the name and type are only
        // labels.
        book = new globalThis.File([source], `book.${fileType}`, {
          type: source.type,
        });
      }
      await view.open!(book);
      if (cancelled) return;
      setToc(flattenToc(view.book?.toc));
      setRtl(view.book?.dir === "rtl");
      // foliate's open() only parses; init() is what actually navigates to
      // the first page and triggers rendering. Without it the view stays at
      // 0% with an empty content area.
      if (viewInit) {
        restoringRef.current = true;
        let restored = savedTarget !== undefined;
        try {
          await viewInit.call(
            view,
            savedTarget
              ? { lastLocation: savedTarget }
              : { showTextStart: false },
          );
        } catch (err) {
          // A saved location this copy of the book can't resolve (the file
          // changed) opens at the start.
          if (!savedTarget) throw err;
          console.warn("ReflowableReader: saved location failed", err);
          restored = false;
          await viewInit.call(view, { showTextStart: false });
        }
        if (cancelled) return;
        restoringRef.current = false;
        // Where it opened isn't a move, so until the reader moves it reports
        // the saved place as it was: foliate's location for the page it laid
        // out differs on another screen size.
        // Only a move reaches the end, so where it opened never does.
        const location = (
          view as HTMLElement & {
            lastLocation?: {
              cfi?: string;
              fraction?: number;
              section?: { current?: number };
            } | null;
          }
        ).lastLocation;
        openedSectionRef.current = location?.section?.current;
        const screen = screenOf(
          location?.section?.current,
          (view as HTMLElement & { renderer?: FoliateRenderer }).renderer,
        );
        if (restored && saved?.cfi) {
          opened({
            cfi: saved.cfi,
            percentage: saved.percentage,
            atEnd: false,
            screen,
          });
        } else if (restored && saved && location?.cfi) {
          // Opened at the saved percentage, which has no CFI to keep: the
          // place is where foliate laid that percentage out.
          opened({
            cfi: location.cfi,
            percentage: saved.percentage,
            atEnd: false,
            screen,
          });
        } else if (location?.cfi) {
          opened({
            cfi: location.cfi,
            percentage: location.fraction ?? 0,
            atEnd: false,
            screen,
          });
        }
      }
      setBookReady(true);
    })().catch((err: unknown) => {
      if (cancelled) return;
      const asError = err instanceof Error ? err : new Error(String(err));
      console.error("ReflowableReader: foliate open() failed", err);
      if (source instanceof RangeFile) source.cancelPending();
      setFailedSource(source);
      setLoadError(asError);
    });

    return () => {
      cancelled = true;
      // Use the captured `view` reference from this effect's run, not
      // viewRef.current — they're the same element in practice, but reading
      // the ref again in cleanup would couple us to whatever element the
      // ref happens to point at later.
      // close() tears down foliate's paginator, which throws if called
      // before a book finished opening. Swallow — cleanup failures
      // shouldn't take down the reader.
      try {
        (view as HTMLElement & { close?: () => void }).close?.();
      } catch {
        // no-op
      }
      // close() leaves the parsed book, whose photos foliate holds until
      // it's destroyed, and a book read by part has reads still under way.
      (
        view as HTMLElement & { book?: { destroy?: () => void } }
      ).book?.destroy?.();
      if (source instanceof RangeFile) source.cancelPending();
    };
  }, [
    source,
    fileType,
    positionSettled,
    lengthsSettled,
    opened,
    resetLocations,
    endDetour,
  ]);

  // A book read by part can't go on once a read fails for good: the server's
  // copy changed, so the parts still to come would be from another file, or
  // a chapter couldn't be fetched.
  useEffect(() => {
    if (!(source instanceof RangeFile)) return;
    return source.onFailed((err) => {
      source.cancelPending();
      setFailedSource(source);
      setBookReady(false);
      setLoadError(err);
    });
  }, [source]);
  const sourceFailed = source !== undefined && source === failedSource;

  // A device that can hold the whole book downloads it once the first page
  // is up, after which jumps read it locally. Until then, and on a phone,
  // reading goes on by part.
  useEffect(() => {
    if (!bookReady || !(source instanceof RangeFile) || !canKeepWholeBook()) {
      return;
    }
    const controller = new AbortController();
    void source.downloadWhole({ signal: controller.signal });
    return () => controller.abort();
  }, [bookReady, source]);

  const goPrev = useCallback(() => {
    const view = viewRef.current as
      (HTMLElement & { goLeft?: () => void }) | null;
    view?.goLeft?.();
  }, []);
  const goNext = useCallback(() => {
    const view = viewRef.current as
      (HTMLElement & { goRight?: () => void }) | null;
    view?.goRight?.();
  }, []);

  // The open search panel, for the search shortcuts.
  const searchRef = useRef<ReaderSearchHandle | null>(null);
  // Gives the keys to the book, so the arrow keys turn its pages. A
  // fixed-layout book's renderer can't take focus, so the keys go to this
  // page, which turns pages too.
  const focusBook = useCallback(() => {
    const renderer = (
      viewRef.current as (HTMLElement & { renderer?: FoliateRenderer }) | null
    )?.renderer;
    if (!renderer?.focusView) {
      (document.activeElement as HTMLElement | null)?.blur?.();
      return;
    }
    // A frame given focus gives it back to what last had it there, and
    // foliate scrolls to whatever takes focus: a link tabbed to earlier
    // would pull the page back from where the result went.
    for (const { doc } of renderer.getContents?.() ?? []) {
      (doc.activeElement as HTMLElement | null)?.blur?.();
    }
    renderer.focusView();
  }, []);

  const handleKeyDown = useCallback(
    (e: KeyboardEvent) => {
      const target = e.target as (Node & Partial<Element>) | null;
      // The search panel closes itself on Escape, but a key pressed in the
      // book's frame, where a chosen result leaves the keys, never reaches it.
      const fromBook =
        !!target && (target.ownerDocument ?? target) !== document;
      if (e.key === "Escape" && fromBook) {
        setSearchOpen(false);
        return;
      }
      // An open menu, such as the chapter list, keeps its keys.
      const inMenu = !!target?.closest?.('[role="listbox"]');
      const shortcut = inMenu ? null : searchShortcutForKey(e);
      if (shortcut) {
        // The browser's own find can't search the book.
        e.preventDefault();
        // The panel stays mounted while it fades out after closing.
        const panel = searchOpen ? searchRef.current : null;
        if (!panel) setSearchOpen(true);
        else if (shortcut === "find") panel.focusField();
        else panel[shortcut]();
        return;
      }
      const turn = pageTurnForKey(e);
      if (turn === "next") goNext();
      else if (turn === "prev") goPrev();
    },
    [goNext, goPrev, searchOpen],
  );

  // Keyboard navigation (only when a book is loaded).
  useEffect(() => {
    if (!bookReady) return;
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [bookReady, handleKeyDown]);

  // A tap on a paginated book, at a position in the page's coordinates.
  const handlePageTap = (x: number, y: number) => {
    const view = viewRef.current;
    if (!view) return;
    const { left, width, top, bottom } = view.getBoundingClientRect();
    // Hidden controls leave the screen, so the page is what a tap on the gear
    // lands on. Where the bars were brings them back instead of turning.
    if (!chromeVisible) {
      const headerHeight = headerRef.current?.offsetHeight ?? 0;
      const footerHeight = footerRef.current?.offsetHeight ?? 0;
      if (y < top + headerHeight || y > bottom - footerHeight) {
        revealChrome();
        return;
      }
    }
    const position = (x - left) / width;
    if (position < 1 / 3) goPrev();
    else if (position > 2 / 3) goNext();
    else toggleChrome();
  };

  // Text selected in a section shows the selection toolbar over it, once the
  // selection stops changing.
  const selectionChanged = (doc: Document) => {
    const selected = doc.getSelection();
    const range =
      selected && !selected.isCollapsed && selected.rangeCount > 0
        ? textBoundRange(selected.getRangeAt(0))
        : null;
    const text = range?.toString().trim();
    const view = viewRef.current as FoliateBookView | null;
    const index = view?.renderer
      ?.getContents?.()
      .find((contents) => contents.doc === doc)?.index;
    // Selected text is for highlighting; a File without Highlights leaves
    // it to the browser, which copies it.
    if (
      !highlightsOffered ||
      !range ||
      !text ||
      index == null ||
      !view?.getCFI
    ) {
      setSelectionOpen(false);
      return;
    }
    let cfi: string;
    try {
      cfi = view.getCFI(index, range);
    } catch (err) {
      console.warn("ReflowableReader: couldn't place the selection", err);
      return;
    }
    setSelection({
      doc,
      cfi,
      text,
      rect: frameRectToScreen(doc, range.getBoundingClientRect()),
    });
    setSelectionOpen(true);
  };

  // A tap on drawn Highlights opens them, rather than turning the page.
  const tapHighlights = (doc: Document, e: MouseEvent) => {
    const view = viewRef.current as FoliateBookView | null;
    const overlayer = view?.renderer
      ?.getContents?.()
      .find((contents) => contents.doc === doc)?.overlayer;
    const hits = (
      overlayer?.hitTestAll?.({ x: e.clientX, y: e.clientY }) ?? []
    ).filter(([cfi]) =>
      annotations?.some((a) => isHighlight(a) && a.cfi === cfi),
    );
    if (hits.length === 0) return false;
    setTapped({
      cfis: hits.map(([cfi]) => cfi),
      rect: frameRectToScreen(doc, hits[0][1].getBoundingClientRect()),
    });
    setChosenId(null);
    setTappedOpen(true);
    return true;
  };

  // Events inside the book's iframe never reach the window, so the listeners
  // that foliate's "load" event adds to each section read the latest values
  // through this ref.
  const bookEventsRef = useRef({
    flow,
    handleKeyDown,
    handlePageTap,
    revealChrome,
    toggleChrome,
    recordActivity,
    popoverOpen,
    closePopovers,
    selectionChanged,
    tapHighlights,
  });
  useEffect(() => {
    bookEventsRef.current = {
      flow,
      handleKeyDown,
      handlePageTap,
      revealChrome,
      toggleChrome,
      recordActivity,
      popoverOpen,
      closePopovers,
      selectionChanged,
      tapHighlights,
    };
  });

  // Input over the book goes to the section's document and to foliate's
  // margins. Nothing may sit on top of foliate here: it reads swipes from the
  // same two places, so an overlay would swallow them.
  useEffect(() => {
    const view = viewElement;
    if (!view) return;

    const isFixedLayout = () =>
      (view as HTMLElement & { isFixedLayout?: boolean }).isFixedLayout ===
      true;
    // A fixed-layout book can't scroll, whatever the setting says.
    const isScrolled = () =>
      bookEventsRef.current.flow === "scrolled" && !isFixedLayout();

    // foliate's paginator reads swipes itself, but its fixed-layout renderer
    // has no touch handling.
    const swipe = createSwipeHandlers((turn) =>
      turn === "next" ? goNext() : goPrev(),
    );
    const stopListening = new AbortController();
    const listenForSwipes = (target: EventTarget, signal?: AbortSignal) => {
      const on = (type: string, handler: (e: TouchEvent) => void) =>
        target.addEventListener(
          type,
          (e) => {
            if (isFixedLayout()) handler(e as TouchEvent);
          },
          { signal },
        );
      on("touchstart", swipe.onTouchStart);
      on("touchend", swipe.onTouchEnd);
      on("touchcancel", swipe.onTouchCancel);
    };
    listenForSwipes(view, stopListening.signal);
    // Keeps a sideways drag for the swipe handlers, except on a zoomed page,
    // where the browser needs it to pan.
    const updateTouchAction = () => {
      if (!isFixedLayout()) return;
      const touchAction = isZoomed() ? "" : "pan-y pinch-zoom";
      view.style.touchAction = touchAction;
      (view as HTMLElement & { renderer?: FoliateRenderer }).renderer
        ?.getContents?.()
        .forEach(({ doc }) => {
          doc.documentElement.style.touchAction = touchAction;
        });
    };
    globalThis.visualViewport?.addEventListener("resize", updateTouchAction, {
      signal: stopListening.signal,
    });

    // A click on a word that turns the page, waiting to see whether it's
    // the first of a double-click.
    let pendingTap: ReturnType<typeof setTimeout> | undefined;
    // A turn by the keys, the footer, or a jump lands first, and the click
    // mustn't turn again from there.
    view.addEventListener("relocate", () => clearTimeout(pendingTap), {
      signal: stopListening.signal,
    });

    const handleLoad = (evt: Event) => {
      const { doc } = (evt as CustomEvent<{ doc: Document }>).detail;
      recordBookAlignment(doc);
      listenForSwipes(doc);
      updateTouchAction();
      if (isFixedLayout() && !isZoomed()) {
        // foliate's list of frames may not hold this one yet.
        doc.documentElement.style.touchAction = "pan-y pinch-zoom";
      }
      let selectedAtPress = false;
      let mouseAtPress = false;
      let selectionTimer: ReturnType<typeof setTimeout> | undefined;
      doc.addEventListener("selectionchange", () => {
        clearTimeout(selectionTimer);
        selectionTimer = setTimeout(
          () => bookEventsRef.current.selectionChanged(doc),
          250,
        );
      });
      // Input inside the book's frame never reaches the window, where the
      // reading-session tracker listens.
      for (const name of ACTIVITY_EVENTS) {
        doc.addEventListener(name, () =>
          bookEventsRef.current.recordActivity(),
        );
      }
      doc.addEventListener("pointermove", (e) => {
        if (isMouseMove(e)) bookEventsRef.current.revealChrome();
      });
      doc.addEventListener("keydown", (e) => {
        bookEventsRef.current.handleKeyDown(e);
      });
      // The press clears a selection before the click arrives, so a tap that
      // dismisses one only shows at the press.
      doc.addEventListener("pointerdown", (e) => {
        // A second press makes a double-click, which selects rather than
        // turns.
        clearTimeout(pendingTap);
        mouseAtPress = e.pointerType === "mouse";
        selectedAtPress = doc.getSelection()?.isCollapsed === false;
        dismissedAtPressRef.current = bookEventsRef.current.popoverOpen;
        bookEventsRef.current.closePopovers();
      });
      // foliate scrolls a paginated book to whatever takes focus, on the next
      // frame. A tap's press and click arrive together, so a focused link would
      // scroll back over its own jump. Tabbing to a link still focuses it.
      doc.addEventListener("mousedown", (e) => {
        const target = e.target as Element | null;
        if (!isScrolled() && target?.closest?.("a[href]")) e.preventDefault();
      });
      doc.addEventListener("click", (e) => {
        const events = bookEventsRef.current;
        // The press's verdict is for this click alone. foliate's own click
        // listener, added first, has already reported a link by now, so a
        // later click with no press (Enter on a focused link) isn't caught.
        const dismissed = dismissedAtPressRef.current;
        dismissedAtPressRef.current = false;
        // The target comes from the iframe's realm, so `instanceof Element`
        // is false for it; check for closest() instead.
        const target = e.target as Element | null;
        if (target?.closest?.("a[href]")) return;
        if (dismissed) return;
        if (doc.getSelection()?.isCollapsed === false) return;
        if (events.tapHighlights(doc, e)) return;
        if (isScrolled()) {
          events.toggleChrome();
          return;
        }
        if (selectedAtPress || target?.closest?.(BOOK_CONTROLS)) return;
        // The click's position is within the frame, which is as wide as the
        // whole section and scrolled sideways (and scaled, in a fixed-layout
        // book), so it says nothing about where on screen the tap was.
        const frame = doc.defaultView?.frameElement as HTMLElement | null;
        if (!frame) return;
        const rect = frame.getBoundingClientRect();
        const scale = rect.width / frame.offsetWidth;
        const x = rect.left + e.clientX * scale;
        const y = rect.top + e.clientY * scale;
        // A touch selects by a long press, and a click off the text can't
        // start a word's selection, so only a mouse click on a word waits.
        if (mouseAtPress && onText(doc, e.clientX, e.clientY)) {
          // The second click of a double-click never turns, even where it
          // selected nothing.
          if (e.detail > 1) return;
          pendingTap = setTimeout(
            () => bookEventsRef.current.handlePageTap(x, y),
            DOUBLE_CLICK_MS,
          );
          return;
        }
        events.handlePageTap(x, y);
      });
    };
    // foliate's margins are on this page, so a popover closes itself on a
    // press there; the tap that closed it shouldn't also turn the page.
    let marginDismissedAtPress = false;
    const handleMarginPress = () => {
      marginDismissedAtPress = bookEventsRef.current.popoverOpen;
    };
    const handleMarginClick = (e: MouseEvent) => {
      const events = bookEventsRef.current;
      if (marginDismissedAtPress) return;
      if (isScrolled()) return;
      // A press out here leaves the frame's selection in place, so the tap
      // clears it, as a tap on the text does, instead of turning the page.
      const selections = (
        view as HTMLElement & { renderer?: FoliateRenderer }
      ).renderer
        ?.getContents?.()
        .map(({ doc }) => doc.getSelection())
        .filter((selection) => selection?.isCollapsed === false);
      if (selections?.length) {
        selections.forEach((selection) => selection?.removeAllRanges());
        return;
      }
      events.handlePageTap(e.clientX, e.clientY);
    };

    view.addEventListener("load", handleLoad);
    view.addEventListener("pointerdown", handleMarginPress);
    view.addEventListener("click", handleMarginClick);
    return () => {
      view.removeEventListener("load", handleLoad);
      view.removeEventListener("pointerdown", handleMarginPress);
      view.removeEventListener("click", handleMarginClick);
      clearTimeout(pendingTap);
      stopListening.abort();
    };
  }, [viewElement, goNext, goPrev]);

  // Chapter marks wait for the book to open, which is when foliate knows
  // its sections' sizes. Chapters partway through a section need its
  // document read, so they can arrive a moment after the book shows.
  useEffect(() => {
    setChapterMarks([]);
    if (!bookReady || toc.length === 0) return;
    const view = viewRef.current as FoliateBookView | null;
    if (!view?.book) return;
    let stale = false;
    findChapterMarks(
      toc,
      view.book,
      view.getSectionFractions?.() ?? [],
      () => stale,
    )
      .then((marks) => {
        if (!stale && marks) setChapterMarks(marks);
      })
      .catch((err: unknown) => {
        // The bar works without marks.
        console.warn("ReflowableReader: couldn't place chapter marks", err);
      });
    return () => {
      stale = true;
    };
  }, [bookReady, toc]);

  // Built once per set of marks, not on every relocate, since each mark is a
  // tooltip of its own.
  const progressMarks = useMemo(
    () => [
      ...chapterMarks.map((mark) => ({
        kind: "chapter" as const,
        position: mark.position,
        label: mark.label,
        // The chapter's own link, so a click lands on its first page rather
        // than wherever the fraction falls.
        onSelect: () =>
          jumpTo(() =>
            (viewRef.current as FoliateBookView | null)?.goTo?.(mark.href),
          ),
      })),
      // A Bookmark's fraction is measured as the bar is, by text in an
      // EPUB and by foliate's own in a MOBI, which sends it. One this copy
      // can't place has nowhere to go.
      ...(annotations ?? []).flatMap((annotation) => {
        const { cfi, fraction } = annotation;
        if (!isBookmark(annotation) || isUnfound(annotation)) return [];
        if (cfi == null || fraction == null) return [];
        return [
          {
            kind: "bookmark" as const,
            position: fraction,
            label: annotationTitle(annotation),
            note: annotation.note,
            onSelect: () => jumpToAnnotation(cfi),
          },
        ];
      }),
    ],
    [annotations, chapterMarks, jumpTo, jumpToAnnotation],
  );

  // A link to a footnote opens the note in a popover instead of jumping
  // there. foliate reports every link it's about to follow, and a canceled
  // event stays put.
  useEffect(() => {
    const view = viewElement as FoliateBookView | null;
    if (!view) return;
    let latest = 0;

    const showFootnote = async (a: Element, href: string) => {
      const request = ++latest;
      const goToNote = () => jumpTo(() => view.goTo?.(href));
      const resolved = await view.book?.resolveHref?.(href);
      if (request !== latest) return;
      if (!resolved || resolved.index < 0) {
        goToNote();
        return;
      }
      const shown = view.renderer
        ?.getContents?.()
        .find((contents) => contents.index === resolved.index)?.doc;
      const doc =
        shown ??
        (await view.book?.sections?.[resolved.index]?.createDocument?.());
      if (request !== latest) return;
      const target = doc ? resolved.anchor(doc) : null;
      const paragraphs = footnoteText(
        (target as Node | null)?.nodeType === Node.ELEMENT_NODE
          ? (target as Element)
          : null,
      );
      if (!paragraphs.length) {
        goToNote();
        return;
      }
      // The reference's box is in its frame's coordinates, which the frame
      // may scale (see the click handler above).
      const frame = a.ownerDocument.defaultView
        ?.frameElement as HTMLElement | null;
      const frameRect = frame?.getBoundingClientRect();
      const scale =
        frame && frameRect && frame.offsetWidth
          ? frameRect.width / frame.offsetWidth
          : 1;
      const box = a.getBoundingClientRect();
      const bookFontFamily =
        a.ownerDocument.defaultView?.getComputedStyle(a.parentElement ?? a)
          .fontFamily || "serif";
      setFootnoteOpen(true);
      setFootnote({
        href,
        paragraphs,
        bookFontFamily,
        rect: {
          left: (frameRect?.left ?? 0) + box.left * scale,
          top: (frameRect?.top ?? 0) + box.top * scale,
          width: box.width * scale,
          height: box.height * scale,
        },
      });
    };

    const handleLink = (evt: Event) => {
      // A tap that closed a popover does only that, on a link as anywhere.
      if (dismissedAtPressRef.current) {
        evt.preventDefault();
        return;
      }
      const { a, href } = (evt as CustomEvent<{ a: Element; href: string }>)
        .detail;
      evt.preventDefault();
      // The reader follows a link itself, so going back can return to where
      // it was followed from.
      if (!isFootnoteReference(a)) {
        jumpTo(() => view.goTo?.(href));
        return;
      }
      showFootnote(a, href).catch((err: unknown) => {
        console.warn("ReflowableReader: couldn't show the footnote", err);
        jumpTo(() => view.goTo?.(href));
      });
    };
    // A link out of the book opens a new tab, which a tap that closed a
    // popover shouldn't do either.
    const handleExternalLink = (evt: Event) => {
      if (dismissedAtPressRef.current) evt.preventDefault();
    };
    view.addEventListener("link", handleLink);
    view.addEventListener("external-link", handleExternalLink);
    return () => {
      latest++;
      view.removeEventListener("link", handleLink);
      view.removeEventListener("external-link", handleExternalLink);
    };
  }, [viewElement, jumpTo]);

  // Wire the relocate event for progress tracking.
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;

    const handleRelocate = (evt: Event) => {
      const detail = (evt as CustomEvent<RelocateDetail>).detail;
      if (!detail) return;
      // An open footnote points at a spot on the page it came from, which a
      // move or a re-layout leaves, as do the selection toolbar and a
      // tapped Highlight.
      setFootnoteOpen(false);
      setSelectionOpen(false);
      setTappedOpen(false);
      if (detail.cfi) setShownCfi(detail.cfi);
      if (typeof detail.fraction === "number") setFraction(detail.fraction);
      setCurrentTocHref(detail.tocItem?.href ?? null);
      setCurrentTocLabel(detail.tocItem?.label ?? null);
      // A drag that doesn't reach the next page snaps back to where it was, and
      // the location foliate then reports can differ from a saved one taken at
      // another screen size.
      const renderer = (view as HTMLElement & { renderer?: FoliateRenderer })
        .renderer;
      const place = screenOf(detail.section?.current, renderer);
      const samePlace = place === placeRef.current;
      placeRef.current = place;
      if (detail.reason === "snap" && samePlace) return;
      // Opening at the saved location and re-layouts aren't moves, and
      // neither is a jump to a Bookmark or Highlight.
      if (restoringRef.current || detail.reason === "anchor" || !detail.cfi) {
        return;
      }
      if (skipMoveRef.current) return;
      const foliate = view as HTMLElement & {
        renderer?: FoliateRenderer;
        book?: { sections?: Array<{ linear?: string }> };
      };
      // A nudge of the wheel on the first screen isn't reading yet.
      if (
        detail.reason === "scroll" &&
        detail.section?.current === openedSectionRef.current &&
        withinFirstScreen(foliate.renderer)
      ) {
        return;
      }
      // A move of the reader's own ends a detour.
      if (homeRef.current != null) endDetour();
      moved({
        cfi: detail.cfi,
        percentage: detail.fraction ?? 0,
        screen: place,
        atEnd: readerAtEnd(
          foliate.renderer,
          detail.section?.current,
          foliate.book?.sections,
        ),
      });
    };

    view.addEventListener("relocate", handleRelocate);
    return () => view.removeEventListener("relocate", handleRelocate);
  }, [bookReady, moved, endDetour]);

  // Push the display settings to foliate. foliate re-lays out the section
  // and returns to the same place, which it reports as an "anchor" relocate.
  useEffect(() => {
    if (!bookReady || fontPending) return;
    const view = viewRef.current as
      (HTMLElement & { renderer?: FoliateRenderer }) | null;
    const renderer = view?.renderer;
    if (!renderer) return;

    renderer.setStyles?.(readerCSS(pageSettings, fontFace));
    const layout = readerLayout(pageSettings);
    // Setting an attribute lays the book out again even when it's unchanged.
    const set = (name: string, value: string) => {
      if (renderer.getAttribute?.(name) === value) return false;
      renderer.setAttribute?.(name, value);
      return true;
    };
    const gap = set("gap", layout.gap);
    // The search panel hangs into the band above a page's text. A scrolled
    // book's band is only at its sections' ends, where a bigger one wouldn't
    // clear the panel.
    const band = set(
      "margin",
      searchOpen && pageSettings.layout === "paginated"
        ? `${Math.max(pageSettings.verticalMargin, SEARCH_PANEL_BAND)}px`
        : layout.margin,
    );
    const flow = set("flow", layout.flow);
    const columns = set("max-column-count", layout.maxColumnCount);
    // foliate only restyles itself for these, which the section on screen
    // doesn't notice unless its frame changes size, and a scrolled page or
    // a wide one whose outer space takes the change keeps its size; a new
    // flow renders itself.
    if ((gap || band || columns) && !flow) renderer.render?.();

    // A section already on screen lays out before a newly chosen font
    // arrives, and Firefox doesn't notice the text change size (see
    // paginator.js `load`), so lay it out again once the font is in.
    let stale = false;
    if (fontFace) {
      const family = `1em "${fontFace.family}"`;
      for (const { doc } of renderer.getContents?.() ?? []) {
        if (doc.fonts?.check?.(family) !== false) continue;
        doc.fonts
          .load(family)
          .then(() => {
            if (!stale) renderer.render?.();
          })
          .catch(() => {
            // The page keeps the fallback font it already shows.
          });
      }
    }
    return () => {
      stale = true;
    };
  }, [bookReady, fontPending, pageSettings, fontFace, searchOpen]);

  // The menu value for the current location. Entries are keyed by place in
  // the menu, since a book can list one href twice. foliate reports a heading
  // as the current item with no href, so a heading is found by its label.
  const currentTocIndex = currentTocHref
    ? toc.findIndex((e) => e.href === currentTocHref)
    : toc.findIndex((e) => !e.href && e.label === currentTocLabel);
  const currentTocValue = currentTocIndex >= 0 ? String(currentTocIndex) : "";

  const handleTocChange = (value: string) => {
    const href = toc[Number(value)]?.href;
    if (!href) return;
    const view = viewRef.current as
      (HTMLElement & { goTo?: (target: string) => unknown }) | null;
    jumpTo(() => view?.goTo?.(href));
  };

  const handleProgressClick = (e: React.MouseEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const target = (e.clientX - rect.left) / rect.width;
    const view = viewRef.current as
      (HTMLElement & { goToFraction?: (f: number) => unknown }) | null;
    jumpTo(() => view?.goToFraction?.(Math.max(0, Math.min(1, target))));
  };

  const handleProgressKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== "Home" && e.key !== "End") return;
    e.preventDefault();
    const view = viewRef.current as
      (HTMLElement & { goToFraction?: (f: number) => unknown }) | null;
    jumpTo(() => view?.goToFraction?.(e.key === "Home" ? 0 : 1));
  };

  const clearBookSelection = () => {
    selection?.doc.getSelection()?.removeAllRanges();
    setSelectionOpen(false);
  };

  // Highlights the selected text, and with withNote opens its note.
  const highlightSelection = async (
    color: AnnotationColor,
    withNote = false,
  ) => {
    if (!selection) return;
    try {
      const made = await createAnnotation.mutateAsync({
        kind: AnnotationKindHighlight,
        color,
        cfi: selection.cfi,
        client_id: newClientId(),
        made_at: new Date().toISOString(),
      });
      clearBookSelection();
      if (withNote && made) {
        setNoteFor(made);
        setNoteOpen(true);
      }
    } catch (error) {
      toastRequestError(error, "Failed to highlight");
    }
  };

  // Adds a Bookmark where the screen starts, the left page of a spread, or
  // removes the ones on the screen.
  const toggleBookmark = async () => {
    if (shownBookmarks.length > 0) {
      try {
        await Promise.all(
          shownBookmarks.map((bookmark) =>
            deleteAnnotation.mutateAsync(bookmark.id),
          ),
        );
      } catch (error) {
        toastRequestError(error, "Failed to remove bookmark");
      }
      return;
    }
    const location = (viewRef.current as FoliateBookView | null)?.lastLocation;
    const shown = location?.cfi ?? shownCfi;
    if (!shown) return;
    // What the server keeps to list a Bookmark by in a File it can't read.
    const text = location?.range
      ? bookmarkText(location.range, BOOKMARK_TEXT_LENGTH)
      : "";
    try {
      await createAnnotation.mutateAsync({
        kind: AnnotationKindBookmark,
        cfi: CFI.collapse(shown),
        text: text || undefined,
        chapter: currentTocLabel ?? undefined,
        fraction: Math.max(0, Math.min(1, fraction)),
        client_id: newClientId(),
        made_at: new Date().toISOString(),
      });
    } catch (error) {
      toastRequestError(error, "Failed to add bookmark");
    }
  };

  const recolor = (highlight: AnnotationResponse, color: AnnotationColor) =>
    updateAnnotation.mutate(
      { annotationId: highlight.id, payload: { color } },
      {
        onError: (error) => toastRequestError(error, "Failed to change color"),
      },
    );

  const deleteHighlight = (highlight: AnnotationResponse) =>
    deleteAnnotation.mutate(highlight.id, {
      onSuccess: () => setTappedOpen(false),
      onError: (error) =>
        toastRequestError(error, "Failed to delete highlight"),
    });

  const saveNote = async (note: string) => {
    if (!noteFor) return;
    try {
      await updateAnnotation.mutateAsync({
        annotationId: noteFor.id,
        payload: { note },
      });
    } catch (error) {
      toastRequestError(error, "Failed to save note");
      throw error;
    }
  };

  // The number is a whole percent; the bar moves with each page.
  const progressPercent = useMemo(() => Math.round(fraction * 100), [fraction]);
  const progressWidth = fraction * 100;

  // A failed background refetch keeps an open book on screen, but not one
  // whose reads failed.
  if ((error && (!source || sourceFailed)) || loadError) {
    const message = loadError
      ? loadErrorMessage(loadError)
      : error instanceof BuildTimeoutError
        ? error.message
        : requestErrorMessage(error, "Failed to load book");
    return (
      <div className="fixed inset-x-0 bottom-0 top-[var(--banner-height,0px)] bg-background flex flex-col items-center justify-center gap-4 p-4 text-center">
        <AlertCircle className="h-8 w-8 text-destructive" />
        <div>
          <p className="font-medium">We couldn't load this book.</p>
          <p className="text-sm text-muted-foreground mt-1">{message}</p>
        </div>
        <Button
          onClick={() => {
            setLoadError(null);
            // refetch() runs even a disabled query, so respect its gate.
            if (isEnabled) refetch();
          }}
          variant="default"
        >
          Retry
        </Button>
      </div>
    );
  }

  return (
    <div className="fixed inset-x-0 bottom-0 top-[var(--banner-height,0px)] bg-background flex flex-col">
      <header
        className={cn(
          "flex items-center gap-2 px-4 py-2 border-b bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/60",
          overlayChrome &&
            "fixed top-[var(--banner-height,0px)] inset-x-0 z-20 transition-transform duration-300",
          overlayChrome && !chromeVisible && "-translate-y-full",
        )}
        ref={headerRef}
      >
        <ReaderHeaderTitle
          bookId={file.book_id}
          libraryId={file.library_id}
          title={title || "Reader"}
        />
        <div className="flex min-w-0 items-center gap-2">
          {toc.length > 0 && (
            <ReaderChapterSelect
              entries={toc.map((entry, index) => ({
                value: String(index),
                label: entry.label,
                disabled: !entry.href,
                depth: entry.depth,
              }))}
              onValueChange={handleTocChange}
              value={currentTocValue}
            />
          )}
          <ReaderTooltip label="Your bookmarks and highlights in this book">
            <Button
              aria-label="Bookmarks and highlights"
              disabled={!bookReady}
              onClick={() => setAnnotationsOpen(true)}
              size="icon"
              variant="ghost"
            >
              <NotebookPen className="h-4 w-4" />
            </Button>
          </ReaderTooltip>
          <ReaderSearch
            handleRef={searchRef}
            onFocusBook={focusBook}
            onJump={jump}
            onOpenChange={setSearchOpen}
            open={searchOpen}
            view={
              bookReady
                ? (viewElement as HTMLElementTagNameMap["foliate-view"] | null)
                : null
            }
          />
          <ReaderTooltip
            label={
              shownBookmarks.length > 0
                ? "Remove the bookmark on this page"
                : "Bookmark this page"
            }
          >
            <Button
              // The name says which, so it isn't also a pressed toggle.
              aria-label={
                shownBookmarks.length > 0 ? "Remove bookmark" : "Add bookmark"
              }
              disabled={
                !bookReady ||
                createAnnotation.isPending ||
                deleteAnnotation.isPending
              }
              onClick={toggleBookmark}
              size="icon"
              variant="ghost"
            >
              {shownBookmarks.length > 0 ? (
                <Bookmark className="h-4 w-4 fill-current text-primary" />
              ) : (
                <BookmarkPlus className="h-4 w-4" />
              )}
            </Button>
          </ReaderTooltip>
          <Popover
            onOpenChange={(open) => {
              setSettingsOpen(open);
              // Search ignores presses outside it, so it would stay open
              // under the settings, which hang from the same corner.
              if (open) setSearchOpen(false);
            }}
            open={settingsOpen}
          >
            <ReaderTooltip label="Reader settings">
              <PopoverTrigger asChild>
                <Button aria-label="Settings" size="icon" variant="ghost">
                  <Settings className="h-4 w-4" />
                </Button>
              </PopoverTrigger>
            </ReaderTooltip>
            <PopoverContent
              align="end"
              className="w-80 max-h-[var(--radix-popover-content-available-height)] overflow-y-auto"
            >
              <ReaderSettingsPanel
                importedFonts={importedFonts}
                onChange={updateReaderSettings}
                onImportFont={importFont}
                onRemoveFont={removeFont}
                settings={readerSettings}
              >
                <div className="flex items-center justify-between">
                  <Label htmlFor="hide-chrome">Auto-hide controls</Label>
                  <Switch
                    checked={hideChrome}
                    disabled={!settingsReady}
                    id="hide-chrome"
                    onCheckedChange={(checked) =>
                      commitSettings({ viewer_hide_chrome: checked })
                    }
                  />
                </div>
              </ReaderSettingsPanel>
            </PopoverContent>
          </Popover>
        </div>
      </header>

      <main
        className={cn(
          "relative bg-background",
          overlayChrome
            ? "fixed inset-x-0 bottom-0 top-[var(--banner-height,0px)]"
            : "flex-1",
        )}
      >
        {(isLoading || !source || sourceFailed || !bookReady) && (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-background z-20">
            <LoadingSpinner />
            <p className="text-sm text-muted-foreground">Preparing book…</p>
            {showExtendedHint && (
              <p className="text-xs text-muted-foreground">
                This may take a moment for large books.
              </p>
            )}
          </div>
        )}

        {/* Tapping the page toggles the controls; keyboard users get a button
            that shows on focus and doesn't otherwise cover the book. */}
        {overlayChrome && flow !== "scrolled" && (
          <Button
            className="sr-only focus-visible:not-sr-only focus-visible:fixed focus-visible:bottom-24 focus-visible:left-1/2 focus-visible:z-30 focus-visible:-translate-x-1/2"
            onClick={toggleChrome}
            variant="secondary"
          >
            Toggle controls
          </Button>
        )}

        <foliate-view
          ref={attachView}
          style={{
            display: "block",
            position: "absolute",
            inset: 0,
          }}
        />

        <Popover
          onOpenChange={(open) => {
            if (!open) closeFootnote();
          }}
          open={footnoteOpen}
        >
          {footnote && (
            <PopoverAnchor asChild>
              <div
                aria-hidden="true"
                className="pointer-events-none fixed"
                style={footnote.rect}
              />
            </PopoverAnchor>
          )}
          <PopoverContent
            aria-label="Footnote"
            className={cn(
              "w-80 max-w-[calc(100vw-2rem)] max-h-[min(50vh,var(--radix-popover-content-available-height))] overflow-y-auto",
              OVER_BOOK,
            )}
            // Keeps the 16px page gutter on a phone, where a reference near
            // the edge would otherwise push the popover against it.
            collisionPadding={16}
            // The reader theme's colors and type, not the app's: they come
            // from the reader settings, which no Tailwind token holds.
            style={noteStyle?.style}
          >
            {/* The chosen font's faces, which this page loads only while a
                note shows. */}
            {noteFontFace && <style>{noteFontFace.faces}</style>}
            <div className="space-y-2">
              {footnote?.paragraphs.map((text, i) => (
                <p key={i}>{text}</p>
              ))}
            </div>
            <Button
              className="mt-2"
              onClick={() => {
                if (!footnote) return;
                const view = viewRef.current as FoliateBookView | null;
                const href = footnote.href;
                jumpTo(() => view?.goTo?.(href));
                closeFootnote();
              }}
              style={noteStyle ? { color: noteStyle.link } : undefined}
              variant="link"
            >
              Go to note
            </Button>
          </PopoverContent>
        </Popover>

        <SelectionToolbar
          onColor={(color) => void highlightSelection(color)}
          onNote={() => void highlightSelection(AnnotationColorYellow, true)}
          onOpenChange={setSelectionOpen}
          open={selectionOpen && selection != null}
          pending={createAnnotation.isPending}
          rect={selection?.rect ?? null}
        />
        <HighlightPopover
          chosen={chosenHighlight}
          highlights={tappedHighlights}
          onChoose={(highlight) => setChosenId(highlight.id)}
          onColor={recolor}
          onDelete={deleteHighlight}
          onNote={(highlight) => {
            setTappedOpen(false);
            setNoteFor(highlight);
            setNoteOpen(true);
          }}
          onOpenChange={setTappedOpen}
          open={tappedOpen && tappedHighlights.length > 0}
          pending={updateAnnotation.isPending || deleteAnnotation.isPending}
          rect={tapped?.rect ?? null}
        />
      </main>

      <AnnotationsSheet
        fileId={file.id}
        onJump={(annotation) => {
          if (annotation.cfi) jumpToAnnotation(annotation.cfi);
        }}
        onOpenChange={setAnnotationsOpen}
        open={annotationsOpen}
      />
      <AnnotationNoteDialog
        description={(noteFor && annotationText(noteFor)) ?? ""}
        initialNote={noteFor?.note}
        isPending={updateAnnotation.isPending}
        onCloseAutoFocus={(event) => {
          // The book keeps the keys.
          event.preventDefault();
          focusBook();
        }}
        onOpenChange={setNoteOpen}
        onSave={saveNote}
        open={noteOpen}
        title={
          noteFor && isBookmark(noteFor) ? "Bookmark Note" : "Highlight Note"
        }
      />

      <footer
        className={cn(
          "border-t bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/60",
          overlayChrome &&
            "fixed bottom-0 inset-x-0 z-20 transition-transform duration-300",
          overlayChrome && !chromeVisible && "translate-y-full",
        )}
        ref={footerRef}
      >
        {/* The window's arrow-key handler already turns pages, so the bar
            adds only Home and End for keyboard seeking. */}
        {/* Back and forward through jumps either side of the bar, as the
            Shisho app has them. Always shown, and disabled when there's
            nowhere to go, so they're where the reader expects them after
            paging around a jump. */}
        <div className="flex items-center gap-1 px-2 pt-2">
          <LocationButton
            disabled={!bookReady || !locations.canGoBack}
            hint="Back to where you were before a jump, such as a link, a chapter, or a search result"
            label="Back to previous location"
            onClick={goBack}
          >
            <Undo2 className="h-4 w-4" />
          </LocationButton>
          <div
            aria-label="Reading progress"
            aria-valuemax={100}
            aria-valuemin={0}
            aria-valuenow={progressPercent}
            aria-valuetext={`${progressPercent}%`}
            className="relative h-1.5 flex-1 bg-muted rounded-full cursor-pointer focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
            onClick={handleProgressClick}
            onKeyDown={handleProgressKeyDown}
            role="slider"
            tabIndex={0}
          >
            <div
              className="absolute inset-y-0 left-0 bg-primary rounded-full"
              style={{ width: `${progressWidth}%` }}
            />
            <ProgressMarks marks={progressMarks} />
          </div>
          <LocationButton
            disabled={!bookReady || !locations.canGoForward}
            hint="Forward to where you were when you went back"
            label="Forward to next location"
            onClick={goForward}
          >
            <Redo2 className="h-4 w-4" />
          </LocationButton>
        </div>
        {currentTocLabel && (
          <div className="px-4 text-xs text-muted-foreground">
            {currentTocLabel}
          </div>
        )}

        <div className="flex items-center justify-between px-4 py-2">
          <Button
            aria-label={rtl ? "Next page" : "Previous page"}
            disabled={!bookReady}
            onClick={goPrev}
            size="icon"
            variant="ghost"
          >
            <ChevronLeft className="h-5 w-5" />
          </Button>
          <span className="text-sm text-muted-foreground tabular-nums">
            {progressPercent}%
          </span>
          <Button
            aria-label={rtl ? "Previous page" : "Next page"}
            disabled={!bookReady}
            onClick={goNext}
            size="icon"
            variant="ghost"
          >
            <ChevronRight className="h-5 w-5" />
          </Button>
        </div>
      </footer>
    </div>
  );
}
