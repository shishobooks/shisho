/** Logging methods. */
export interface ShishoLog {
  debug(msg: string): void;
  info(msg: string): void;
  warn(msg: string): void;
  error(msg: string): void;
}

/** Plugin configuration access. */
export interface ShishoConfig {
  /** Get a single config value by key. Returns undefined if not set. */
  get(key: string): string | undefined;
  /** Get all config values as a key-value map. */
  getAll(): Record<string, string>;
}

/** Options for shisho.http.fetch(). */
export interface FetchOptions {
  /** HTTP method (default: "GET"). */
  method?: string;
  /** Request headers. */
  headers?: Record<string, string>;
  /** Request body string. */
  body?: string;
}

/** Response from shisho.http.fetch(). */
export interface FetchResponse {
  /** Whether the status code is 2xx. */
  ok: boolean;
  /** HTTP status code. */
  status: number;
  /** HTTP status text. */
  statusText: string;
  /** Response headers (lowercase keys). */
  headers: Record<string, string>;
  /** Get response body as string. */
  text(): string;
  /** Get response body as ArrayBuffer. */
  arrayBuffer(): ArrayBuffer;
  /** Parse response body as JSON. */
  json(): unknown;
}

/**
 * HTTP client with domain whitelisting.
 *
 * Domain patterns in manifest httpAccess.domains:
 * - Exact match: "example.com" only allows "example.com"
 * - Wildcard: "*.example.com" allows "example.com", "api.example.com", "a.b.example.com"
 * - "*": any host on any port, reached only at a public address
 *   (Shisho 0.13.0 or later)
 */
export interface ShishoHTTP {
  /**
   * Fetch a URL. Domain must be declared in manifest httpAccess.domains.
   * Supports wildcard patterns like "*.example.com" for subdomains.
   */
  fetch(url: string, options?: FetchOptions): FetchResponse;
}

/** Parsed URL components from shisho.url.parse(). */
export interface ParsedURL {
  /** The original URL string. */
  href: string;
  /** URL scheme without ":" (e.g., "https"). */
  protocol: string;
  /** Host including port if present (e.g., "example.com:8080"). */
  host: string;
  /** Hostname without port (e.g., "example.com"). */
  hostname: string;
  /** Port number as string, or empty if not specified. */
  port: string;
  /** Path component (e.g., "/path/to/resource"). */
  pathname: string;
  /** Query string with leading "?" or empty string. */
  search: string;
  /** Fragment with leading "#" or empty string. */
  hash: string;
  /** Username from URL, or empty string. */
  username: string;
  /** Password from URL, or empty string. */
  password: string;
  /** Parsed query parameters. Single values are strings, repeated keys are arrays. */
  query: Record<string, string | string[]>;
}

/**
 * URL utilities that aren't available in Goja's ES5.1 runtime.
 * Provides functionality similar to browser URLSearchParams and URL APIs.
 */
export interface ShishoURL {
  /**
   * Encode a string for use in URL query parameters.
   * Similar to JavaScript's encodeURIComponent().
   */
  encodeURIComponent(str: string): string;

  /**
   * Decode a URL-encoded string.
   * Similar to JavaScript's decodeURIComponent().
   */
  decodeURIComponent(str: string): string;

  /**
   * Convert an object to a URL query string.
   * Keys are sorted alphabetically for deterministic output.
   * Array values create multiple key=value pairs.
   * Null/undefined values are skipped.
   *
   * @example
   * shisho.url.searchParams({ q: "test", page: 1 }) // "page=1&q=test"
   * shisho.url.searchParams({ tags: ["a", "b"] })   // "tags=a&tags=b"
   */
  searchParams(params: Record<string, unknown>): string;

  /**
   * Parse a URL string into its components.
   *
   * @example
   * const url = shisho.url.parse("https://api.example.com/search?q=test");
   * url.hostname // "api.example.com"
   * url.pathname // "/search"
   * url.query.q  // "test"
   */
  parse(url: string): ParsedURL;
}

