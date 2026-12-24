import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { PluginMode } from "@/hooks/queries/plugins";

// Each option's description shows only in the open list. The trigger shows
// the label alone, or the description would set its width.
const MODE_OPTIONS: {
  /** Only metadata enrichers run in Identify, so only they mention it. */
  enricherDescription?: string;
  description?: string;
  label: string;
  value: PluginMode;
}[] = [
  {
    enricherDescription: "Also available for manual identification",
    label: "For every new file",
    value: "enabled",
  },
  {
    enricherDescription: "Scans skip it, including Scan for new metadata",
    label: "Only when manually identifying",
    value: "manual_only",
  },
  {
    description: "Plugin is inactive for this hook",
    label: "Never",
    value: "disabled",
  },
];

interface PluginModeSelectProps {
  ariaLabel: string;
  /** Metadata enrichers can also run only when manually identifying. */
  isMetadataEnricher: boolean;
  /** For a role that can view the order but not change it. */
  disabled?: boolean;
  onChange?: (mode: PluginMode) => void;
  value: PluginMode;
}

/** Chooses when a plugin's hook runs, in the global order and in a
 * library's own order, with the same names in both. */
export const PluginModeSelect = ({
  ariaLabel,
  isMetadataEnricher,
  disabled,
  onChange,
  value,
}: PluginModeSelectProps) => {
  // Only metadata enrichers run in Identify, so any other hook with a stored
  // manual-only mode never runs, and says so.
  const shown =
    value === "manual_only" && !isMetadataEnricher ? "disabled" : value;
  return (
    <Select
      disabled={disabled}
      onValueChange={(v) => onChange?.(v as PluginMode)}
      value={shown}
    >
      <SelectTrigger
        aria-label={ariaLabel}
        className="h-auto min-h-8 min-w-0 flex-1 justify-start gap-2 whitespace-normal text-left text-xs sm:h-8 sm:w-auto sm:flex-none sm:whitespace-nowrap [&>span]:line-clamp-none sm:[&>span]:line-clamp-1 [&>svg]:ml-auto"
      >
        <span className="shrink-0 text-muted-foreground">Runs:</span>
        <SelectValue>
          {MODE_OPTIONS.find((option) => option.value === shown)?.label}
        </SelectValue>
      </SelectTrigger>
      <SelectContent>
        {MODE_OPTIONS.filter(
          (option) => option.value !== "manual_only" || isMetadataEnricher,
        ).map((option) => {
          const description = isMetadataEnricher
            ? (option.enricherDescription ?? option.description)
            : option.description;
          return (
            <SelectItem key={option.value} value={option.value}>
              <div>
                <div>{option.label}</div>
                {description && (
                  <div className="text-xs text-muted-foreground">
                    {description}
                  </div>
                )}
              </div>
            </SelectItem>
          );
        })}
      </SelectContent>
    </Select>
  );
};
