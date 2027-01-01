import type { ReactElement } from "react";

import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";

interface ReaderTooltipProps {
  /** What the control is and does, in a few words. */
  label: string;
  /** The control. A popover's trigger goes inside, around the button. */
  children: ReactElement;
  side?: "top" | "bottom";
}

// Names a reader's icon button on hover or focus, so what it does isn't a
// guess. It waits a moment, so passing over the bar shows nothing.
export default function ReaderTooltip({
  label,
  children,
  side = "bottom",
}: ReaderTooltipProps) {
  return (
    <Tooltip delayDuration={400}>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent collisionPadding={16} side={side}>
        {label}
      </TooltipContent>
    </Tooltip>
  );
}
