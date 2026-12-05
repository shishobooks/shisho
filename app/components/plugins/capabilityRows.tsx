import {
  ArrowRightLeft,
  FileSearch,
  FolderOpen,
  Globe,
  IdCard,
  Search,
  Terminal,
  Video,
  type LucideIcon,
} from "lucide-react";

import type { PluginCapabilities } from "@/hooks/queries/plugins";
import { formatMetadataFieldLabel } from "@/utils/format";

/** How an httpAccess domain reads to an admin: "*" allows any public site. */
export const domainLabel = (domain: string): string =>
  domain === "*" ? "any website" : domain;

// The server treats series and seriesNumber as one group: declaring either
// lets an enricher set the series name and its numbering.
const SERIES_FIELDS = new Set(["series", "seriesNumber"]);

/** An enricher's declared fields as the labels an admin reviews. */
const fieldLabels = (fields: string[]): string[] => [
  ...new Set(
    fields.map((field) =>
      SERIES_FIELDS.has(field)
        ? "Series and Number"
        : formatMetadataFieldLabel(field),
    ),
  ),
];

/**
 * The identifier types a plugin adds, by name. The manifest requires only an
 * id, and the repository index is publisher-supplied, so a type without a
 * name shows its id and one with neither is left out.
 */
const identifierTypeNames = (cap: PluginCapabilities): string[] =>
  (cap.identifierTypes ?? [])
    .map((t) => t.name?.trim() || t.id?.trim())
    .filter(Boolean);

export interface CapabilityDef {
  key: keyof PluginCapabilities;
  icon: LucideIcon;
  label: string;
  description: string;
  /** Lines naming what the capability covers, shown under the description. */
  detail: (cap: PluginCapabilities) => string | string[] | undefined;
  /** Whether the plugin has this capability. Defaults to its key being set. */
  present?: (cap: PluginCapabilities) => boolean;
}

export const CAPABILITY_DEFS: CapabilityDef[] = [
  {
    key: "metadataEnricher",
    icon: Search,
    label: "Metadata Enrichment",
    description: "Searches external sources for book metadata",
    detail: (cap) => {
      const enricher = cap.metadataEnricher;
      if (!enricher) return undefined;
      const lines: string[] = [];
      if (enricher.fields?.length) {
        lines.push(`Fields: ${fieldLabels(enricher.fields).join(", ")}`);
      }
      if (enricher.fileTypes?.length) {
        lines.push(`File types: ${enricher.fileTypes.join(", ")}`);
      }
      return lines.length > 0 ? lines : undefined;
    },
  },
  {
    key: "identifierTypes",
    icon: IdCard,
    label: "Identifier Types",
    description: "Adds identifier types that books can carry",
    detail: (cap) => identifierTypeNames(cap).join(", "),
    present: (cap) => identifierTypeNames(cap).length > 0,
  },
  {
    key: "inputConverter",
    icon: ArrowRightLeft,
    label: "Format Conversion",
    description: "Converts files between formats",
    detail: (cap) => {
      const converter = cap.inputConverter;
      const targets = converter?.targetTypes?.length
        ? converter.targetTypes
        : converter?.targetType
          ? [converter.targetType]
          : [];
      return converter?.sourceTypes?.length && targets.length
        ? `${converter.sourceTypes.join(", ")} \u2192 ${targets.join(", ")}`
        : undefined;
    },
  },
  {
    key: "fileParser",
    icon: FileSearch,
    label: "File Parsing",
    description: "Extracts metadata from files",
    detail: (cap) =>
      cap.fileParser?.types?.length
        ? cap.fileParser.types.join(", ")
        : undefined,
  },
  {
    key: "httpAccess",
    icon: Globe,
    label: "Network Access",
    description: "May make network requests to external services",
    detail: (cap) =>
      cap.httpAccess?.domains?.length
        ? cap.httpAccess.domains.map(domainLabel).join(", ")
        : undefined,
  },
  {
    key: "fileAccess",
    icon: FolderOpen,
    label: "File System Access",
    description: "Can access files beyond its sandboxed plugin directory",
    detail: (cap) => {
      if (cap.fileAccess?.level === "readwrite") return "read/write";
      if (cap.fileAccess?.level === "read") return "read-only";
      return undefined;
    },
  },
  {
    key: "ffmpegAccess",
    icon: Video,
    label: "FFmpeg Execution",
    description: "May invoke FFmpeg for media processing",
    detail: () => undefined,
  },
  {
    key: "shellAccess",
    icon: Terminal,
    label: "Shell Command Execution",
    description: "May execute shell commands on your system",
    detail: (cap) =>
      cap.shellAccess?.commands?.length
        ? cap.shellAccess.commands.join(", ")
        : undefined,
  },
];

export function filterDefsByCapabilities(
  defs: CapabilityDef[],
  capabilities: PluginCapabilities | undefined,
): CapabilityDef[] {
  if (!capabilities) return [];
  return defs.filter((def) =>
    def.present ? def.present(capabilities) : capabilities[def.key] != null,
  );
}
