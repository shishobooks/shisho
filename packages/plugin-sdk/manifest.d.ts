/** Input converter capability declaration. */
export interface InputConverterCap {
  description?: string;
  /** File extensions this converter accepts (e.g., ["mobi"]). */
  sourceTypes: string[];
  /** MIME types this converter accepts. */
  mimeTypes?: string[];
  /**
   * Target file type to convert to (e.g., "epub"). Declare exactly one of
   * `targetType` and `targetTypes`.
   */
  targetType?: string;
  /**
   * File types the converter can produce (e.g., ["epub", "pdf"]). An output
   * with another extension is not imported. Declare exactly one of
   * `targetType` and `targetTypes`. Needs Shisho 0.13.0 or later.
   */
  targetTypes?: string[];
  /**
   * Whether the output holds everything the source does, so it can replace
   * it. Declaring it deletes nothing: it lets an admin turn on "Delete
   * originals after converting", and then Shisho deletes each source once
   * its output is imported. Needs Shisho 0.15.0 or later; older versions
   * ignore it.
   */
  replacesSource?: boolean;
}

/** File parser capability declaration. */
export interface FileParserCap {
  description?: string;
  /**
   * File extensions this parser handles (e.g., ["cbr"]). A parser is not used
   * for an extension Shisho parses itself, and that set can grow in any
   * release.
   */
  types: string[];
  /** MIME types this parser handles (e.g., ["application/vnd.comicbook-rar"]). */
  mimeTypes?: string[];
}

/** Valid metadata field names for enricher declarations. */
export type MetadataField =
  | "title"
  | "subtitle"
  | "authors"
  | "narrators"
  | "series"
  | "seriesNumber"
  | "genres"
  | "tags"
  | "description"
  | "publisher"
  | "url"
  | "releaseDate"
  | "cover"
  | "identifiers"
  | "language"
  | "abridged";

/** Metadata enricher capability declaration. */
export interface MetadataEnricherCap {
  description?: string;
  /**
   * File types this enricher applies to (e.g., ["epub", "cbz"]). Omit it to
   * run on every file type; an empty list runs on none. "epub" also covers
   * KePub files, whose file type is "kepub". MP3 audiobooks have the file
   * type "mp3", so an enricher limited to "m4b" adds "mp3" to run on them.
   */
  fileTypes?: string[];
  /**
   * Metadata fields this enricher may set.
   * Required for enrichers - if omitted, the enricher hook is disabled.
   */
  fields: MetadataField[];
}

/** Custom identifier type declaration. */
export interface IdentifierTypeCap {
  /** Unique identifier type ID (e.g., "goodreads"). */
  id: string;
  /** Display name (e.g., "Goodreads"). */
  name: string;
  /** URL template with {value} placeholder. */
  urlTemplate?: string;
  /** Regex pattern for validation. */
  pattern?: string;
}

/** HTTP access capability declaration. */
export interface HTTPAccessCap {
  description?: string;
  /**
   * Allowed domains for HTTP requests: exact hosts ("api.example.com"),
   * wildcards ("*.example.com"), or "*" for any host at a public address.
   * A host that only "*" matches can't reach the server's own network;
   * name such a host to reach it. "*" needs Shisho 0.13.0 or later.
   */
  domains: string[];
}

/** File access capability declaration. */
export interface FileAccessCap {
  /** Access level: "read" or "readwrite". */
  level: "read" | "readwrite";
  description?: string;
}

/** FFmpeg access capability declaration. */
export interface FFmpegAccessCap {
  description?: string;
}

/** Shell access capability declaration. */
export interface ShellAccessCap {
  description?: string;
  /** Allowed commands (e.g., ["convert", "magick", "identify"]). */
  commands: string[];
}

/** All plugin capabilities. */
export interface Capabilities {
  inputConverter?: InputConverterCap;
  fileParser?: FileParserCap;
  metadataEnricher?: MetadataEnricherCap;
  identifierTypes?: IdentifierTypeCap[];
  httpAccess?: HTTPAccessCap;
  fileAccess?: FileAccessCap;
  ffmpegAccess?: FFmpegAccessCap;
  shellAccess?: ShellAccessCap;
}

/** Option for select-type config fields. */
export interface SelectOption {
  value: string;
  label: string;
}

/** A single configuration field definition. */
export interface ConfigField {
  /** Field type. */
  type: "string" | "boolean" | "number" | "select" | "textarea";
  /** Display label. */
  label: string;
  /** Help text description. */
  description?: string;
  /** Whether this field is required. */
  required?: boolean;
  /** Whether this field contains sensitive data. */
  secret?: boolean;
  /** Default value. */
  default?: string | number | boolean;
  /** Minimum value (number fields). */
  min?: number;
  /** Maximum value (number fields). */
  max?: number;
  /** Options (select fields). */
  options?: SelectOption[];
}

/** Configuration schema mapping field keys to definitions. */
export interface ConfigSchema {
  [key: string]: ConfigField;
}

/** Complete plugin manifest (manifest.json). */
export interface PluginManifest {
  /** Must be 1. */
  manifestVersion: 1;
  /** Plugin identifier (e.g., "goodreads-metadata"). */
  id: string;
  /** Display name. */
  name: string;
  /** Semver version string. */
  version: string;
  /** Short one-liner overview (separate from longer description). */
  overview?: string;
  description?: string;
  homepage?: string;
  license?: string;
  /** Minimum Shisho version required. */
  minShishoVersion?: string;
  capabilities?: Capabilities;
  configSchema?: ConfigSchema;
}