/** Filesystem operations (sandboxed). */
export interface ShishoFS {
  /** Read file contents as ArrayBuffer. */
  readFile(path: string): ArrayBuffer;
  /** Read file contents as UTF-8 string. */
  readTextFile(path: string): string;
  /**
   * Write ArrayBuffer data to a file.
   *
   * A new file is created with mode 0600 inside the plugin's own directory,
   * `shisho.dataDir`, or `tempDir()`, and 0644 at any other permitted path
   * (hook-provided paths and paths allowed by `fileAccess: "readwrite"`).
   * The umask still applies. Overwriting an existing file keeps its mode.
   */
  writeFile(path: string, data: ArrayBuffer): void;
  /**
   * Write string content to a file as UTF-8.
   *
   * New files get the same mode as `writeFile`: 0600 inside the plugin's own
   * directory, `shisho.dataDir`, or `tempDir()`, and 0644 at any other
   * permitted path. The umask still applies. Overwriting an existing file
   * keeps its mode.
   */
  writeTextFile(path: string, content: string): void;
  /** Check if a path exists. */
  exists(path: string): boolean;
  /**
   * The MIME type Shisho's scans detect for a file, from the start of its
   * contents rather than its extension, such as "application/zip" or
   * "application/vnd.rar". Throws for a path that isn't a file.
   */
  detectMimeType(path: string): string;
  /** Create a directory (and parents). */
  mkdir(path: string): void;
  /** List directory entries (file/dir names). */
  listDir(path: string): string[];
  /** Get a temporary directory path (auto-cleaned after hook returns). */
  tempDir(): string;
}

/** One entry of an archive, as `shisho.archive.listEntries` returns it. */
export interface ArchiveEntry {
  /** The entry's path, with "/" between folders and none at the end. */
  path: string;
  /** Its size once extracted, in bytes, as the archive says. */
  size: number;
  /** Whether it is a folder. */
  isDirectory: boolean;
}

/**
 * The `code` of an error the archive functions throw, so a plugin can tell
 * the admin what to do:
 *
 * - `unsupported_format`: not a ZIP or RAR archive, or one made with a
 *   compression method or RAR version Shisho can't read
 * - `password_protected`: the archive, or an entry, needs a password
 * - `multi_part`: one part of an archive split into several
 * - `damaged`: the archive can't be read, such as one cut short
 * - `too_large`: an entry, the whole archive, the number of entries, or the
 *   memory a RAR needs to decode is past Shisho's limit
 * - `unsafe_entry`: an entry is a link, its path leaves the destination, it
 *   would overwrite a file already there (such as another entry of the same
 *   name), or its name can't be written
 * - `entry_not_found`: `readEntry` found no entry with that path
 *
 * Other errors, such as a destination that can't be written, have no code.
 */
export type ArchiveErrorCode =
  | "unsupported_format"
  | "password_protected"
  | "multi_part"
  | "damaged"
  | "too_large"
  | "unsafe_entry"
  | "entry_not_found";

/**
 * Archive operations. `extract`, `listEntries`, and `readEntry` read ZIP and
 * RAR (made by RAR 2.0 or later) archives, working out the format from the file's
 * contents, never its extension. Errors they throw carry an
 * {@link ArchiveErrorCode} as `code`. They stop when the hook does, however
 * long the archive takes to decode.
 */
