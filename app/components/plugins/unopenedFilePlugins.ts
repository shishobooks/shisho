import { pluginKey } from "@/components/setup/pluginRecommendations";
import type { AvailablePlugin } from "@/hooks/queries/plugins";
import type {
  DetectFileTypesResponse,
  PluginVersion,
  UnopenedFileCount,
} from "@/types";
import { isAudiobookFileType } from "@/utils/fileTypes";
import { formatCount, formatList } from "@/utils/format";

/** Files of one extension Shisho can't open. */
export interface FoundFiles {
  /** Lowercase, without its dot. */
  extension: string;
  count: number;
}

/** An official plugin that opens files Shisho found but can't open. */
export interface UnopenedFilePlugin {
  plugin: AvailablePlugin;
  /** The version this Shisho would install. */
  version: PluginVersion;
  /** The files it opens, most first. */
  found: FoundFiles[];
}

/**
 * An extension as the server reads one a converter declares: lowercase,
 * without a leading dot.
 */
const normalizeExtension = (extension: string) =>
  extension.trim().replace(/^\./, "").toLowerCase();

/** The types a converter in a version converts from, as the scanner reads them. */
const converterSources = (version: PluginVersion): string[] =>
  (version.capabilities?.inputConverter?.sourceTypes ?? []).map(
    normalizeExtension,
  );

/**
 * The types a version opens: its converter's sources, which the server
 * normalizes, and its parser's types, which it compares as spelled.
 */
const openedTypes = (version: PluginVersion): string[] => [
  ...converterSources(version),
  ...(version.capabilities?.fileParser?.types ?? []),
];

/** A MIME type without its parameters, lowercase. */
const baseMIMEType = (mimeType: string) =>
  mimeType.split(";")[0].trim().toLowerCase();

/**
 * Whether a version opens these files. A file whose contents aren't its
 * extension's type, such as a RAR named .cbz, needs a converter that takes
 * the extension and declares the type its contents are, as the scanner
 * offers it only to such a converter. The scanner also accepts a type's
 * aliases; this compares the type the scan stored, as converters declare
 * it, and so recommends nothing rather than a plugin that won't take them.
 */
const opens = (version: PluginVersion, files: UnopenedFileCount): boolean => {
  if (!files.mime_type) return openedTypes(version).includes(files.extension);
  const converter = version.capabilities?.inputConverter;
  const mimeType = baseMIMEType(files.mime_type);
  return (
    converterSources(version).includes(files.extension) &&
    (converter?.mimeTypes ?? []).some((m) => baseMIMEType(m) === mimeType)
  );
};

/** Setup's detection counts, by extension, as the list a Scan stores. */
export const unopenedFromDetection = (
  counts: Record<string, number> | undefined,
): UnopenedFileCount[] | undefined =>
  counts &&
  Object.entries(counts).map(([extension, file_count]) => ({
    extension,
    file_count,
  }));

/**
 * The official plugins that open the files Shisho can't, from counts by
 * extension (Setup's detection or a library's last Scan). A plugin counts
 * when the version this Shisho would install lists the extension among its
 * converter's source types or its parser's types, spelled as the scanner
 * compares them, or for a file whose contents aren't its type, when its
 * converter reads that type. Installed plugins are left out, and no plugin
 * is named here, so a later official plugin for another type is matched the
 * same way. Most files first, then by name.
 */
export const pluginsForUnopenedFiles = (
  unopened: UnopenedFileCount[] | undefined,
  available: AvailablePlugin[],
  installed: ReadonlySet<string>,
): UnopenedFilePlugin[] => {
  if (!unopened) return [];
  const matches: UnopenedFilePlugin[] = [];
  for (const plugin of available) {
    if (!plugin.is_official || installed.has(pluginKey(plugin))) continue;
    const version = plugin.versions.find((v) => v.compatible);
    if (!version) continue;
    const byExtension = new Map<string, number>();
    for (const files of unopened) {
      if (files.file_count > 0 && opens(version, files)) {
        byExtension.set(
          files.extension,
          (byExtension.get(files.extension) ?? 0) + files.file_count,
        );
      }
    }
    const found = [...byExtension]
      .map(([extension, count]) => ({ extension, count }))
      .sort((a, b) => b.count - a.count);
    if (found.length > 0) matches.push({ plugin, version, found });
  }
  const total = (m: UnopenedFilePlugin) =>
    m.found.reduce((sum, f) => sum + f.count, 0);
  return matches.sort(
    (a, b) => total(b) - total(a) || a.plugin.name.localeCompare(b.plugin.name),
  );
};

