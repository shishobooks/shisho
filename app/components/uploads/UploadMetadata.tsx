// How an Upload's Books get their metadata once added: the user's choice
// of Identify or Automatic, and what came of it for each File.
import { AlertTriangle, Check, Clock, Loader2 } from "lucide-react";

import TruncatedText from "@/components/library/TruncatedText";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { cn } from "@/libraries/utils";
import type { UploadMetadataMode, UploadMetadataResponse } from "@/types";

import { outcomeLabel } from "./uploadReview";

export const MetadataSelect = ({
  value,
  onChange,
  label,
  className,
  disabled,
}: {
  /** Undefined when the Books differ. */
  value: UploadMetadataMode | undefined;
  onChange: (value: UploadMetadataMode) => void;
  label: string;
  className?: string;
  disabled?: boolean;
}) => (
  <Select
    disabled={disabled}
    onValueChange={(v) => onChange(v as UploadMetadataMode)}
    value={value ?? ""}
  >
    <SelectTrigger
      aria-label={label}
      className={cn("h-8 gap-2 text-xs", className)}
    >
      <SelectValue placeholder="Mixed" />
    </SelectTrigger>
    <SelectContent>
      <SelectItem value="identify">
        <span>
          Identify
          <span className="block text-xs text-muted-foreground">
            Check each match yourself
          </span>
        </span>
      </SelectItem>
      <SelectItem value="automatic">
        <span>
          Automatic
          <span className="block text-xs text-muted-foreground">
            Use the best match, as a scan does
          </span>
        </span>
      </SelectItem>
    </SelectContent>
  </Select>
);

export const MetadataOutcome = ({
  match,
}: {
  match: UploadMetadataResponse;
}) => {
  const icon =
    match.state === "filling" ? (
      <Loader2 aria-hidden="true" className="size-3.5 animate-spin" />
    ) : match.state === "waiting" || match.state === "identify" ? (
      <Clock aria-hidden="true" className="size-3.5" />
    ) : match.state === "failed" || match.state === "no_match" ? (
      <AlertTriangle
        aria-hidden="true"
        className="size-3.5 text-amber-700 dark:text-amber-400"
      />
    ) : match.state === "skipped" ? null : (
      <Check
        aria-hidden="true"
        className="size-3.5 text-green-700 dark:text-green-400"
      />
    );
  const source =
    match.state === "filled" && match.plugin_name
      ? `From ${match.plugin_name}`
      : undefined;
  return (
    <span className="flex min-w-0 flex-col text-muted-foreground">
      <span className="flex min-w-0 items-center gap-1">
        {icon}
        <TruncatedText className="truncate">
          {outcomeLabel(match)}
        </TruncatedText>
      </span>
      {source && <span className="text-xs wrap-anywhere">{source}</span>}
      {match.state === "failed" && match.error && (
        <span className="text-xs text-destructive wrap-anywhere">
          {match.error}
        </span>
      )}
    </span>
  );
};