export interface ShishoArchive {
  /**
   * Extract every entry of a ZIP or RAR archive into a directory, creating
   * it if needed. A link entry, one whose path leaves the directory, or one
   * whose file is already there fails the whole extract, so extract into a
   * new directory.
   */
  extract(archivePath: string, destDir: string): void;
  /** List the entries of a ZIP or RAR archive. */
  listEntries(archivePath: string): ArchiveEntry[];
  /**
   * Read one entry of a ZIP or RAR archive as ArrayBuffer, by the path
   * `listEntries` gives it.
   */
  readEntry(archivePath: string, entryPath: string): ArrayBuffer;
  /** Create a ZIP archive from a directory's contents. */
  createZip(srcDir: string, destPath: string): void;
  /**
   * Extract all entries from a ZIP archive to a directory.
   * @deprecated Use {@link ShishoArchive.extract}, which reads RAR too.
   */
  extractZip(archivePath: string, destDir: string): void;
  /**
   * Read a specific entry from a ZIP archive as ArrayBuffer.
   * @deprecated Use {@link ShishoArchive.readEntry}, which reads RAR too.
   */
  readZipEntry(archivePath: string, entryPath: string): ArrayBuffer;
  /**
   * List all entry paths in a ZIP archive.
   * @deprecated Use {@link ShishoArchive.listEntries}, which reads RAR too.
   */
  listZipEntries(archivePath: string): string[];
}

/** A parsed XML element. */
export interface XMLElement {
  /** Element tag name (local part). */
  tag: string;
  /** Element namespace URI. */
  namespace: string;
  /** Direct text content. */
  text: string;
  /** Element attributes. */
  attributes: Record<string, string>;
  /** Child elements. */
  children: XMLElement[];
}

/** XML parsing and querying. */
export interface ShishoXML {
  /** Parse an XML string into an element tree. */
  parse(content: string): XMLElement;
  /** Find the first element matching a selector. Supports "prefix|tag" namespace syntax. */
  querySelector(
    doc: XMLElement,
    selector: string,
    namespaces?: Record<string, string>,
  ): XMLElement | null;
  /** Find all elements matching a selector. Supports "prefix|tag" namespace syntax. */
  querySelectorAll(
    doc: XMLElement,
    selector: string,
    namespaces?: Record<string, string>,
  ): XMLElement[];
}

/** A parsed HTML element returned by shisho.html queries. */
export interface HtmlElement {
  /** Element tag name (e.g., "div", "meta", "script"). */
  tag: string;
  /** Element attributes as key-value pairs. */
  attributes: Record<string, string>;
  /** Recursive inner text content (all text nodes concatenated). */
  text: string;
  /** Raw inner HTML string. Useful for script tags (JSON-LD) or rich content. */
  innerHTML: string;
  /** Direct child elements. */
  children: HtmlElement[];
}

/** HTML parsing with CSS selector support. Uses a two-step parse-then-query pattern. */
export interface ShishoHTML {
  /**
   * Parse an HTML string into an element tree.
   * Returns the root element with stored node references for efficient querying.
   *
   * @example
   * var doc = shisho.html.parse(htmlString);
   * var title = shisho.html.querySelector(doc, "title");
   */
  parse(html: string): HtmlElement;

  /**
   * Find the first element matching a CSS selector.
   * Supports full CSS selector syntax (attribute selectors, combinators, pseudo-classes).
   * The doc argument must be a parsed element from shisho.html.parse() or a previous query result.
   *
   * @example
   * var doc = shisho.html.parse(html);
   * var meta = shisho.html.querySelector(doc, 'meta[name="description"]');
   * var description = meta ? meta.attributes.content : "";
   */
  querySelector(doc: HtmlElement, selector: string): HtmlElement | null;

  /**
   * Find all elements matching a CSS selector.
   * The doc argument must be a parsed element from shisho.html.parse() or a previous query result.
   *
   * @example
   * var doc = shisho.html.parse(html);
   * var scripts = shisho.html.querySelectorAll(doc, 'script[type="application/ld+json"]');
   * var jsonLd = JSON.parse(scripts[0].text);
   */
  querySelectorAll(doc: HtmlElement, selector: string): HtmlElement[];
}

/**
 * YAML parsing and serialization. No capability required.
 *
 * Backed by Go's gopkg.in/yaml.v3, which does not instantiate arbitrary
 * objects from custom tags (unlike PyYAML's full loader or Ruby's Psych),
 * so parsing untrusted YAML cannot execute code. Oversized inputs are still
 * bounded by the plugin hook timeout.
 */
