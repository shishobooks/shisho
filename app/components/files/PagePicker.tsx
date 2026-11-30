import {
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import LoadingSpinner from "@/components/library/LoadingSpinner";
import { Button } from "@/components/ui/button";
import {
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormDialog } from "@/components/ui/form-dialog";
import { ScrollArea, ScrollBar } from "@/components/ui/scroll-area";
import { useFilePageUrl } from "@/hooks/useFilePageUrl";
import { cn } from "@/libraries/utils";
import { pageThumbnailSize, type PageSourceFile } from "@/utils/pageUrl";

export interface PagePickerProps {
  file: PageSourceFile;
  pageCount: number;
  currentPage: number | null;
  onSelect: (page: number) => void;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title?: string;
  /** What picking a page is for, for screen readers. */
  description?: string;
  /**
   * The control that opened the picker, focused again on close. Radix returns
   * focus only to a DialogTrigger, so a picker opened any other way needs it.
   */
  returnFocusRef?: React.RefObject<HTMLElement | null>;
}

/**
 * Dialog for selecting a page from a file.
 * Shows a large preview of the focused page with a scrollable thumbnail strip below.
 */
const PagePicker = ({
  file,
  pageCount,
  currentPage,
  onSelect,
  open,
  onOpenChange,
  title = "Select Page",
  description = "Browse pages and select one to use as the cover image.",
  returnFocusRef,
}: PagePickerProps) => {
  const filePageUrl = useFilePageUrl();
  // Track the currently focused/previewed page (not necessarily the selected one)
  const [focusedPage, setFocusedPage] = useState<number>(currentPage ?? 0);
  // Track the last loaded page to avoid flashing during transitions
  const [loadedPage, setLoadedPage] = useState<number | null>(null);
  const thumbnailStripRef = useRef<HTMLDivElement>(null);
  const thumbnailRefs = useRef<Map<number, HTMLButtonElement>>(new Map());

  // Progressive thumbnail loading: main preview loads first, then thumbnails
  // expand outward from the focused page. Only applies on initial open —
  // once thumbnails are unlocked, navigating uses browser cache.
  const [previewLoaded, setPreviewLoaded] = useState(false);
  const [thumbnailLoadRadius, setThumbnailLoadRadius] = useState(0);

  // Reset state whenever `open` turns true. Callers open the picker by setting
  // `open` themselves, so Radix never reports the open through onOpenChange,
  // and currentPage may have changed since this component mounted.
  const prevOpenRef = useRef(open);
  // The page the strip still has to jump to after the picker opens.
  const openingPageRef = useRef<number | null>(null);
  useEffect(() => {
    const justOpened = open && !prevOpenRef.current;
    prevOpenRef.current = open;
    if (!justOpened) return;

    openingPageRef.current = currentPage ?? 0;
    setFocusedPage(currentPage ?? 0);
    setLoadedPage(null);
    setPreviewLoaded(false);
    setThumbnailLoadRadius(0);
  }, [open, currentPage]);

  // After the main preview loads, progressively expand thumbnail loading
  useEffect(() => {
    if (!previewLoaded || !open) return;

    const maxRadius = 20;
    if (thumbnailLoadRadius >= maxRadius) return;

    const timer = setTimeout(() => {
      setThumbnailLoadRadius((prev) => Math.min(prev + 3, maxRadius));
    }, 50);

    return () => clearTimeout(timer);
  }, [previewLoaded, thumbnailLoadRadius, open]);

  // Navigate to previous/next page
  const goToPrevious = useCallback(() => {
    setFocusedPage((prev) => Math.max(0, prev - 1));
  }, []);

  const goToNext = useCallback(() => {
    setFocusedPage((prev) => Math.min(pageCount - 1, prev + 1));
  }, [pageCount]);

  // Jump 10 pages
  const jumpBackward = useCallback(() => {
    setFocusedPage((prev) => Math.max(0, prev - 10));
  }, []);

  const jumpForward = useCallback(() => {
    setFocusedPage((prev) => Math.min(pageCount - 1, prev + 10));
  }, [pageCount]);

  // Handle thumbnail click - focus on that page
  const handleThumbnailClick = (page: number) => {
    setFocusedPage(page);
  };

  // Handle confirming the selection
  const handleConfirmSelection = useCallback(() => {
    onSelect(focusedPage);
    onOpenChange(false);
  }, [focusedPage, onOpenChange, onSelect]);

  // Keyboard navigation (matches CBZReader shortcuts)
  useEffect(() => {
    if (!open) return;

    const handleKeyDown = (e: KeyboardEvent) => {
      switch (e.key) {
        case "ArrowLeft":
        case "a":
        case "A":
          e.preventDefault();
          goToPrevious();
          break;
        case "ArrowRight":
        case "d":
        case "D":
          e.preventDefault();
          goToNext();
          break;
        case "Enter":
          e.preventDefault();
          handleConfirmSelection();
          break;
      }
    };

    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [open, goToPrevious, goToNext, handleConfirmSelection]);

  // Scroll focused thumbnail into view. Right after opening, the dialog's
  // content mounts a frame or two after this runs and is still animating
  // in, where a smooth scroll doesn't land, so the strip jumps to the
  // opening page once its thumbnail is there. Moves after that scroll
  // smoothly.
  useEffect(() => {
    if (!open) return;
    if (openingPageRef.current !== null) {
      if (openingPageRef.current !== focusedPage) return;
      let frame = 0;
      let tries = 0;
      const jump = () => {
        const thumbnail = thumbnailRefs.current.get(focusedPage);
        if (thumbnail) {
          openingPageRef.current = null;
          thumbnail.scrollIntoView({
            behavior: "instant",
            block: "nearest",
            inline: "center",
          });
        } else if (++tries < 10) {
          frame = requestAnimationFrame(jump);
        } else {
          // Never mounted: later moves scroll as usual.
          openingPageRef.current = null;
        }
      };
      frame = requestAnimationFrame(jump);
      return () => cancelAnimationFrame(frame);
    }
    thumbnailRefs.current.get(focusedPage)?.scrollIntoView({
      behavior: "smooth",
      block: "nearest",
      inline: "center",
    });
  }, [focusedPage, open]);

  // Generate visible thumbnail range (focused page ± 20)
  const visibleThumbnails = useMemo(() => {
    const start = Math.max(0, focusedPage - 20);
    const end = Math.min(pageCount - 1, focusedPage + 20);
    const result: number[] = [];
    for (let i = start; i <= end; i++) {
      result.push(i);
    }
    return result;
  }, [focusedPage, pageCount]);

  const canGoPrevious = focusedPage > 0;
  const canGoNext = focusedPage < pageCount - 1;

  // Show loading spinner only on initial load, not during navigation
  const isInitialLoad = loadedPage === null;

  // Track if the user has navigated to a different page than the current one
  const hasChanges = focusedPage !== currentPage;

  return (
    <FormDialog hasChanges={hasChanges} onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="max-w-4xl w-[95vw] h-[90vh] flex flex-col gap-0 p-0 overflow-hidden"
        onCloseAutoFocus={(e) => {
          if (!returnFocusRef?.current) return;
          e.preventDefault();
          returnFocusRef.current.focus();
        }}
      >
        <DialogHeader className="px-6 py-4 pr-14 border-b border-border/50 shrink-0">
          <DialogTitle className="flex items-center justify-between">
            <span>{title}</span>
            <span
              className="text-sm font-normal text-muted-foreground tabular-nums"
              role="status"
            >
              Page {(focusedPage + 1).toLocaleString()} of{" "}
              {pageCount.toLocaleString()}
            </span>
          </DialogTitle>
          <DialogDescription className="sr-only">
            {description}
          </DialogDescription>
        </DialogHeader>

        {/* Main preview area - fixed height calculation */}
        <div className="relative flex-1 min-h-0 bg-black/95 flex items-center justify-center overflow-hidden">
          {/* Navigation buttons - large touch targets */}
          <Button
            aria-label="Previous page"
            className={cn(
              "absolute left-2 top-1/2 -translate-y-1/2 z-10",
              "w-12 h-24 rounded-lg bg-black/40 hover:bg-black/60 backdrop-blur-sm",
              "flex items-center justify-center transition-all duration-200",
              "text-white/70 hover:text-white",
              "disabled:opacity-20",
            )}
            disabled={!canGoPrevious}
            onClick={goToPrevious}
            variant="unstyled"
          >
            <ChevronLeft className="w-8 h-8" />
          </Button>

          <Button
            aria-label="Next page"
            className={cn(
              "absolute right-2 top-1/2 -translate-y-1/2 z-10",
              "w-12 h-24 rounded-lg bg-black/40 hover:bg-black/60 backdrop-blur-sm",
              "flex items-center justify-center transition-all duration-200",
              "text-white/70 hover:text-white",
              "disabled:opacity-20",
            )}
            disabled={!canGoNext}
            onClick={goToNext}
            variant="unstyled"
          >
            <ChevronRight className="w-8 h-8" />
          </Button>

          {/* Tap zones for mobile navigation. They duplicate the labeled
              buttons above for pointer users only, so assistive tech and the
              tab order skip them. */}
          <Button
            aria-hidden
            className="absolute left-0 top-0 w-1/3 h-full z-20 opacity-0"
            disabled={!canGoPrevious}
            onClick={goToPrevious}
            tabIndex={-1}
            variant="unstyled"
          />
          <Button
            aria-hidden
            className="absolute right-0 top-0 w-1/3 h-full z-20 opacity-0"
            disabled={!canGoNext}
            onClick={goToNext}
            tabIndex={-1}
            variant="unstyled"
          />

          {/* Main image container */}
          <div className="w-full h-full flex items-center justify-center p-4 px-16">
            {isInitialLoad && (
              <div className="absolute inset-0 flex items-center justify-center z-10">
                <LoadingSpinner />
              </div>
            )}
            <img
              alt={`Page ${(focusedPage + 1).toLocaleString()}`}
              className="max-h-full max-w-full object-contain rounded shadow-2xl"
              onLoad={() => {
                setLoadedPage(focusedPage);
                if (!previewLoaded) setPreviewLoaded(true);
              }}
              src={filePageUrl(file, focusedPage)}
            />
          </div>
        </div>

        {/* Thumbnail strip */}
        <div className="shrink-0 border-t border-border/50 bg-card">
          {/* Jump buttons and scroll area */}
          <div className="flex items-center gap-2 px-3 py-3">
            <Button
              aria-label="Jump back 10 pages"
              className="shrink-0 h-9 w-9 p-0"
              disabled={focusedPage < 10}
              onClick={jumpBackward}
              size="sm"
              title="Jump back 10 pages"
              variant="ghost"
            >
              <ChevronsLeft className="w-4 h-4" />
            </Button>

            <ScrollArea className="flex-1">
              <div className="flex gap-2 py-1 px-1" ref={thumbnailStripRef}>
                {visibleThumbnails.map((page) => (
                  <Button
                    aria-current={page === currentPage ? "true" : undefined}
                    aria-pressed={page === focusedPage}
                    className={cn(
                      "relative shrink-0 rounded overflow-hidden transition-all duration-150",
                      "border-2 bg-muted",
                      "hover:border-primary/50 hover:scale-105",
                      "focus:outline-none focus-visible:ring-2 focus-visible:ring-primary",
                      page === focusedPage
                        ? "border-primary ring-2 ring-primary/30 scale-105"
                        : page === currentPage
                          ? "border-amber-500/70"
                          : "border-transparent",
                    )}
                    key={page}
                    onClick={() => handleThumbnailClick(page)}
                    ref={(el) => {
                      if (el) {
                        thumbnailRefs.current.set(page, el);
                      } else {
                        thumbnailRefs.current.delete(page);
                      }
                    }}
                    style={{ width: "72px", height: "96px" }}
                    variant="unstyled"
                  >
                    {previewLoaded &&
                    Math.abs(page - focusedPage) <= thumbnailLoadRadius ? (
                      <img
                        alt={`Page ${(page + 1).toLocaleString()}`}
                        className="w-full h-full object-contain"
                        loading="lazy"
                        src={filePageUrl(file, page, pageThumbnailSize(96))}
                      />
                    ) : (
                      <div className="w-full h-full bg-muted animate-pulse" />
                    )}
                    <div
                      className={cn(
                        "absolute bottom-0 left-0 right-0 text-xs text-center py-0.5 font-medium tabular-nums",
                        page === focusedPage
                          ? "bg-primary text-primary-foreground"
                          : "bg-black/70 text-white",
                      )}
                    >
                      {(page + 1).toLocaleString()}
                    </div>
                  </Button>
                ))}
              </div>
              <ScrollBar orientation="horizontal" />
            </ScrollArea>

            <Button
              aria-label="Jump forward 10 pages"
              className="shrink-0 h-9 w-9 p-0"
              disabled={focusedPage >= pageCount - 10}
              onClick={jumpForward}
              size="sm"
              title="Jump forward 10 pages"
              variant="ghost"
            >
              <ChevronsRight className="w-4 h-4" />
            </Button>
          </div>

          {/* Action bar */}
          <div className="flex items-center justify-between gap-4 px-4 py-3 border-t border-border/50 bg-muted/30">
            <p className="text-sm text-muted-foreground">
              <kbd className="px-1.5 py-0.5 rounded bg-muted border text-xs">
                A
              </kbd>{" "}
              <kbd className="px-1.5 py-0.5 rounded bg-muted border text-xs">
                D
              </kbd>{" "}
              or{" "}
              <kbd className="px-1.5 py-0.5 rounded bg-muted border text-xs">
                ←
              </kbd>{" "}
              <kbd className="px-1.5 py-0.5 rounded bg-muted border text-xs">
                →
              </kbd>{" "}
              to navigate,{" "}
              <kbd className="px-1.5 py-0.5 rounded bg-muted border text-xs">
                Enter
              </kbd>{" "}
              to select
            </p>
            <div className="flex gap-2">
              <Button onClick={() => onOpenChange(false)} variant="outline">
                Cancel
              </Button>
              <Button onClick={handleConfirmSelection}>
                Select Page {(focusedPage + 1).toLocaleString()}
              </Button>
            </div>
          </div>
        </div>
      </DialogContent>
    </FormDialog>
  );
};

export default PagePicker;