type Category = "ebooks" | "audiobooks" | "comics";

/** A comic book archive by its cb* extension, such as CBR or CB7. */
const isComicArchive = (fileType: string) => /^cb[a-z0-9]$/.test(fileType);

/**
 * The kind of book a plugin makes of an extension, as the server's
 * detection sorts the types installed plugins add (pluginCategories in
 * pkg/filesystem/detect.go): a parser's by its MIME types, since it reads
 * the file itself, otherwise a converter's by the first type it converts to.
 */
const categoryFor = (version: PluginVersion, extension: string): Category => {
  const parser = version.capabilities?.fileParser;
  if ((parser?.types ?? []).includes(extension)) {
    let category: Category = isComicArchive(extension) ? "comics" : "ebooks";
    for (const mimeType of parser?.mimeTypes ?? []) {
      const base = mimeType.split(";")[0].trim().toLowerCase();
      if (base.startsWith("audio/")) return "audiobooks";
      if (
        base.startsWith("application/vnd.comicbook") ||
        base.startsWith("application/x-cb")
      ) {
        category = "comics";
      }
    }
    return category;
  }
  const converter = version.capabilities?.inputConverter;
  const targets = converter?.targetTypes?.length
    ? converter.targetTypes
    : [converter?.targetType ?? ""];
  const target = normalizeExtension(targets[0]);
  if (isComicArchive(extension) || target === "cbz") return "comics";
  if (isAudiobookFileType(target)) return "audiobooks";
  return "ebooks";
};

/**
 * Detection with the files the recommended plugins open counted as the
 * books they become, such as a folder of CBRs as comics, so Setup describes
 * them and picks metadata plugins for them. Each extension counts once,
 * whichever plugins open it, sorted by a plugin that parses it when one
 * does, as the server sorts them.
 */
export const countOpenedByPlugins = (
  detected: DetectFileTypesResponse | undefined,
  matches: UnopenedFilePlugin[],
): DetectFileTypesResponse | undefined => {
  if (!detected) return detected;
  const byExtension = new Map<
    string,
    { count: number; version: PluginVersion }
  >();
  for (const { version, found } of matches) {
    const parses = version.capabilities?.fileParser?.types ?? [];
    for (const { extension, count } of found) {
      if (!byExtension.has(extension) || parses.includes(extension)) {
        byExtension.set(extension, { count, version });
      }
    }
  }
  const counted = { ...detected };
  for (const [extension, { count, version }] of byExtension) {
    counted[categoryFor(version, extension)] += count;
  }
  return counted;
};

/**
 * Names files by count and extension, such as "12 CBR files" or "12 CBR
 * files and 1 CB7 file".
 */
export const describeFoundFiles = (found: FoundFiles[]): string =>
  formatList(
    found.map(({ extension, count }) =>
      formatCount(count, `${extension.toUpperCase()} file`),
    ),
  );

/**
 * Every extension the plugins open, counted once, most first, for one line
 * about all of them.
 */
export const foundFilesOf = (matches: UnopenedFilePlugin[]): FoundFiles[] => {
  const byExtension = new Map<string, number>();
  for (const match of matches) {
    for (const { extension, count } of match.found) {
      byExtension.set(extension, count);
    }
  }
  return [...byExtension]
    .map(([extension, count]) => ({ extension, count }))
    .sort(
      (a, b) => b.count - a.count || a.extension.localeCompare(b.extension),
    );
};
