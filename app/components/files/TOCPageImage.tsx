import { cn } from "@/libraries/utils";
import type { TOCPageLine } from "@/types";

/** How a recognized line shows: in a checked row, an unchecked one, or none. */
export type LineRow = "checked" | "unchecked" | "none";

export interface OutlinedLine {
  line: TOCPageLine;
  /** The line's index in the page's reading. */
  index: number;
  row: LineRow;
}

export interface TOCPageImageProps {
  src: string;
  alt: string;
  lines: OutlinedLine[];
  className?: string;
  imageClassName?: string;
}

/** A table of contents page with the lines text recognition read outlined. */
const TOCPageImage = ({
  src,
  alt,
  lines,
  className,
  imageClassName,
}: TOCPageImageProps) => (
  <div className={cn("relative", className)}>
    <img alt={alt} className={cn("block", imageClassName)} src={src} />
    {lines.map(({ line, index, row }) => (
      <span
        aria-hidden="true"
        className={cn(
          "pointer-events-none absolute rounded-sm border-2",
          row === "checked" && "border-primary/80 bg-primary/10",
          row === "unchecked" && "border-dashed border-muted-foreground/70",
          row === "none" && "border-dotted border-muted-foreground/50",
        )}
        data-row={row}
        data-testid="toc-line-outline"
        data-text={line.text}
        key={index}
        style={{
          // Two pixels past the line on every side, so the 2px outline
          // doesn't sit on the text.
          left: `calc(${line.box.left * 100}% - 2px)`,
          top: `calc(${line.box.top * 100}% - 2px)`,
          width: `calc(${(line.box.right - line.box.left) * 100}% + 4px)`,
          height: `calc(${(line.box.bottom - line.box.top) * 100}% + 4px)`,
        }}
      />
    ))}
  </div>
);

export default TOCPageImage;