export interface ShishoYAML {
  /**
   * Parse a YAML string into a plain JS value (object, array, string, number, boolean, or null).
   * Throws on invalid YAML.
   *
   * @example
   * var config = shisho.yaml.parse("title: My Book\nauthor: Alice");
   * config.title // "My Book"
   */
  parse(content: string): unknown;

  /**
   * Serialize a JS value to a YAML string.
   *
   * @example
   * shisho.yaml.stringify({ title: "My Book", pages: 100 });
   * // "title: My Book\npages: 100\n"
   */
  stringify(value: unknown): string;
}

/** Result from shisho.ffmpeg.transcode(). */
export interface TranscodeResult {
  /** Process exit code (0 = success). */
  exitCode: number;
  /** Standard output. */
  stdout: string;
  /** Standard error. */
  stderr: string;
}

/** Result from shisho.ffmpeg.probe(). */
export interface ProbeResult {
  format: ProbeFormat;
  streams: ProbeStream[];
  chapters: ProbeChapter[];
  /** Standard error output (for debugging). */
  stderr: string;
  /** JSON parse error message if ffprobe output could not be parsed. Empty string if parsing succeeded. */
  parseError: string;
}

/** Format information from ffprobe. */
export interface ProbeFormat {
  filename: string;
  nb_streams: number;
  nb_programs: number;
  format_name: string;
  format_long_name: string;
  start_time: string;
  duration: string;
  size: string;
  bit_rate: string;
  probe_score: number;
  tags?: Record<string, string>;
}

/** Stream information from ffprobe. */
export interface ProbeStream {
  index: number;
  codec_name?: string;
  codec_long_name?: string;
  codec_type: "video" | "audio" | "subtitle" | "data" | "attachment";
  codec_tag_string?: string;
  codec_tag?: string;

  // Video-specific
  width?: number;
  height?: number;
  coded_width?: number;
  coded_height?: number;
  closed_captions?: number;
  has_b_frames?: number;
  sample_aspect_ratio?: string;
  display_aspect_ratio?: string;
  pix_fmt?: string;
  level?: number;
  color_range?: string;
  color_space?: string;
  color_transfer?: string;
  color_primaries?: string;
  chroma_location?: string;
  field_order?: string;
  refs?: number;

  // Audio-specific
  sample_fmt?: string;
  sample_rate?: string;
  channels?: number;
  channel_layout?: string;
  bits_per_sample?: number;

  // Common (optional since not all stream types have these)
  r_frame_rate?: string;
  avg_frame_rate?: string;
  time_base?: string;
  start_pts?: number;
  start_time?: string;
  duration_ts?: number;
  duration?: string;
  bit_rate?: string;
  bits_per_raw_sample?: string;
  nb_frames?: string;
  disposition?: ProbeDisposition;
  tags?: Record<string, string>;
}

/** Stream disposition flags from ffprobe. */
export interface ProbeDisposition {
  default: number;
  dub: number;
  original: number;
  comment: number;
  lyrics: number;
  karaoke: number;
  forced: number;
  hearing_impaired: number;
  visual_impaired: number;
  clean_effects: number;
  attached_pic: number;
  timed_thumbnails: number;
}

/** Chapter information from ffprobe. */
export interface ProbeChapter {
  id: number;
  time_base: string;
  start: number;
  start_time: string;
  end: number;
  end_time: string;
  tags?: Record<string, string>;
}

/** Result from shisho.ffmpeg.version(). */
export interface VersionResult {
  /** FFmpeg version string (e.g., "7.0"). */
  version: string;
  /** Build configuration flags (e.g., ["--enable-libx264", "--enable-gpl"]). */
  configuration: string[];
  /** Library versions (e.g., { libavcodec: "60.31.102", ... }). */
  libraries: Record<string, string>;
}

