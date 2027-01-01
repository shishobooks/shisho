import { useState, type ReactNode } from "react";
import { Link } from "react-router-dom";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/libraries/utils";

const Pill = ({ to, children }: { to: string | null; children: ReactNode }) => {
  const badge = (
    // A long one, as an identifier, wraps inside its column.
    <Badge
      className={cn(
        "max-w-full whitespace-normal wrap-anywhere",
        to && "hover:bg-secondary/70",
      )}
      variant="secondary"
    >
      {children}
    </Badge>
  );
  return to ? <Link to={to}>{badge}</Link> : badge;
};

// How many pills a row shows before the rest collapse. Metadata sources like
// MangaUpdates can attach dozens of tags, which would push the description
// far down the page.
const COLLAPSED_PILLS = 12;
// How far past the limit a row may run before it collapses, so a button never
// hides just one or two pills.
const PILL_SLACK = 2;

export interface PillItem {
  key: number | string;
  to: string | null;
  name: string;
}

/** A row of pills that collapses behind a "+N more" button when long. */
const PillList = ({ items }: { items: PillItem[] }) => {
  const [expanded, setExpanded] = useState(false);
  const collapsible = items.length > COLLAPSED_PILLS + PILL_SLACK;
  const shown =
    collapsible && !expanded ? items.slice(0, COLLAPSED_PILLS) : items;
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      {shown.map((item) => (
        <Pill key={item.key} to={item.to}>
          {item.name}
        </Pill>
      ))}
      {collapsible && (
        <Button
          aria-expanded={expanded}
          className="text-xs"
          onClick={() => setExpanded(!expanded)}
          variant="link"
        >
          {expanded
            ? "Show less"
            : `+${(items.length - COLLAPSED_PILLS).toLocaleString()} more`}
        </Button>
      )}
    </span>
  );
};

export default PillList;
