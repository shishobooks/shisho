import {
  Bookmark,
  BookmarkPlus,
  ChevronLeft,
  ChevronRight,
  NotebookPen,
  Settings,
  Undo2,
} from "lucide-react";
import React, {
  memo,
  useCallback,
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useLocation, useSearchParams } from "react-router-dom";

import AnnotationsSheet from "@/components/library/AnnotationsSheet";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import ProgressMarks from "@/components/library/ProgressMarks";
import ReaderChapterSelect from "@/components/library/ReaderChapterSelect";
import ReaderHeaderTitle from "@/components/library/ReaderHeaderTitle";
import ReaderTooltip from "@/components/library/ReaderTooltip";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Slider } from "@/components/ui/slider";
import { Switch } from "@/components/ui/switch";
import {
  useCreateAnnotation,
  useDeleteAnnotation,
  useFileAnnotations,
} from "@/hooks/queries/annotations";
import { useFileChapters } from "@/hooks/queries/chapters";
import { useBookReading, useSetPageFlow } from "@/hooks/queries/reading";
import {
  useUpdateUserSettings,
  useUserSettings,
} from "@/hooks/queries/settings";
import { useAutoHideChrome } from "@/hooks/useAutoHideChrome";
import { pagesToProbe, useDetectedPageFlow } from "@/hooks/useDetectedPageFlow";
import { useFollowReadingDirection } from "@/hooks/useFollowReadingDirection";
import { useLeaveReader } from "@/hooks/useLeaveReader";
import { usePageTitle } from "@/hooks/usePageTitle";
import { usePreloadImages } from "@/hooks/usePreloadImages";
import { useReadingProgress } from "@/hooks/useReadingProgress";
import { useSavedPosition } from "@/hooks/useSavedPosition";
import { usePinchZoomed, useSwipeTurn } from "@/hooks/useSwipeTurn";
import {
  annotationTitle,
  isBookmark,
  newClientId,
} from "@/libraries/annotations";
import { toastRequestError } from "@/libraries/api";
import { ACTIVITY_EVENTS } from "@/libraries/readingSession";
import { cn } from "@/libraries/utils";
import {
  AnnotationKindBookmark,
  ReadingDirectionRTL,
  ThumbnailSize256,
  type AnnotationResponse,
  type Chapter,
  type PageFlow,
  type ReadingDirection,
  type ThumbnailSize,
  type UserSettingsPayload,
} from "@/types";
import {
  pageTurnForKey,
  turnInDirection,
  type PageTurn,
} from "@/utils/readerKeys";
import { savedPage } from "@/utils/readingPosition";

// Flatten chapters for progress bar (CBZ/PDF chapters don't nest)
const flattenChapters = (chapters: Chapter[]): Chapter[] => {
  const result: Chapter[] = [];
  for (const ch of chapters) {
    if (ch.start_page != null) {
      result.push(ch);
    }
    if (ch.children) {
      result.push(...flattenChapters(ch.children.filter(Boolean) as Chapter[]));
    }
  }
  return result;
};

// Big enough that rounding moves a page's measured shape by under 1%.
const PROBE_THUMBNAIL_SIZE = ThumbnailSize256;

// How long the scrolled flow waits for the page to settle before writing it
// to the URL. Browsers cap how often a page may rewrite its URL, and
// scrolling can change the page every frame.
const URL_SETTLE_MS = 300;

// How long a swiped page takes to land.
const SLIDE_MS = 180;
// How much of a drag moves the page when there's no page beyond it.
const EDGE_RESISTANCE = 0.25;

const FLOW_LABELS: Record<PageFlow, string> = {
  paginated: "Paginated",
  scrolled: "Scrolled",
};

// Failures share one toast id, so quick changes that all fail show one toast
// instead of a stack.
const toastSaveError = (error: unknown) =>
  toastRequestError(error, "Failed to save reader settings", {
    id: "reader-settings-error",
  });

// In the scrolled flow, the page crossing this line (a fraction of the view's
// height from its top) is the current page.
const CURRENT_PAGE_LINE = 0.1;

// The scrolled flow's current page: the one crossing the line, or the last
// page once scrolled to the end, since a short last page may never reach it.
const pageInView = (
  scroller: HTMLElement,
  pages: (HTMLElement | null)[],
): number => {
  if (scroller.scrollTop + scroller.clientHeight >= scroller.scrollHeight - 1) {
    return pages.length - 1;
  }
  const line =
    scroller.getBoundingClientRect().top +
    scroller.clientHeight * CURRENT_PAGE_LINE;
  let low = 0;
  let high = pages.length - 1;
  while (low < high) {
    const mid = Math.ceil((low + high) / 2);
    const top = pages[mid]?.getBoundingClientRect().top ?? Infinity;
    if (top <= line) low = mid;
    else high = mid - 1;
  }
  return low;
};

interface ScrolledPageProps {
  alt: string;
  src: string;
  scrollerRef: React.RefObject<HTMLElement | null>;
  ref: (el: HTMLDivElement | null) => void;
}

