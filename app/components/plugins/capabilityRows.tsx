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
import { fieldSettingRows } from "@/utils/pluginFieldGroups";

/** How an httpAccess domain reads to an admin: "*" allows any public site. */
export const domainLabel = (domain: string): string =>
  domain === "*" ? "any website" : domain;

/**
 * An enricher's declared fields as the labels an admin reviews, matching the
 * switches on its Metadata Fields settings.
 */
const fieldLabels = (fields: string[]): string[] =>
  fieldSettingRows(fields).map((row) => row.label);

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
  /**
   * The description in the plugin's own words, when it gives them, in place
   * of description.
   */
  ownDescription?: (cap: PluginCapabilities) => string | undefined;
  /** Lines naming what the capability covers, shown under the description. */
  detail: (cap: PluginCapabilities) => string | string[] | undefined;
  /** A sentence about the capability for the admin, under the detail. */
  note?: (cap: PluginCapabilities) => string | undefined;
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
      // A manifest that leaves fileTypes out (null from Go, missing from a
      // repository index) runs on every file type; an empty list on none.
      const fileTypes = enricher.fileTypes as string[] | null | undefined;
      lines.push(
        `File types: ${fileTypes == null ? "any" : fileTypes.length > 0 ? fileTypes.join(", ") : "none"}`,
      );
      return lines;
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
    // The converter's own description says what it does with each kind of
    // file, such as a .cbz that is really a RAR, and whether it keeps the
    // original.
    ownDescription: (cap) =>
      cap.inputConverter?.description?.trim() || undefined,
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
    note: (cap) =>
      cap.inputConverter?.replacesSource
        ? 'Its copies can replace the originals. Originals are kept unless you turn on "Delete originals after converting" on the plugin\'s page.'
        : undefined,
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

/** What a CapabilityRow shows for def on a plugin with capabilities. */
export const capabilityRowProps = (
  def: CapabilityDef,
  capabilities: PluginCapabilities | undefined,
): { description: string; detail?: string | string[]; note?: string } => ({
  description:
    (capabilities && def.ownDescription?.(capabilities)) || def.description,
  detail: capabilities ? def.detail(capabilities) : undefined,
  note: capabilities ? def.note?.(capabilities) : undefined,
});
