import { ChevronLeft, ZoomIn, ZoomOut } from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { cn } from "@/libraries/utils";

export interface CoverViewerImage {
  /** Names the image beside the others, as "Current" and "New". */
  label: string;
  src: string;
  alt: string;
  /** A CBZ or PDF page, drawn on white as the page is. */
  page?: boolean;
}

const MAX_ZOOM = 4;

/**
 * A cover shown as large as the window allows, with zoom. Given more than
 * one, as a cover now and the one a match brings, it shows them side by
 * side with their sizes in pixels, and clicking one zooms into it. Open
 * while mounted, so each opening starts afresh.
 */
const CoverViewer = ({
  title,
  images,
  start,
  onOpenChange,
}: {
  title: string;
  images: CoverViewerImage[];
  /** The image to zoom into first, else every image side by side. */
  start?: number;
  onOpenChange: (open: boolean) => void;
}) => {
  const [focused, setFocusedState] = useState<number | null>(() =>
    images.length > 1 ? (start ?? null) : 0,
  );
  const [zoom, setZoom] = useState(1);
  const [sizes, setSizes] = useState<Record<string, string>>({});
  const setFocused = (i: number | null) => {
    setFocusedState(i);
    setZoom(1);
  };
  const one = focused !== null ? images[focused] : undefined;
  const measured =
    (img: CoverViewerImage) => (e: { currentTarget: HTMLImageElement }) => {
      const el = e.currentTarget;
      setSizes((s) => ({
        ...s,
        [img.src]: `${el.naturalWidth} × ${el.naturalHeight}`,
      }));
    };
  return (
    <Dialog onOpenChange={onOpenChange} open>
      <DialogContent className="max-h-[95vh] w-[min(95vw,72rem)] max-w-none sm:max-w-none">
        <DialogHeader>
          <DialogTitle className="break-words">
            {title}
            {one && images.length > 1 && (
              <span className="font-normal text-muted-foreground">
                {" · "}
                {one.label}
              </span>
            )}
          </DialogTitle>
        </DialogHeader>
        <DialogBody className="space-y-3">
          {one ? (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  {images.length > 1 && (
                    <Button
                      className="-ml-2"
                      onClick={() => setFocused(null)}
                      size="sm"
                      variant="ghost"
                    >
                      <ChevronLeft aria-hidden="true" />
                      Side by side
                    </Button>
                  )}
                  {sizes[one.src] && (
                    <span className="text-xs text-muted-foreground tabular-nums">
                      {sizes[one.src]}
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-1">
                  <span className="mr-2 hidden text-xs text-muted-foreground sm:inline">
                    Click to zoom, scroll to move around
                  </span>
                  <Button
                    aria-label="Zoom out"
                    disabled={zoom <= 1}
                    onClick={() => setZoom((z) => Math.max(1, z - 1))}
                    size="icon-sm"
                    variant="ghost"
                  >
                    <ZoomOut />
                  </Button>
                  <span className="w-9 text-center text-xs text-muted-foreground tabular-nums">
                    {zoom === 1 ? "Fit" : `${zoom}×`}
                  </span>
                  <Button
                    aria-label="Zoom in"
                    disabled={zoom >= MAX_ZOOM}
                    onClick={() => setZoom((z) => Math.min(MAX_ZOOM, z + 1))}
                    size="icon-sm"
                    variant="ghost"
                  >
                    <ZoomIn />
                  </Button>
                </div>
              </div>
              <div
                // The ring for the image's button goes on the box that
                // scrolls, which would cut it off.
                className={cn(
                  "h-[75vh] rounded-md has-[:focus-visible]:ring-1 has-[:focus-visible]:ring-ring",
                  zoom > 1
                    ? "overflow-auto"
                    : "flex items-center justify-center overflow-hidden",
                )}
              >
                <Button
                  aria-label={zoom === 1 ? "Zoom in" : "Zoom out"}
                  className={cn(
                    "focus-visible:ring-0",
                    zoom === 1
                      ? "flex size-full cursor-zoom-in items-center justify-center"
                      : // At least as wide as the box, so an image narrower
                        // than it stays centered, and as wide as the image,
                        // so a wider one scrolls from its left edge.
                        "block w-max min-w-full cursor-zoom-out",
                  )}
                  onClick={() => setZoom((z) => (z === 1 ? 2 : 1))}
                  variant="unstyled"
                >
                  <img
                    alt={one.alt}
                    className={cn(
                      "rounded-sm shadow-sm",
                      zoom === 1
                        ? "max-h-full max-w-full object-contain"
                        : "mx-auto block max-w-none",
                      one.page && "bg-white",
                    )}
                    onLoad={measured(one)}
                    src={one.src}
                    style={zoom > 1 ? { height: `${zoom * 75}vh` } : undefined}
                  />
                </Button>
              </div>
            </>
          ) : (
            <div className="grid grid-cols-2 gap-4">
              {images.map((img, i) => (
                <figure className="min-w-0 space-y-2" key={img.src}>
                  <Button
                    aria-label={`Zoom into ${img.label.toLowerCase()}`}
                    className="group flex h-[65vh] w-full cursor-zoom-in items-center justify-center"
                    onClick={() => setFocused(i)}
                    variant="unstyled"
                  >
                    <img
                      alt={img.alt}
                      className={cn(
                        "max-h-full max-w-full rounded-sm object-contain shadow-sm transition group-hover:ring-2 group-hover:ring-primary/50",
                        img.page && "bg-white",
                      )}
                      onLoad={measured(img)}
                      src={img.src}
                    />
                  </Button>
                  <figcaption className="text-center text-sm font-medium">
                    {img.label}
                    {sizes[img.src] && (
                      <span className="ml-2 font-normal text-muted-foreground tabular-nums">
                        {sizes[img.src]}
                      </span>
                    )}
                  </figcaption>
                </figure>
              ))}
            </div>
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
};

export default CoverViewer;