// One page of the scrolled flow. Until its image loads it holds a screen's
// height, so lazy loading leaves the pages far below alone. The reader turns
// off the browser's scroll anchoring, which Safari lacks, so a page wholly
// above the view that grows on load moves the view down by as much itself,
// keeping what the reader is looking at in place.
const ScrolledPage = memo(function ScrolledPage({
  alt,
  src,
  scrollerRef,
  ref,
}: ScrolledPageProps) {
  const boxRef = useRef<HTMLDivElement | null>(null);
  const [loaded, setLoaded] = useState(false);
  const placeholderHeight = useRef<number | null>(null);

  // Whether the page was wholly above the view is decided here, as it grows,
  // not when its image loaded: the reader can scroll in between. Growing
  // doesn't move the page's top, so its placeholder's bottom is that top plus
  // the placeholder's height.
  useLayoutEffect(() => {
    if (!loaded) return;
    const box = boxRef.current;
    const scroller = scrollerRef.current;
    const before = placeholderHeight.current;
    placeholderHeight.current = null;
    if (before == null || !box || !scroller) return;
    const above =
      box.getBoundingClientRect().top + before <=
      scroller.getBoundingClientRect().top + 1;
    if (above) scroller.scrollTop += box.offsetHeight - before;
  }, [loaded, scrollerRef]);

  // The image stays out of the layout until it loads, so the box still has
  // its placeholder height here.
  const handleDone = () => {
    placeholderHeight.current = boxRef.current?.offsetHeight ?? null;
    setLoaded(true);
  };

  return (
    <div
      className={cn("relative", !loaded && "h-dvh")}
      ref={(el) => {
        boxRef.current = el;
        ref(el);
      }}
    >
      {!loaded && (
        <div className="absolute inset-0 flex items-center justify-center">
          <LoadingSpinner />
        </div>
      )}
      <img
        alt={alt}
        className={
          loaded
            ? "block h-auto w-full"
            : "absolute inset-0 h-full w-full opacity-0"
        }
        loading="lazy"
        onError={handleDone}
        onLoad={handleDone}
        src={src}
      />
    </div>
  );
});

interface PageReaderProps {
  fileId: number;
  bookId: number;
  libraryId: string;
  totalPages: number;
  // A page's image URL, or its thumbnail's when given a size.
  getPageUrl: (pageNum: number, size?: ThumbnailSize) => string;
  title?: string;
  // The File's Reading Direction; none runs left to right.
  readingDirection?: ReadingDirection | null;
}

