import { type LucideIcon } from "lucide-react";

import { cn } from "@/libraries/utils";

export interface CapabilityRowProps {
  description: string;
  // One line, or several, naming what the capability covers.
  detail?: string | string[];
  // When true, render as a flat row (no border/rounded/padding) suitable for
  // use inside an outer bordered section card. When false (default), render
  // as a standalone card — used by the install dialog where rows stand alone.
  flat?: boolean;
  icon: LucideIcon;
  label: string;
  // Sentences about the capability for the admin, under the detail.
  note?: string[];
}

export const CapabilityRow = ({
  description,
  detail,
  flat,
  icon: Icon,
  label,
  note,
}: CapabilityRowProps) => (
  <div
    className={cn(
      "flex items-start gap-3",
      flat ? "py-3" : "rounded-md border border-border p-3",
    )}
  >
    <Icon className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
    <div className="min-w-0">
      <p className="text-sm font-medium">{label}</p>
      <p className="text-xs text-muted-foreground">{description}</p>
      {detail &&
        [detail].flat().map((line) => (
          <p
            className="mt-1 font-mono text-xs break-words text-muted-foreground/70"
            key={line}
          >
            {line}
          </p>
        ))}
      {note?.map((line) => (
        <p
          className="mt-1 text-xs break-words text-muted-foreground"
          key={line}
        >
          {line}
        </p>
      ))}
    </div>
  </div>
);
