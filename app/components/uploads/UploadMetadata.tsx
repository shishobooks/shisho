// How an Upload's Books get their metadata once added: the user's choice
// of Identify or Automatic, and what came of it for each File.
import { AlertTriangle, Check, Clock, Loader2 } from "lucide-react";
import type { ReactNode } from "react";

import { pluginFailureReason } from "@/components/library/identify-utils";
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

const MODES: Record<UploadMetadataMode, string> = {
  identify: "Identify",
  automatic: "Automatic",
};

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
      className={cn("h-8 gap-2 text-left text-xs", className)}
    >
      {/* The name alone, without the line under it in the list. */}
      <SelectValue placeholder="Mixed">
        {value ? MODES[value] : undefined}
      </SelectValue>
    </SelectTrigger>
    <SelectContent>
      <SelectItem value="identify">
        <span>
          {MODES.identify}
          <span className="block text-xs text-muted-foreground">
            Review each match yourself
          </span>
        </span>
      </SelectItem>
      <SelectItem value="automatic">
        <span>
          {MODES.automatic}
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
    ) : match.state === "waiting" ? (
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
        <span className="text-xs text-destructive wrap-break-word">
          {pluginFailureReason(match.error)}
        </span>
      )}
      {/* What of a match that was applied couldn't be, such as its cover. */}
      {match.state === "accepted" && match.error && (
        <span className="text-xs text-amber-700 wrap-break-word dark:text-amber-400">
          {match.error}
        </span>
      )}
    </span>
  );
};

/**
 * A file's metadata in a row of a Book's files, under the Book's Metadata
 * column, or on a line of its own on a phone, so the file's name has the
 * row.
 */
export const MetadataCell = ({ children }: { children: ReactNode }) => (
  <span className="order-last flex min-w-0 basis-full pl-8 empty:hidden @min-[40rem]:order-none @min-[40rem]:w-40 @min-[40rem]:shrink-0 @min-[40rem]:basis-auto @min-[40rem]:pl-0 @min-[40rem]:empty:flex">
    {children}
  </span>
);

/** Where a row's menu would be, so the columns before it line up. */
export const MenuSpace = () => (
  <span aria-hidden="true" className="hidden w-8 shrink-0 @min-[40rem]:block" />
);

/** A row's menu, as wide as the Book rows' last column when aligned. */
export const MenuSlot = ({
  aligned,
  children,
}: {
  aligned: boolean;
  children: ReactNode;
}) =>
  aligned ? (
    <span className="flex w-8 shrink-0 justify-center">{children}</span>
  ) : (
    children
  );