/** FFmpeg subprocess execution. */
export interface ShishoFFmpeg {
  /** Transcode files with FFmpeg. Requires ffmpegAccess capability. */
  transcode(args: string[]): TranscodeResult;
  /** Probe file metadata with ffprobe. Returns parsed JSON. Requires ffmpegAccess capability. */
  probe(args: string[]): ProbeResult;
  /** Get FFmpeg version and configuration. Requires ffmpegAccess capability. */
  version(): VersionResult;
}

/** Result from shisho.shell.exec(). */
export interface ExecResult {
  /** Process exit code (0 = success). */
  exitCode: number;
  /** Standard output. */
  stdout: string;
  /** Standard error. */
  stderr: string;
}

/** Shell command execution (with allowlist). */
export interface ShishoShell {
  /**
   * Execute an allowed command with arguments.
   * Command must be declared in manifest shellAccess.commands.
   * Uses exec directly (no shell) to prevent injection.
   */
  exec(command: string, args: string[]): ExecResult;
}

/** Hash algorithms accepted by shisho.crypto.hash(). */
export type HashAlgorithm = "md5" | "sha1" | "sha256" | "sha512" | "crc32";

/** Hash algorithms accepted by HMAC and RSA. */
export type DigestAlgorithm = "md5" | "sha1" | "sha256" | "sha512";

/** AES block cipher modes. */
export type AESMode = "cbc" | "ecb" | "gcm";

/** Options for shisho.crypto.aes.encrypt() and decrypt(). */
export interface AESOptions {
  /**
   * PKCS#7 padding for CBC and ECB (default: true). With padding off, the
   * data must be a multiple of 16 bytes. Ignored for GCM.
   */
  padding?: boolean;
  /** Additional authenticated data for GCM. Ignored for CBC and ECB. */
  additionalData?: ArrayBuffer;
}

/**
 * AES in CBC, ECB, or GCM mode. Keys are 16, 24, or 32 bytes (AES-128, 192,
 * or 256). CBC takes a 16-byte IV, GCM takes a nonce of 1 to 128 bytes (12
 * bytes is standard), and ECB takes `null`. GCM output is the ciphertext
 * followed by the 16-byte tag, and decryption expects the same layout.
 */
export interface ShishoCryptoAES {
  encrypt(
    mode: AESMode,
    key: ArrayBuffer,
    iv: ArrayBuffer | null,
    data: ArrayBuffer,
    options?: AESOptions,
  ): ArrayBuffer;
  /** Throws on bad padding or, for GCM, a tag that doesn't match. */
  decrypt(
    mode: AESMode,
    key: ArrayBuffer,
    iv: ArrayBuffer | null,
    data: ArrayBuffer,
    options?: AESOptions,
  ): ArrayBuffer;
}