export default function PageReader({
  fileId,
  bookId,
  libraryId,
  totalPages,
  getPageUrl,
  title,
  readingDirection,
}: PageReaderProps) {
  const leaveReader = useLeaveReader(libraryId, bookId);
  // Right to left reverses every sideways turn: keys, swipes, tap zones, the
  // page buttons, and the progress bar, in either flow. The scrolled flow
  // still stacks its pages top to bottom.
  const [followDirection, setFollowDirection] = useFollowReadingDirection();
  const rtl = followDirection && readingDirection === ReadingDirectionRTL;
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();

  const clampPage = (page: number) =>
    Math.max(0, Math.min(page, totalPages - 1));

  // Parse page from URL, default to 0, and keep it within the file. A page
  // this reader wrote there itself, which Back or a reload lands on, follows
  // along and isn't a link to that page.
  const [opening] = useState(() => {
    const urlPage = parseInt(searchParams.get("page") ?? "", 10);
    const named = !isNaN(urlPage);
    return {
      page: named ? clampPage(urlPage) : 0,
      fromLink:
        named &&
        !(location.state as { readerPage?: boolean } | null)?.readerPage,
      // A Bookmark to go to once the File's Annotations load, as the Book
      // page links to. It's kept here since the page the reader writes to
      // the URL replaces it.
      annotationId: searchParams.get("annotation"),
    };
  });
  const urlNamedPage = opening.fromLink;
  const [currentPage, setCurrentPage] = useState(opening.page);

  // The saved page, which a page in the URL overrides, is set while rendering
  // so the first render with a flow already has it, the way a page in the URL
  // does.
  const {
    saved,
    settled: positionSettled,
    failed: positionFailed,
  } = useSavedPosition(fileId);
  // A position with no page, such as one from a copy a user linked, opens at
  // its percentage.
  const savedAt = savedPage(saved, totalPages);
  const [restored, setRestored] = useState(false);
  if (!restored && positionSettled) {
    setRestored(true);
    if (!urlNamedPage && savedAt != null) {
      setCurrentPage(clampPage(savedAt));
    }
  }
  const { opened, openedFromLink, moved, setAway } = useReadingProgress(
    fileId,
    {
      enabled: !positionFailed,
      // A page can pass in seconds, like a webtoon's strips, or take several
      // screens, so the scrolled flow counts reading time per screen, as
      // foliate numbers them.
      getScreen: () => {
        const main = mainRef.current;
        if (flow !== "scrolled" || !main || main.clientHeight === 0)
          return null;
        return Math.floor(main.scrollTop / main.clientHeight + 0.5);
      },
    },
  );

  // Image loading state
  const [imageLoading, setImageLoading] = useState(true);
  const currentPageUrl = getPageUrl(currentPage);
  const imgRef = useRef<HTMLImageElement>(null);
  const mainRef = useRef<HTMLElement>(null);
  const trackRef = useRef<HTMLDivElement>(null);
  const pageRefs = useRef<(HTMLElement | null)[]>([]);

  // The flow: the one chosen while open, else the one saved for the Book,
  // else the one the page shapes suggest. Undefined until it is known, and
  // until the saved page is, so no page shows or saves before it. The flow is
  // a per-Book choice: some comics are made for vertical scrolling.
  const readingQuery = useBookReading(bookId);
  const setPageFlow = useSetPageFlow();
  const [chosenFlow, setChosenFlow] = useState<PageFlow | null>(null);
  // A failed load leaves nothing saved, and the page shapes decide.
  const savedFlowKnown = !readingQuery.isLoading;
  const savedFlow = readingQuery.data?.page_flow ?? null;
  // Thumbnails keep the page's shape at a fraction of its bytes, so a slow
  // connection still learns the shape before the probe gives up.
  const detectedFlow = useDetectedPageFlow(
    savedFlowKnown && !savedFlow && !chosenFlow
      ? pagesToProbe(totalPages).map((page) =>
          getPageUrl(page, PROBE_THUMBNAIL_SIZE),
        )
      : null,
  );
  const flow: PageFlow | undefined = !restored
    ? undefined
    : (chosenFlow ??
      (savedFlowKnown ? (savedFlow ?? detectedFlow) : undefined));
  const scrolled = flow === "scrolled";

  // Once a page shows, where it opened isn't reading, unless a page in the URL
  // moved it from the saved one, which saves. After that each page change
  // saves: at once from a page turn, and a few seconds apart while scrolling,
  // which can change the page every frame. The end is the last page. A scroll
  // with no input yet is pages settling as they load, not reading.
  const openedRef = useRef(false);
  const inputSeenRef = useRef(false);
  // A jump to a Bookmark isn't reading, so the page it lands on, and any the
  // scrolled flow settles on after it, report nothing until the reader's next
  // input. The next page turn saves as usual.
  const jumpedRef = useRef(false);
  // The reader is at a page it jumped to and hasn't turned from there, which
  // isn't reading: no reading time counts.
  const [awayAtJump, setAwayAtJump] = useState(false);
  useEffect(() => {
    const seen = () => {
      inputSeenRef.current = true;
      jumpedRef.current = false;
    };
    const options = { capture: true, passive: true };
    for (const name of ACTIVITY_EVENTS) {
      window.addEventListener(name, seen, options);
    }
    return () => {
      for (const name of ACTIVITY_EVENTS) {
        window.removeEventListener(name, seen, options);
      }
    };
  }, []);
  const reportPage = useEffectEvent((page: number) => {
    const position = {
      page,
      percentage: totalPages > 1 ? page / (totalPages - 1) : 0,
      atEnd: page === totalPages - 1,
    };
    if (openedRef.current) {
      if (scrolled && !inputSeenRef.current) return;
      if (jumpedRef.current) return;
      setAwayAtJump(false);
      moved(position, scrolled ? undefined : { saveAfterMs: 0 });
      return;
    }
    openedRef.current = true;
    // A link counts once: Back to this entry later, or a reload, takes the saved
    // page like any other page the reader wrote there.
    if (urlNamedPage) {
      setSearchParams(
        { page: page.toString() },
        { replace: true, state: { readerPage: true } },
      );
    }
    if (urlNamedPage && (savedAt ?? 0) !== page) {
      openedFromLink(position);
    } else {
      opened({ ...position, atEnd: false });
    }
  });
  const pageShowing = flow !== undefined;
  useEffect(() => {
    if (pageShowing) reportPage(currentPage);
  }, [pageShowing, currentPage]);

  // Reset scroll position on page change (layout effect to avoid flash).
  // The scrolled flow moves the view itself.
  useLayoutEffect(() => {
    if (!scrolled) mainRef.current?.scrollTo(0, 0);
  }, [currentPage, scrolled]);

  // Entering the scrolled flow shows the current page, and takes focus so
  // Space and Page Down scroll the pages, unless something else has it:
  // taking it from the open settings would close them, whether scrolling was
  // picked there or the flow settled on it while they were open.
  const showCurrentPage = useEffectEvent(() => {
    pageRefs.current[currentPage]?.scrollIntoView({ block: "start" });
    const main = mainRef.current;
    const focused = document.activeElement;
    if (
      main &&
      (!focused || focused === document.body || main.contains(focused))
    ) {
      main.focus({ preventScroll: true });
    }
  });
  useLayoutEffect(() => {
    if (scrolled) showCurrentPage();
  }, [scrolled]);

  // Scrolling moves the current page, at most once a frame.
  const scrollFrame = useRef(0);
  useEffect(() => () => cancelAnimationFrame(scrollFrame.current), []);
  const handleScroll = () => {
    if (scrollFrame.current) return;
    scrollFrame.current = requestAnimationFrame(() => {
      scrollFrame.current = 0;
      const main = mainRef.current;
      if (!main) return;
      setCurrentPage(pageInView(main, pageRefs.current.slice(0, totalPages)));
    });
  };

  // Reset loading state when the page URL changes
  useEffect(() => {
    // If the image is already cached by the browser, it may be complete immediately
    const image = imgRef.current;
    if (image?.complete && image.naturalWidth > 0) {
      setImageLoading(false);
      return;
    }
    setImageLoading(true);
    // A neighbor that failed off-screen keeps its element and fires nothing
    // more when it becomes the current page, so ask for it again.
    if (image?.complete) image.src = currentPageUrl;
  }, [currentPageUrl]);

  usePageTitle(title ? `Reading: ${title}` : "Reader");

  // Fetch chapters
  const { data: chapters = [] } = useFileChapters(fileId);
  const flatChapters = useMemo(() => flattenChapters(chapters), [chapters]);

  // Fetch and update viewer settings
  const { data: settings, isLoading: settingsLoading } = useUserSettings();
  const updateSettings = useUpdateUserSettings();
  const preloadCount = settings?.preload_count ?? 3;
  const fitMode = settings?.fit_mode ?? "fit-height";
  const fitWidth = fitMode === "fit-width";
  const hideChrome = settings?.viewer_hide_chrome ?? false;
  const settingsReady = !settingsLoading && settings != null;
  const saveSetting = (payload: UserSettingsPayload, onFailure?: () => void) =>
    updateSettings.mutate(payload, {
      onError: (error) => {
        onFailure?.();
        toastSaveError(error);
      },
    });
  // The preload slider shows a local draft while it is dragged and saves once
  // on release. The draft yields to the saved value when that changes, and is
  // dropped if the save fails so the slider shows what is actually stored.
  const [preloadDraft, setPreloadDraft] = useState<number | null>(null);
  useEffect(() => {
    setPreloadDraft(null);
  }, [preloadCount]);

  const { chromeVisible, toggleChrome } = useAutoHideChrome(hideChrome);

  const chooseFlow = (next: PageFlow) => {
    setChosenFlow(next);
    setPageFlow.mutate(
      { bookId, payload: { page_flow: next } },
      {
        onError: (error) => {
          setChosenFlow(null);
          toastSaveError(error);
        },
      },
    );
  };

  // Sync URL with current page, once it settles in the scrolled flow
  useEffect(() => {
    const urlPage = parseInt(searchParams.get("page") || "0", 10);
    if (urlPage === currentPage) return;
    const write = () =>
      setSearchParams(
        { page: currentPage.toString() },
        { replace: true, state: { readerPage: true } },
      );
    if (!scrolled) {
      write();
      return;
    }
    const timer = setTimeout(write, URL_SETTLE_MS);
    return () => clearTimeout(timer);
  }, [currentPage, scrolled, searchParams, setSearchParams]);

  // One stable ref callback per page, so a page change doesn't re-render
  // every page of the scrolled flow.
  const pageRefSetters = useMemo(
    () =>
      Array.from(
        { length: totalPages },
        (_, page) => (el: HTMLElement | null) => {
          pageRefs.current[page] = el;
        },
      ),
    [totalPages],
  );

  // Navigate to page. Nothing turns until a page shows: the opening is
  // reported then, and a move made before it would be taken for where the
  // reader opened, saving nothing.
  const goToPage = useCallback(
    (page: number) => {
      if (page < 0 || flow === undefined) return;
      if (page >= totalPages) {
        // Past the last page, out the way the header's Back goes.
        leaveReader();
        return;
      }
      setCurrentPage(page);
      if (scrolled) {
        pageRefs.current[page]?.scrollIntoView({ block: "start" });
      }
    },
    [totalPages, leaveReader, flow, scrolled],
  );

  // The user's Bookmarks and Highlights in the File. A page-based File has
  // only page Bookmarks.
  const fileAnnotations = useFileAnnotations(fileId);
  const annotations = fileAnnotations.data?.annotations;
  const createAnnotation = useCreateAnnotation(fileId);
  const deleteAnnotation = useDeleteAnnotation(fileId);
  const [annotationsOpen, setAnnotationsOpen] = useState(false);
  // Time jumping among or making Bookmarks isn't reading.
  useEffect(() => {
    setAway(awayAtJump || annotationsOpen);
  }, [setAway, awayAtJump, annotationsOpen]);
  const bookmarksHere =
    annotations?.filter(
      (annotation) => isBookmark(annotation) && annotation.page === currentPage,
    ) ?? [];
  const bookmarked = bookmarksHere.length > 0;

  const toggleBookmark = async () => {
    if (bookmarked) {
      try {
        await Promise.all(
          bookmarksHere.map((annotation) =>
            deleteAnnotation.mutateAsync(annotation.id),
          ),
        );
      } catch (error) {
        toastRequestError(error, "Failed to remove bookmark");
      }
      return;
    }
    try {
      await createAnnotation.mutateAsync({
        kind: AnnotationKindBookmark,
        page: currentPage,
        client_id: newClientId(),
        made_at: new Date().toISOString(),
      });
    } catch (error) {
      toastRequestError(error, "Failed to add bookmark");
    }
  };

  // Where the reader was before jumping to Bookmarks, for the way back: the
  // page it last read, however many jumps it has made since. Going back is a
  // page turn like any other, which saves nothing new from there.
  const [jumpedFrom, setJumpedFrom] = useState<number | null>(null);
  const jumpToPage = (page: number) => {
    const target = clampPage(page);
    if (flow === undefined || target === currentPage) return;
    jumpedRef.current = true;
    if (awayAtJump && target === jumpedFrom) {
      // Back where it jumped from, by another Bookmark: as Back goes.
      setJumpedFrom(null);
      setAwayAtJump(false);
    } else {
      if (!awayAtJump) setJumpedFrom(currentPage);
      setAwayAtJump(true);
    }
    goToPage(target);
  };
  const jumpToAnnotation = (annotation: AnnotationResponse) => {
    if (annotation.page != null) jumpToPage(annotation.page);
  };
  const goBack = () => {
    if (jumpedFrom == null) return;
    setJumpedFrom(null);
    setAwayAtJump(false);
    goToPage(jumpedFrom);
  };

  // A Bookmark named in the URL opens once per mount, when both it and a
  // page are there to go from.
  const linkedAnnotationRef = useRef(opening.annotationId);
  const openLinkedAnnotation = useEffectEvent(() => {
    const id = linkedAnnotationRef.current;
    if (id == null || !annotations || flow === undefined) return;
    linkedAnnotationRef.current = null;
    const annotation = annotations.find((a) => String(a.id) === id);
    if (annotation) jumpToAnnotation(annotation);
  });
  useEffect(() => {
    openLinkedAnnotation();
  }, [annotations, flow]);

  // The marks go to a Bookmark as the Bookmarks panel does, offering Back,
  // with the latest pages to come back to.
  const jumpToPageRef = useRef(jumpToPage);
  useEffect(() => {
    jumpToPageRef.current = jumpToPage;
  });

  // Built once per change, not on every page turn, since each mark is a
  // tooltip of its own.
  const progressMarks = useMemo(
    () =>
      totalPages > 1
        ? [
            ...flatChapters.flatMap((ch) =>
              ch.start_page == null
                ? []
                : [
                    {
                      kind: "chapter" as const,
                      position: ch.start_page / (totalPages - 1),
                      label: ch.title,
                      onSelect: () => goToPage(ch.start_page!),
                    },
                  ],
            ),
            ...(annotations ?? []).flatMap((annotation) => {
              const { page } = annotation;
              if (!isBookmark(annotation) || page == null) return [];
              return [
                {
                  kind: "bookmark" as const,
                  position: page / (totalPages - 1),
                  label: annotationTitle(annotation),
                  note: annotation.note,
                  onSelect: () => jumpToPageRef.current(page),
                },
              ];
            }),
          ]
        : [],
    [annotations, flatChapters, goToPage, totalPages],
  );

  // Keyboard navigation
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      const turn = turnInDirection(pageTurnForKey(e), rtl);
      if (turn === "next") goToPage(currentPage + 1);
      else if (turn === "prev") goToPage(currentPage - 1);
    };

    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [currentPage, goToPage, rtl]);

  // The slide in progress: its timer, and how to finish it right away.
  const slideRef = useRef<{ timer: number; finish: () => void } | null>(null);
  const moveTrack = useCallback((x: number, animate: boolean) => {
    const track = trackRef.current;
    if (!track) return;
    track.style.transition = animate
      ? `transform ${SLIDE_MS}ms ease-out`
      : "none";
    track.style.transform = `translateX(${x}px)`;
  }, []);

  // Whatever turned the page, its neighbors are in place now. Cleaning up on
  // each change also stops a slide that a key press or a jump replaced.
  useLayoutEffect(() => {
    const track = trackRef.current;
    if (track) {
      track.style.transition = "none";
      track.style.transform = "";
      track.style.removeProperty("--panel-top");
      track.style.removeProperty("--panel-height");
    }
    return () => {
      if (slideRef.current) window.clearTimeout(slideRef.current.timer);
      slideRef.current = null;
    };
  }, [currentPage]);

  // A swipe names its turn by the way the finger went, so the track slides
  // that way whatever the Reading Direction; which page it brings follows it.
  const handleSwipe = useCallback(
    (swiped: PageTurn) => {
      const turn = turnInDirection(swiped, rtl);
      const target = currentPage + (turn === "next" ? 1 : -1);
      const reduceMotion = window.matchMedia?.(
        "(prefers-reduced-motion: reduce)",
      ).matches;
      const main = mainRef.current;
      // Past either end there's no page to slide in.
      if (target < 0 || target >= totalPages || reduceMotion || !main) {
        moveTrack(0, false);
        goToPage(target);
        return;
      }
      moveTrack(swiped === "next" ? -main.clientWidth : main.clientWidth, true);
      const finish = () => goToPage(target);
      slideRef.current = { timer: window.setTimeout(finish, SLIDE_MS), finish };
    },
    [currentPage, goToPage, moveTrack, rtl, totalPages],
  );
  const swipeDrag = useMemo(
    () => ({
      onDrag: (dx: number) => {
        const main = mainRef.current;
        const track = trackRef.current;
        if (!main || !track) return;
        // A neighbor waits level with what's on screen, not with the top of a
        // tall page scrolled partway down.
        track.style.setProperty("--panel-top", `${main.scrollTop}px`);
        track.style.setProperty("--panel-height", `${main.clientHeight}px`);
        // A drag to the left brings in the page on the right: the next
        // page, or in a right to left book the previous one.
        const towardNext = dx < 0 !== rtl;
        const hasPage = towardNext
          ? currentPage < totalPages - 1
          : currentPage > 0;
        moveTrack(hasPage ? dx : dx * EDGE_RESISTANCE, false);
      },
      onDragEnd: () => moveTrack(0, true),
    }),
    [currentPage, moveTrack, rtl, totalPages],
  );
  const { onTouchStart: startSwipe, ...swipeRest } = useSwipeTurn(
    handleSwipe,
    swipeDrag,
  );
  const zoomed = usePinchZoomed();
  const swipeHandlers = {
    ...swipeRest,
    onTouchStart: (e: React.TouchEvent) => {
      // A new swipe doesn't wait for the last one to land.
      slideRef.current?.finish();
      startSwipe(e);
    },
  };

  // The current page and its neighbors are the reader's own images, so a
  // swipe can show the next page as it comes in.
  // The current page comes first, so it's first in line for a PDF render.
  const panelPages = [currentPage, currentPage + 1, currentPage - 1].filter(
    (page) => page >= 0 && page < totalPages,
  );
  // The pages past those, nearest first.
  const preloadUrls: string[] = [];
  if (flow === "paginated") {
    for (let distance = 2; distance <= preloadCount; distance++) {
      if (currentPage + distance < totalPages) {
        preloadUrls.push(getPageUrl(currentPage + distance));
      }
      if (currentPage - distance >= 0) {
        preloadUrls.push(getPageUrl(currentPage - distance));
      }
    }
  }
  usePreloadImages(preloadUrls);

  // Find current chapter
  const currentChapter = useMemo(() => {
    const filtered = flatChapters.filter(
      (ch) => ch.start_page != null && ch.start_page <= currentPage,
    );
    return filtered[filtered.length - 1];
  }, [flatChapters, currentPage]);

  // Progress percentage
  const progressPercent =
    totalPages > 1 ? (currentPage / (totalPages - 1)) * 100 : 0;

  // Handle progress bar click
  const handleProgressClick = (e: React.MouseEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    // Right to left, the bar starts at the right.
    const x = rtl ? rect.right - e.clientX : e.clientX - rect.left;
    const percent = x / rect.width;
    const targetPage = Math.round(percent * (totalPages - 1));
    goToPage(Math.max(0, Math.min(targetPage, totalPages - 1)));
  };

  // The turn each side of the screen makes, left first.
  const sideTurns: { side: "left" | "right"; turn: PageTurn }[] = [
    { side: "left", turn: turnInDirection("prev", rtl) },
    { side: "right", turn: turnInDirection("next", rtl) },
  ];

  const turnPage = (turn: PageTurn) =>
    goToPage(currentPage + (turn === "next" ? 1 : -1));
  const pageButton = ({ side, turn }: (typeof sideTurns)[number]) => (
    <Button
      aria-label={turn === "next" ? "Next page" : "Previous page"}
      disabled={!flow || (turn === "prev" && currentPage === 0)}
      onClick={() => turnPage(turn)}
      size="icon"
      variant="ghost"
    >
      {side === "left" ? (
        <ChevronLeft className="h-5 w-5" />
      ) : (
        <ChevronRight className="h-5 w-5" />
      )}
    </Button>
  );

  const handleProgressKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Home") goToPage(0);
    else if (e.key === "End") goToPage(totalPages - 1);
    else return;
    e.preventDefault();
  };

  return (
    <div className="fixed inset-x-0 bottom-0 top-[var(--banner-height,0px)] bg-background flex flex-col">
      {/* Header */}
      <header
        className={cn(
          "flex items-center gap-2 px-4 py-2 border-b bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/60",
          hideChrome &&
            "fixed top-[var(--banner-height,0px)] inset-x-0 z-20 transition-transform duration-300",
          hideChrome && !chromeVisible && "-translate-y-full",
        )}
      >
        <ReaderHeaderTitle
          bookId={bookId}
          libraryId={libraryId}
          title={title || "Reader"}
        />
        <div className="flex min-w-0 items-center gap-2">
          {/* Chapter dropdown */}
          {flatChapters.length > 0 && (
            <ReaderChapterSelect
              // Nothing turns until a page shows (goToPage).
              disabled={!flow}
              entries={flatChapters.map((ch) => ({
                value: String(ch.id),
                label: ch.title,
              }))}
              onValueChange={(value) => {
                const ch = flatChapters.find((c) => c.id === Number(value));
                if (ch?.start_page != null) {
                  goToPage(ch.start_page);
                }
              }}
              value={currentChapter ? String(currentChapter.id) : ""}
            />
          )}

          <ReaderTooltip label="Your bookmarks in this book">
            <Button
              aria-label="Bookmarks and highlights"
              disabled={!flow}
              onClick={() => setAnnotationsOpen(true)}
              size="icon"
              variant="ghost"
            >
              <NotebookPen className="h-4 w-4" />
            </Button>
          </ReaderTooltip>
          <ReaderTooltip
            label={
              bookmarked
                ? "Remove the bookmark on this page"
                : "Bookmark this page"
            }
          >
            <Button
              // The name says which, so it isn't also a pressed toggle.
              aria-label={bookmarked ? "Remove bookmark" : "Add bookmark"}
              disabled={
                !flow ||
                !annotations ||
                createAnnotation.isPending ||
                deleteAnnotation.isPending
              }
              onClick={toggleBookmark}
              size="icon"
              variant="ghost"
            >
              {bookmarked ? (
                <Bookmark className="h-4 w-4 fill-current text-primary" />
              ) : (
                <BookmarkPlus className="h-4 w-4" />
              )}
            </Button>
          </ReaderTooltip>

          {/* Settings */}
          <Popover>
            <ReaderTooltip label="Reader settings">
              <PopoverTrigger asChild>
                <Button
                  aria-label="Reader settings"
                  size="icon"
                  variant="ghost"
                >
                  <Settings className="h-4 w-4" />
                </Button>
              </PopoverTrigger>
            </ReaderTooltip>
            <PopoverContent
              align="end"
              className="w-64"
              // In the scrolled flow focus goes back to the pages, not the
              // gear, so Space and Page Down scroll them again.
              onCloseAutoFocus={(event) => {
                if (!scrolled) return;
                event.preventDefault();
                mainRef.current?.focus({ preventScroll: true });
              }}
            >
              <div className="space-y-4">
                <div>
                  <p className="text-sm font-medium">
                    Preload Count: {preloadDraft ?? preloadCount}
                  </p>
                  <Slider
                    className="mt-2"
                    disabled={!settingsReady}
                    max={10}
                    min={1}
                    onValueChange={([value]) => setPreloadDraft(value)}
                    onValueCommit={([value]) =>
                      saveSetting({ preload_count: value }, () =>
                        setPreloadDraft(null),
                      )
                    }
                    step={1}
                    thumbLabel="Preload count"
                    value={[preloadDraft ?? preloadCount]}
                  />
                </div>
                <div>
                  <p className="text-sm font-medium" id="page-flow-label">
                    Flow
                  </p>
                  <div
                    aria-labelledby="page-flow-label"
                    className="flex gap-2 mt-2"
                    role="group"
                  >
                    {(["paginated", "scrolled"] as const).map((f) => (
                      <Button
                        aria-pressed={flow === f}
                        disabled={!flow}
                        key={f}
                        onClick={() => chooseFlow(f)}
                        size="sm"
                        variant={flow === f ? "default" : "outline"}
                      >
                        {FLOW_LABELS[f]}
                      </Button>
                    ))}
                  </div>
                  <p className="mt-1 text-xs text-muted-foreground">
                    {chosenFlow || savedFlow
                      ? "Saved for this book."
                      : "Picked from the page shapes until you choose."}
                  </p>
                </div>
                {!scrolled && (
                  <div>
                    <p className="text-sm font-medium" id="page-fit-mode-label">
                      Fit Mode
                    </p>
                    <div
                      aria-labelledby="page-fit-mode-label"
                      className="flex gap-2 mt-2"
                      role="group"
                    >
                      <Button
                        aria-pressed={fitMode === "fit-height"}
                        disabled={!settingsReady}
                        onClick={() => saveSetting({ fit_mode: "fit-height" })}
                        size="sm"
                        variant={
                          fitMode === "fit-height" ? "default" : "outline"
                        }
                      >
                        Fit Height
                      </Button>
                      <Button
                        aria-pressed={fitMode === "fit-width"}
                        disabled={!settingsReady}
                        onClick={() => saveSetting({ fit_mode: "fit-width" })}
                        size="sm"
                        variant={
                          fitMode === "fit-width" ? "default" : "outline"
                        }
                      >
                        Fit Width
                      </Button>
                    </div>
                  </div>
                )}
                <div>
                  <div className="flex items-center justify-between">
                    <Label htmlFor="follow-reading-direction">
                      Follow Reading Direction
                    </Label>
                    <Switch
                      checked={followDirection}
                      id="follow-reading-direction"
                      onCheckedChange={setFollowDirection}
                    />
                  </div>
                  <p className="mt-1 text-xs text-muted-foreground">
                    {followDirection
                      ? "Right to left books turn the other way. Saved in this browser."
                      : "Every book turns left to right. Saved in this browser."}
                  </p>
                </div>
                <div className="flex items-center justify-between">
                  <Label htmlFor="hide-chrome">Auto-hide controls</Label>
                  <Switch
                    checked={hideChrome}
                    disabled={!settingsReady}
                    id="hide-chrome"
                    onCheckedChange={(checked) =>
                      saveSetting({ viewer_hide_chrome: checked })
                    }
                  />
                </div>
              </div>
            </PopoverContent>
          </Popover>
        </div>
      </header>
      <AnnotationsSheet
        fileId={fileId}
        onJump={jumpToAnnotation}
        onOpenChange={setAnnotationsOpen}
        open={annotationsOpen}
      />

      {/* Page Display */}
      <main
        className={cn(
          "flex bg-black relative",
          hideChrome
            ? "fixed inset-x-0 bottom-0 top-[var(--banner-height,0px)]"
            : "flex-1",
          scrolled
            ? "flex-col items-center overflow-y-auto outline-none [overflow-anchor:none]"
            : fitWidth
              ? "items-stretch justify-start overflow-y-auto overflow-x-hidden"
              : "items-center justify-center overflow-hidden",
          // Keeps a sideways drag for the swipe handlers below.
          flow === "paginated" && !zoomed && "touch-pan-y touch-pinch-zoom",
        )}
        onScroll={scrolled ? handleScroll : undefined}
        ref={mainRef}
        tabIndex={scrolled ? -1 : undefined}
        {...(flow === "paginated" ? swipeHandlers : {})}
      >
        {!flow && (
          <div className="m-auto">
            <LoadingSpinner />
          </div>
        )}

        {/* Scrolled flow: every page in one column. With auto-hide on, a
            tap anywhere toggles the controls, since there are no tap zones
            to turn pages; keyboard users get a button that shows on focus. */}
        {scrolled && hideChrome && (
          <Button
            className="sr-only focus-visible:not-sr-only focus-visible:fixed focus-visible:bottom-24 focus-visible:left-1/2 focus-visible:z-30 focus-visible:-translate-x-1/2"
            onClick={toggleChrome}
            variant="secondary"
          >
            Toggle controls
          </Button>
        )}
        {scrolled && (
          <div
            className="w-full max-w-3xl"
            onClick={hideChrome ? toggleChrome : undefined}
          >
            {Array.from({ length: totalPages }, (_, page) => (
              <ScrolledPage
                alt={`Page ${(page + 1).toLocaleString()}`}
                key={page}
                ref={pageRefSetters[page]}
                scrollerRef={mainRef}
                src={getPageUrl(page)}
              />
            ))}
          </div>
        )}

        {flow === "paginated" && (
          <>
            {/* Tap zones for mobile navigation. They duplicate the labeled
                footer buttons for pointer users only, so assistive tech, the
                tab order, and mouse focus skip them. */}
            {sideTurns.map(({ side, turn }) => (
              <Button
                aria-hidden
                className={cn(
                  "absolute top-0 w-1/3 h-full z-10 opacity-0",
                  side === "left" ? "left-0" : "right-0",
                )}
                disabled={turn === "prev" && currentPage === 0}
                key={side}
                onClick={() => turnPage(turn)}
                onMouseDown={(e) => e.preventDefault()}
                tabIndex={-1}
                variant="ghost"
              />
            ))}

            {/* Center tap zone: toggle chrome on mobile */}
            {hideChrome && (
              <Button
                aria-label="Toggle controls"
                className="absolute left-1/3 top-0 w-1/3 h-full z-10 opacity-0"
                onClick={toggleChrome}
                variant="ghost"
              />
            )}

            {/* Loading spinner. It takes no touches: the rest of a touch goes
                to the element it started on, so a swipe begun on the spinner
                would be lost when the page loads and the spinner goes. */}
            {imageLoading && (
              <div className="pointer-events-none absolute inset-0 flex items-center justify-center z-[5] bg-black/60">
                <LoadingSpinner />
              </div>
            )}

            {/* Moves with a swipe. Each page keeps its element as it changes
                places, so the next page is already there when it lands. */}
            <div
              className={cn(
                "will-change-transform",
                fitWidth ? "relative flex w-full" : "absolute inset-0",
              )}
              data-testid="page-track"
              ref={trackRef}
            >
              {panelPages.map((page) => {
                const offset = page - currentPage;
                // Which side of the current page it waits on.
                const side = rtl ? -offset : offset;
                return (
                  <div
                    aria-hidden={offset !== 0 || undefined}
                    className={cn(
                      "flex w-full",
                      !fitWidth && "items-center justify-center",
                      offset === 0
                        ? !fitWidth && "absolute inset-0"
                        : "absolute left-0 top-[var(--panel-top,0px)] h-[var(--panel-height,100%)] overflow-hidden",
                      side < 0 && "-translate-x-full",
                      side > 0 && "translate-x-full",
                    )}
                    key={page}
                  >
                    <img
                      alt={
                        offset === 0
                          ? `Page ${(page + 1).toLocaleString()}`
                          : ""
                      }
                      className={
                        fitWidth
                          ? "my-auto h-auto w-full"
                          : "max-h-full max-w-full object-contain"
                      }
                      draggable={false}
                      onError={
                        offset === 0 ? () => setImageLoading(false) : undefined
                      }
                      onLoad={
                        offset === 0 ? () => setImageLoading(false) : undefined
                      }
                      ref={offset === 0 ? imgRef : undefined}
                      src={getPageUrl(page)}
                    />
                  </div>
                );
              })}
            </div>
          </>
        )}
      </main>

      {/* Controls */}
      <footer
        className={cn(
          "border-t bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/60",
          hideChrome &&
            "fixed bottom-0 inset-x-0 z-20 transition-transform duration-300",
          hideChrome && !chromeVisible && "translate-y-full",
        )}
      >
        {/* Progress Bar. The window's arrow-key handler already turns pages,
            so the bar adds only Home and End for keyboard seeking. */}
        <div className="px-4 pt-3">
          <div
            aria-disabled={!flow || undefined}
            aria-label="Reading progress"
            aria-valuemax={totalPages}
            aria-valuemin={1}
            aria-valuenow={currentPage + 1}
            aria-valuetext={`Page ${(currentPage + 1).toLocaleString()} of ${totalPages.toLocaleString()}`}
            className="relative h-1.5 bg-muted rounded-full cursor-pointer focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
            onClick={handleProgressClick}
            onKeyDown={handleProgressKeyDown}
            role="slider"
            tabIndex={0}
          >
            <div
              className={cn(
                "absolute inset-y-0 bg-primary rounded-full",
                rtl ? "right-0" : "left-0",
              )}
              style={{ width: `${progressPercent}%` }}
            />
            {/* The marks jump, so they wait for a page as the rest do. */}
            <ProgressMarks marks={flow ? progressMarks : []} rtl={rtl} />
          </div>
          {currentChapter && (
            <div className="text-xs text-muted-foreground mt-1">
              {currentChapter.title}
            </div>
          )}
        </div>

        {/* Navigation buttons */}
        <div className="flex items-center justify-between px-4 py-2">
          {pageButton(sideTurns[0])}
          <div className="flex min-w-0 flex-wrap items-center justify-center gap-x-2">
            <span className="text-sm text-muted-foreground">
              Page {(currentPage + 1).toLocaleString()} of{" "}
              {totalPages.toLocaleString()}
            </span>
            {jumpedFrom != null && (
              <Button onClick={goBack} size="sm" variant="ghost">
                <Undo2 className="h-4 w-4" />
                Back to page {(jumpedFrom + 1).toLocaleString()}
              </Button>
            )}
          </div>
          {pageButton(sideTurns[1])}
        </div>
      </footer>
    </div>
  );
}
