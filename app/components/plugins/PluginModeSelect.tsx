import {
  PLUGIN_MODE_OPTIONS,
  pluginModeLabel,
} from "@/components/plugins/pluginModes";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { PluginMode } from "@/hooks/queries/plugins";

interface PluginModeSelectProps {
  ariaLabel: string;
  /** Only metadata enrichers can run only when manually identifying. */
  allowManualOnly: boolean;
  onChange: (mode: PluginMode) => void;
  value: PluginMode;
}

/** Chooses when a plugin's hook runs, in the global order and in a
 * library's own order, with the same names in both. */
export const PluginModeSelect = ({
  ariaLabel,
  allowManualOnly,
  onChange,
  value,
}: PluginModeSelectProps) => (
  <Select onValueChange={(v) => onChange(v as PluginMode)} value={value}>
    <SelectTrigger
      aria-label={ariaLabel}
      className="h-auto min-h-8 min-w-0 flex-1 justify-start gap-2 whitespace-normal text-left text-xs sm:h-8 sm:w-auto sm:flex-none sm:whitespace-nowrap [&>span]:line-clamp-none sm:[&>span]:line-clamp-1 [&>svg]:ml-auto"
    >
      <span className="shrink-0 text-muted-foreground">Runs:</span>
      <SelectValue>{pluginModeLabel(value)}</SelectValue>
    </SelectTrigger>
    <SelectContent>
      {PLUGIN_MODE_OPTIONS.filter(
        (option) => option.value !== "manual_only" || allowManualOnly,
      ).map((option) => (
        <SelectItem key={option.value} value={option.value}>
          <div>
            <div>{option.label}</div>
            <div className="text-xs text-muted-foreground">
              {option.description}
            </div>
          </div>
        </SelectItem>
      ))}
    </SelectContent>
  </Select>
);
