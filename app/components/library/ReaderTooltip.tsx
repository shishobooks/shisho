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
      <TooltipTrigger
        asChild
        // Focus handed back to the button, as a popover or dialog it opened
        // closes after a click, would open it at once and leave it over the
        // book. Only focus the keyboard moved names the button.
        onFocus={(e) => {
          if (!e.currentTarget.matches(":focus-visible")) e.preventDefault();
        }}
      >
        {children}
      </TooltipTrigger>
      <TooltipContent collisionPadding={16} side={side}>
        {label}
      </TooltipContent>
    </Tooltip>
  );
}
