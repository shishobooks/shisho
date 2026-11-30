import { useRef, useState } from "react";

import type { RecognitionArea } from "@/libraries/textRecognition";
import { cn } from "@/libraries/utils";

interface Drag {
  x0: number;
  y0: number;
  x1: number;
  y1: number;
}

// A drag smaller than this, as a fraction of the page, is a click, which
// clears the area.
const MIN_SIZE = 0.02;

const clamp = (value: number) => Math.min(1, Math.max(0, value));

const toArea = ({ x0, y0, x1, y1 }: Drag): RecognitionArea => ({
  left: Math.min(x0, x1),
  top: Math.min(y0, y1),
  right: Math.max(x0, x1),
  bottom: Math.max(y0, y1),
});

export interface PageAreaSelectProps {
  src: string;
  alt: string;
  /** The selected area, or null for the whole page. */
  area: RecognitionArea | null;
  onAreaChange: (area: RecognitionArea | null) => void;
  /** Classes for the image, which sizes the frame around it. */
  imageClassName?: string;
}

/**
 * A page image the user drags a box over to pick the part of it to read.
 * Outside the box the page dims. A click without a drag clears the box.
 * There's no keyboard way to draw one: the box is optional, and reading the
 * whole page is the keyboard path.
 */
const PageAreaSelect = ({
  src,
  alt,
  area,
  onAreaChange,
  imageClassName,
}: PageAreaSelectProps) => {
  const frame = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<Drag | null>(null);

  const point = (e: React.PointerEvent) => {
    const rect = frame.current?.getBoundingClientRect();
    if (!rect || rect.width === 0 || rect.height === 0) return null;
    return {
      x: clamp((e.clientX - rect.left) / rect.width),
      y: clamp((e.clientY - rect.top) / rect.height),
    };
  };

  const shown = drag ? toArea(drag) : area;

  return (
    <div
      className="relative w-fit cursor-crosshair touch-none select-none overflow-hidden"
      data-testid="toc-area-select"
      onPointerCancel={() => setDrag(null)}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        const p = point(e);
        if (!p) return;
        e.preventDefault();
        e.currentTarget.setPointerCapture?.(e.pointerId);
        setDrag({ x0: p.x, y0: p.y, x1: p.x, y1: p.y });
      }}
      onPointerMove={(e) => {
        const p = drag && point(e);
        if (drag && p) setDrag({ ...drag, x1: p.x, y1: p.y });
      }}
      onPointerUp={() => {
        if (!drag) return;
        const next = toArea(drag);
        setDrag(null);
        onAreaChange(
          next.right - next.left < MIN_SIZE || next.bottom - next.top < MIN_SIZE
            ? null
            : next,
        );
      }}
      ref={frame}
    >
      <img
        alt={alt}
        className={cn("block", imageClassName)}
        draggable={false}
        src={src}
      />
      {shown && (
        <div
          aria-hidden="true"
          className="pointer-events-none absolute border-2 border-primary shadow-[0_0_0_9999px_rgb(0_0_0/0.45)]"
          data-testid="toc-area"
          style={{
            left: `${shown.left * 100}%`,
            top: `${shown.top * 100}%`,
            width: `${(shown.right - shown.left) * 100}%`,
            height: `${(shown.bottom - shown.top) * 100}%`,
          }}
        />
      )}
    </div>
  );
};

export default PageAreaSelect;
