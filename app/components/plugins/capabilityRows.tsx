import {
  ArrowRightLeft,
  FileSearch,
  FolderOpen,
  Globe,
  Search,
  Terminal,
  Video,
  type LucideIcon,
} from "lucide-react";

import type { PluginCapabilities } from "@/hooks/queries/plugins";

/** How an httpAccess domain reads to an admin: "*" allows any public site. */
export const domainLabel = (domain: string): string =>
  domain === "*" ? "any website" : domain;

export interface CapabilityDef {
  key: keyof PluginCapabilities;
  icon: LucideIcon;
  label: string;
  description: string;
  detail: (cap: PluginCapabilities) => string | undefined;
}

export const CAPABILITY_DEFS: CapabilityDef[] = [
  {
    key: "metadataEnricher",
    icon: Search,
    label: "Metadata Enrichment",
    description: "Searches external sources for book metadata",
    detail: (cap) =>
      cap.metadataEnricher?.fileTypes?.length
        ? cap.metadataEnricher.fileTypes.join(", ")
        : undefined,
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
  return defs.filter((def) => capabilities[def.key] != null);
}
