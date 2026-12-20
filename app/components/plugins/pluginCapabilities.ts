import type { PluginCapabilities } from "@/hooks/queries/plugins";

export const deriveCapabilityLabels = (
  caps: PluginCapabilities | null | undefined,
): string[] => {
  if (!caps) return [];
  const labels: string[] = [];
  if (caps.metadataEnricher) labels.push("Metadata enricher");
  if (caps.inputConverter) labels.push("Input converter");
  if (caps.fileParser) labels.push("File parser");
  return labels;
};

/** Whether a plugin's capabilities include a metadata enricher. */
export const isMetadataEnricher = (
  capabilities: PluginCapabilities | null | undefined,
): boolean => Boolean(capabilities?.metadataEnricher);

/**
 * Whether a plugin opens file types Shisho can't on its own: a converter or
 * a file parser.
 */
export const addsFileTypes = (
  capabilities: PluginCapabilities | null | undefined,
): boolean => Boolean(capabilities?.inputConverter || capabilities?.fileParser);