/** RC4 stream cipher, for legacy formats that still use it. Keys are 1 to 256 bytes. */
export interface ShishoCryptoRC4 {
  encrypt(key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer;
  decrypt(key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer;
}

/**
 * PC1 (Pukall) stream cipher, for legacy formats that still use it. Keys are
 * 16 bytes. The keystream depends on the plaintext, so encrypt and decrypt
 * differ.
 */
export interface ShishoCryptoPC1 {
  encrypt(key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer;
  decrypt(key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer;
}

/** An RSA key pair from shisho.crypto.rsa.generateKey(). */
export interface RSAKeyPair {
  /** Private key as PKCS#8 DER. */
  privateKey: ArrayBuffer;
  /** Public key as SubjectPublicKeyInfo (SPKI) DER. */
  publicKey: ArrayBuffer;
}

/** Options for RSA OAEP encryption and decryption. */
export interface RSAEncryptOptions {
  /** OAEP hash (default: "sha256"). Ignored for PKCS#1 v1.5. */
  hash?: DigestAlgorithm;
  /**
   * OAEP MGF1 hash (default: the same as `hash`). Java's
   * `OAEPWithSHA-256AndMGF1Padding` uses "sha1" here. Ignored for PKCS#1 v1.5.
   */
  mgfHash?: DigestAlgorithm;
  /** OAEP label. Ignored for PKCS#1 v1.5. */
  label?: ArrayBuffer;
}

/**
 * RSA. Keys are DER: private keys in PKCS#1 or PKCS#8, public keys in SPKI or
 * PKCS#1. A private key also works where a public key is expected. Keys
 * shorter than 1024 bits are refused.
 */
export interface ShishoCryptoRSA {
  /** Generate a key pair of 1024 to 4096 bits. */
  generateKey(bits: number): RSAKeyPair;
  encrypt(
    padding: "pkcs1v15" | "oaep",
    publicKey: ArrayBuffer,
    data: ArrayBuffer,
    options?: RSAEncryptOptions,
  ): ArrayBuffer;
  decrypt(
    padding: "pkcs1v15" | "oaep",
    privateKey: ArrayBuffer,
    data: ArrayBuffer,
    options?: RSAEncryptOptions,
  ): ArrayBuffer;
  /**
   * Sign data, hashing it with `hash` first. PSS signatures use a salt as
   * long as the hash.
   */
  sign(
    padding: "pkcs1v15" | "pss",
    hash: DigestAlgorithm,
    privateKey: ArrayBuffer,
    data: ArrayBuffer,
  ): ArrayBuffer;
  /**
   * Check a signature over data. Returns false when it doesn't match, and
   * throws only for a malformed key or an unknown algorithm. PSS accepts any
   * salt length.
   */
  verify(
    padding: "pkcs1v15" | "pss",
    hash: DigestAlgorithm,
    publicKey: ArrayBuffer,
    data: ArrayBuffer,
    signature: ArrayBuffer,
  ): boolean;
}

/** The contents of a PKCS#12 bundle from shisho.crypto.decodePKCS12(). */
export interface PKCS12Bundle {
  /** Private key as PKCS#8 DER. */
  privateKey: ArrayBuffer;
  /** The certificate whose public key matches the private key, as DER. */
  certificate: ArrayBuffer;
  /** Any other certificates in the bundle, such as a CA chain, as DER. */
  caCertificates: ArrayBuffer[];
}

/**
 * Hashes, HMAC, secure random bytes, and ciphers, backed by Go's standard
 * library. No capability required. Binary data goes in and out as
 * ArrayBuffer; use shisho.encoding to convert strings. A typed array's
 * `.buffer` is its whole backing buffer, so slice it to the view first.
 * Invalid input throws. Needs Shisho 0.13.0 or later.
 */
export interface ShishoCrypto {
  /** Hash data. CRC32 (IEEE) returns 4 bytes, big-endian. */
  hash(algorithm: HashAlgorithm, data: ArrayBuffer): ArrayBuffer;
  hmac(
    algorithm: DigestAlgorithm,
    key: ArrayBuffer,
    data: ArrayBuffer,
  ): ArrayBuffer;
  /** Cryptographically secure random bytes, for keys, nonces, and PKCE verifiers. At most 65536. */
  randomBytes(length: number): ArrayBuffer;
  aes: ShishoCryptoAES;
  rc4: ShishoCryptoRC4;
  pc1: ShishoCryptoPC1;
  rsa: ShishoCryptoRSA;
  /** Read the public key from a DER X.509 certificate, as SPKI DER. */
  publicKeyFromCertificate(certificate: ArrayBuffer): ArrayBuffer;
  /**
   * Open a PKCS#12 (.p12 or .pfx) bundle. Throws on a wrong password, or when
   * no certificate matches the private key. A bundle sets its own key
   * derivation cost; one that runs past the hook timeout ends the hook, and
   * in a hook with no timeout, such as onUninstalling, decoding throws after
   * a minute. data may be at most 1 MiB and password at most 1024
   * characters.
   */
  decodePKCS12(data: ArrayBuffer, password: string): PKCS12Bundle;
}

/** Options for shisho.compress compression. */
export interface CompressOptions {
  /** Compression level from 0 (none) to 9 (smallest), or -1 for the default. */
  level?: number;
}

/** Options for shisho.compress decompression. */
export interface DecompressOptions {
  /**
   * The most bytes decompression may produce before it throws (default:
   * 268435456, 256 MiB; at most 1073741824, 1 GiB), so a small input can't
   * exhaust memory.
   */
  maxOutputSize?: number;
}

/**
 * Raw deflate (RFC 1951) and zlib (RFC 1950) compression. No capability
 * required. Needs Shisho 0.13.0 or later.
 */
export interface ShishoCompress {
  deflateRaw(data: ArrayBuffer, options?: CompressOptions): ArrayBuffer;
  inflateRaw(data: ArrayBuffer, options?: DecompressOptions): ArrayBuffer;
  zlibCompress(data: ArrayBuffer, options?: CompressOptions): ArrayBuffer;
  zlibDecompress(data: ArrayBuffer, options?: DecompressOptions): ArrayBuffer;
}

/** Options for shisho.encoding.base64Encode() and base64Decode(). */
export interface Base64Options {
  /** Use the URL-safe alphabet (`-` and `_`) (default: false). */
  urlSafe?: boolean;
  /** Add `=` padding when encoding (default: true). Decoding accepts either. */
  padding?: boolean;
}

/**
 * Base64, hex, and UTF-8 conversions between strings and ArrayBuffer. No
 * capability required. Needs Shisho 0.13.0 or later.
 */
export interface ShishoEncoding {
  base64Encode(data: ArrayBuffer, options?: Base64Options): string;
  /** Accepts padded or unpadded input in the chosen alphabet. Line breaks are skipped. */
  base64Decode(str: string, options?: Base64Options): ArrayBuffer;
  /** Lowercase hex. */
  hexEncode(data: ArrayBuffer): string;
  /** Accepts upper or lowercase hex. */
  hexDecode(str: string): ArrayBuffer;
  /** Encode a string as UTF-8 bytes. */
  utf8Encode(str: string): ArrayBuffer;
  /** Decode UTF-8 bytes to a string. Invalid sequences become U+FFFD. */
  utf8Decode(data: ArrayBuffer): string;
}

/** Top-level host API object available as the global `shisho` variable. */
export interface ShishoHostAPI {
  /** Persistent data directory for this plugin. Created lazily on first access. */
  readonly dataDir: string;
  /**
   * Block the plugin for the given number of milliseconds.
   *
   * Goja has no Promise/setTimeout support, so this is a synchronous delay
   * backed by Go's `time.Sleep`. Use it to implement exponential backoff
   * between retries when calling rate-limited APIs. The sleep honors the
   * hook's deadline: if the ctx is cancelled while the plugin is sleeping,
   * the call unblocks immediately and the hook throws.
   *
   * @param ms Finite non-negative milliseconds. Throws on negative, NaN, or
   * Infinity.
   * @example
   * // Exponential backoff: 1s, 2s, 4s
   * var resp;
   * for (var attempt = 0; attempt < 3; attempt++) {
   *   resp = shisho.http.fetch(url, {});
   *   if (resp.status !== 503) return resp;
   *   shisho.sleep(1000 * Math.pow(2, attempt));
   * }
   * return resp; // retries exhausted — return the last 503
   */
  sleep(ms: number): void;
  log: ShishoLog;
  config: ShishoConfig;
  http: ShishoHTTP;
  url: ShishoURL;
  fs: ShishoFS;
  archive: ShishoArchive;
  xml: ShishoXML;
  html: ShishoHTML;
  yaml: ShishoYAML;
  ffmpeg: ShishoFFmpeg;
  shell: ShishoShell;
  crypto: ShishoCrypto;
  compress: ShishoCompress;
  encoding: ShishoEncoding;
}
