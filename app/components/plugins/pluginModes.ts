import type { PluginMode } from "@/hooks/queries/plugins";

// Each option's description shows only in the open list. The trigger shows
// the label alone, or the description would set its width.
export const PLUGIN_MODE_OPTIONS: {
  description: string;
  label: string;
  value: PluginMode;
}[] = [
  {
    description: "Also available for manual identification",
    label: "For every new file",
    value: "enabled",
  },
  {
    description: "Scans skip it, including Scan for new metadata",
    label: "Only when manually identifying",
    value: "manual_only",
  },
  {
    description: "Plugin is inactive for this hook",
    label: "Never",
    value: "disabled",
  },
];

export const pluginModeLabel = (mode: PluginMode) =>
  PLUGIN_MODE_OPTIONS.find((option) => option.value === mode)?.label;
