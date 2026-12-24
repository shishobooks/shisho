import { ParsedMetadata } from "./metadata";

/** Context passed to inputConverter.convert(). */
export interface InputConverterContext {
  /** Path to the input file. */
  sourcePath: string;
  /** Directory where the converted output should be written. */
  targetDir: string;
  /**
   * When the call will be stopped, in milliseconds since the epoch, the
   * same clock as Date.now(). Undefined before Shisho 0.13.0.
   */
  deadline?: number;
}

/** Result returned from inputConverter.convert(). */
export interface ConvertResult {
  /** Whether conversion succeeded. */
  success: boolean;
  /** Path to the converted output file. Needed when success is true. */
  targetPath?: string;
  /**
   * Why the converter declined, for the user, such as a setting it needs.
   * Kept with the decline; at most 1000 characters.
   */
  reason?: string;
  /**
   * The file needs no converting, such as a .cbz that is already a ZIP.
   * Shisho remembers it as it remembers a decline, asking again when the
   * file, the plugin's code, or its settings change, but doesn't list the
   * file as skipped. success, targetPath, and reason are then ignored.
   * Shisho versions without it take it as a decline.
   */
  nothingToDo?: boolean;
}

/** Context passed to fileParser.parse(). */
export interface FileParserContext {
  /** Path to the file being parsed. */
  filePath: string;
  /** File extension (e.g., "pdf", "epub"). */
  fileType: string;
}

/** Context passed to metadataEnricher.search(). */
export interface SearchContext {
  /** Search query — title or free-text. Always present. */
  query: string;
  /** Author name to narrow results. Optional. */
  author?: string;
  /** Structured identifiers for direct lookup (ISBN, ASIN, etc.). Optional. */
  identifiers?: Array<{ type: string; value: string }>;
  /** Read-only file metadata for matching hints. Not user-editable. */
  file?: {
    /**
     * File type (e.g., "epub", "cbz", "m4b", "mp3", "pdf"): the extension,
     * except "kepub" for a .kepub.epub, "mobi" for .azw and .prc files, and
     * "m4b" for .m4a files.
     */
    fileType?: string;
    /**
     * Absolute path to the enrichment target file. The runtime grants the
     * enricher scoped **read-only** access to exactly this one file, so
     * `shisho.fs.readFile(context.file.filePath)` works without the plugin
     * declaring the broader `fileAccess` capability. Writes to this path
     * are NOT granted — a plugin that needs to modify the file must declare
     * `fileAccess: { level: "readwrite" }` in its manifest. Sibling files
     * (sidecars, covers) are also not included; the scope is the target
     * file only. Omitted when there is no target file (e.g. a pre-scan
     * enrichment with no file yet). For an audiobook made of several audio
     * files, this is the first one; `trackPaths` lists them all.
     */
    filePath?: string;
    /**
     * Absolute paths of an audiobook's audio files (M4B or MP3), in play
     * order. An audiobook can be one file or several, such as one MP3 per
     * chapter; the first entry is always `filePath`. The enricher may read
     * each of them, read-only, like `filePath`. Present only for audiobook
     * files. Undefined before Shisho 0.15.0.
     */
    trackPaths?: string[];
    /** Audiobook duration in seconds, across all of its `trackPaths`. */
    duration?: number;
    /** Number of pages (CBZ/PDF). */
    pageCount?: number;
    /** File size in bytes. */
    filesizeBytes?: number;
  };
}

/** Result returned from metadataEnricher.search(). */
export interface SearchResponse {
  results: ParsedMetadata[];
}

/** Input converter hook. */
export interface InputConverterHook {
  convert(context: InputConverterContext): ConvertResult;
}

/** File parser hook. */
export interface FileParserHook {
  parse(context: FileParserContext): ParsedMetadata;
}

/** Metadata enricher hook. */
export interface MetadataEnricherHook {
  /**
   * Search for candidate results from external sources. A scan fills a file
   * from one result across all enrichers, the highest `confidence` that
   * passes its threshold, so each result should be complete.
   */
  search(context: SearchContext): SearchResponse;
}

/** The global plugin object created by main.js. */
export interface ShishoPlugin {
  inputConverter?: InputConverterHook;
  fileParser?: FileParserHook;
  metadataEnricher?: MetadataEnricherHook;

  /**
   * Optional lifecycle hook called before the plugin is uninstalled.
   * Use this to clean up resources (revoke tokens, delete caches, close connections).
   * Errors in this hook do not prevent uninstall.
   */
  onUninstalling?: () => void;
}
