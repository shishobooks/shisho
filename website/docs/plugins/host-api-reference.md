# Host API Reference

Plugin code receives a global `shisho: ShishoHostAPI`, available from the first line of `main.js` in Shisho 0.13.0 or later. Before that it exists only inside hooks, so set `minShishoVersion` when top-level code uses it. Top-level code runs once when the plugin loads and must finish within one minute, or the plugin fails to load. `shisho.fs` and `shisho.archive` work only inside a hook. Saving a plugin's settings doesn't reload it, so read `shisho.config` inside hooks rather than keeping a value read at load. Calls are synchronous. There is no Node.js runtime, native `fetch`, Promise-based host API, or timer API. Use `shisho.http.fetch` for HTTP and `shisho.sleep` for blocking retry delays. A host API that fails throws an `Error` whose message starts with the API's name, such as `shisho.fs.readTextFile: ...`. Before Shisho 0.13.0 it threw the message as a string, so code that should run on older servers can handle both with `err instanceof Error ? err.message : String(err)`.

The complete TypeScript contract is in [`host-api.d.ts`](https://github.com/shishobooks/shisho/blob/master/packages/plugin-sdk/host-api.d.ts). Install it with `npm install --save-dev @shisho/plugin-sdk`.

## Capability Summary

| API | Manifest Capability |
|-----|---------------------|
| `dataDir`, `log`, `config`, `sleep`, `url`, `xml`, `html`, `yaml`, `encoding`, `crypto`, `compress` | None |
| `http` | `httpAccess` with an allowed domain |
| `fs`, `archive` | Sandboxed paths supplied by the hook; broad access needs `fileAccess` |
| `ffmpeg` | `ffmpegAccess` |
| `shell` | `shellAccess` with the command in `commands` |

Declare only what the plugin needs. Administrators review the capabilities in your repository index before installing, and Shisho does not check them against the manifest, so keep both identical; see [Publish Capabilities Per Version](./publishing.md#publish-capabilities-per-version).

## Persistent Data Directory

```typescript
readonly shisho.dataDir: string;
```

`dataDir` is a persistent directory dedicated to the plugin and created when first accessed. Inside a hook, it is always readable and writable through `shisho.fs`. Use it for plugin-managed caches or state that should survive restarts and updates. Do not use it as a substitute for Shisho configuration.

## Logging

```typescript
shisho.log.debug(msg: string): void;
shisho.log.info(msg: string): void;
shisho.log.warn(msg: string): void;
shisho.log.error(msg: string): void;
```

Messages go to the server log, tagged with the plugin scope and ID. Messages from a hook a library scan runs also appear in that scan's job log, so a converter that declines a file can say why there; debug messages appear in it only when `LOG_LEVEL` is `debug`. Shisho keeps the first 1 MiB of messages from each such hook call and then logs how many more it dropped. Keep credentials, tokens, book content, and other sensitive values out of logs.

## Configuration

```typescript
shisho.config.get(key: string): string | undefined;
shisho.config.getAll(): Record<string, string>;
```

Values come from the plugin's administrator-managed `configSchema`. Even boolean and numeric form values are exposed as strings, so parse them explicitly:

```javascript
var maxResults = Number(shisho.config.get("maxResults") || "10");
var includeImages = shisho.config.get("includeImages") === "true";
```

A missing value returns `undefined`. Secret fields are still available to plugin code; masking applies only when values are displayed again.

## Sleep

```typescript
shisho.sleep(ms: number): void;
```

Blocks synchronously for a finite, non-negative number of milliseconds. `0` returns immediately. Missing, negative, `NaN`, or infinite values throw. Use it for retry backoff:

```javascript
for (var attempt = 0; attempt < 3; attempt++) {
  var response = shisho.http.fetch(url);
  if (response.status !== 429) return response;
  shisho.sleep(1000 * Math.pow(2, attempt));
}
```

A hook cancellation interrupts the wait.

## HTTP

Requires `httpAccess`:

```json
{
  "capabilities": {
    "httpAccess": {
      "domains": ["api.example.com", "*.covers.example.com"]
    }
  }
}
```

Exact domains match only themselves. `*.example.com` matches the base domain and any depth of subdomain. Matching is case-insensitive. Standard HTTP and HTTPS ports are accepted; a non-standard port must be included in the manifest entry. Redirect destinations are checked against the same list, and a request follows at most 10 redirects.

The entry `"*"` allows any host on any port, for a plugin that follows links found in the data it reads. A host that only `"*"` matches is reached only at a public address, so it can't reach `localhost` or anything else on the server's own network, even through a public name that resolves there. Once a redirect passes through such a host, every later hop is held to public addresses too, named hosts included. `"*"` can sit beside named entries, which otherwise keep their own rules. `"*"` needs Shisho 0.13.0 or later, so set `minShishoVersion` when you use it.

Requests, including `coverUrl` downloads, never connect to link-local addresses such as the cloud metadata endpoint `169.254.169.254`, or to unspecified, multicast, or reserved addresses, even when a listed domain resolves to one. Hosts on the server's own network, including `localhost`, stay reachable when the manifest names them. When the server sends requests through a proxy set with `HTTP_PROXY` or `HTTPS_PROXY`, the proxy makes the connection, and these checks, including the public-only rule for `"*"`, are the proxy's to apply.

### Fetch

```typescript
interface FetchOptions {
  method?: string; // default GET
  headers?: Record<string, string>;
  body?: string;
}

shisho.http.fetch(url: string, options?: FetchOptions): FetchResponse;
```

Only `http` and `https` URLs are supported. The full response body is available through any response reader:

```typescript
interface FetchResponse {
  ok: boolean; // true for 2xx
  status: number;
  statusText: string;
  headers: Record<string, string>; // lowercase keys
  text(): string;
  arrayBuffer(): ArrayBuffer;
  json(): unknown;
}
```

`json()` throws for invalid JSON. HTTP error statuses return a response normally, so check `ok` or `status` yourself.

```javascript
var response = shisho.http.fetch("https://api.example.com/books", {
  method: "POST",
  headers: {
    "Authorization": "Bearer " + shisho.config.get("apiKey"),
    "Content-Type": "application/json",
  },
  body: JSON.stringify({ query: "Dune" }),
});
if (!response.ok) {
  throw new Error("Lookup failed with HTTP " + response.status);
}
var body = response.json();
```

A metadata result's `coverUrl` is also checked against the plugin's allowed HTTP domains. A search result whose `coverUrl` isn't allowed is offered without a cover, and the server log names the URL.

## URL Utilities

### Encode and Decode

```typescript
shisho.url.encodeURIComponent(str: string): string;
shisho.url.decodeURIComponent(str: string): string;
```

These helpers use query-style escaping, so spaces encode as `+` and `+` decodes as a space.

### Build Query Parameters

```typescript
shisho.url.searchParams(params: Record<string, unknown>): string;
```

Keys are sorted for deterministic output. Array values produce repeated keys. `null` and `undefined` values are skipped.

```javascript
shisho.url.searchParams({ q: "space opera", page: 2 });
// "page=2&q=space+opera"

shisho.url.searchParams({ tag: ["fiction", "audio"] });
// "tag=fiction&tag=audio"
```

### Parse a URL

```typescript
interface ParsedURL {
  href: string;
  protocol: string;
  host: string;
  hostname: string;
  port: string;
  pathname: string;
  search: string;
  hash: string;
  username: string;
  password: string;
  query: Record<string, string | string[]>;
}

shisho.url.parse(url: string): ParsedURL;
```

`protocol` excludes the colon. `search` and `hash` include their leading punctuation when present. Repeated query keys become arrays.

## Filesystem

```typescript
shisho.fs.readFile(path: string): ArrayBuffer;
shisho.fs.readTextFile(path: string): string;
shisho.fs.writeFile(path: string, data: ArrayBuffer): void;
shisho.fs.writeTextFile(path: string, content: string): void;
shisho.fs.exists(path: string): boolean;
shisho.fs.mkdir(path: string): void;
shisho.fs.listDir(path: string): string[];
shisho.fs.tempDir(): string;
shisho.fs.detectMimeType(path: string): string;
```

`readTextFile` and `writeTextFile` use UTF-8 text. `mkdir` creates parents. `listDir` returns entry names, not full paths. `tempDir` is created on first use and cleaned up after the hook returns.

`detectMimeType` names a file's type from its contents rather than its extension, such as `application/vnd.rar` for a RAR archive named `.cbz`, or `application/octet-stream` when it doesn't recognize the contents. It needs read access to the file, and it needs Shisho 0.15.0 or later, so set `minShishoVersion` when you use it.

### Path Access

| Path | Read | Write |
|------|------|-------|
| Plugin artifact directory | Yes | Yes |
| `shisho.dataDir` | Yes | Yes |
| `shisho.fs.tempDir()` | Yes | Yes |
| Input converter `sourcePath` and `targetDir` | Yes | Yes |
| File parser `filePath` | Yes | Yes |
| Metadata enricher target `filePath` and `trackPaths` | Yes | No |
| Other paths | With `fileAccess: read` or `readwrite` | With `fileAccess: readwrite` |

An enricher's scoped target access covers exactly the target's own files, not siblings. Declare broad `read` access to inspect sidecars or neighboring assets. Access violations and failed file operations throw.

### File Modes

A new file created by `writeFile` or `writeTextFile` is owner-only (`0600`) in the plugin artifact directory, `shisho.dataDir`, and `shisho.fs.tempDir()`. Anywhere else, such as converted books in an input converter's `targetDir`, it is `0644`, readable by other users and tools on the host. The umask still applies, overwriting an existing file keeps its mode, and the mode cannot be chosen per write. This covers `writeFile` and `writeTextFile` only, even in the plugin's own directories: `shisho.archive.extract` creates files (`0644`) and folders (`0755`) readable by other users, `shisho.archive.extractZip` gives each file the permission bits stored in its ZIP entry plus owner read and write, and `shisho.archive.createZip` creates an archive readable by other users under the usual umask.

## Archives

Archive methods use the same filesystem path checks as `shisho.fs`:

```typescript
interface ArchiveEntry {
  path: string;
  size: number;
  isDirectory: boolean;
}

shisho.archive.extract(archivePath: string, destDir: string): void;
shisho.archive.listEntries(archivePath: string): ArchiveEntry[];
shisho.archive.readEntry(archivePath: string, entryPath: string): ArrayBuffer;
shisho.archive.createZip(srcDir: string, destPath: string): void;
```

`extract`, `listEntries`, and `readEntry` open ZIP and RAR archives (made by RAR 2.0 or later, solid archives included), working out the format from the file's contents, so a RAR named `.cbz` opens like any other. They need Shisho 0.15.0 or later, so set `minShishoVersion` when you use them. `extract` and `createZip` need read access to the source and write access to the destination. `createZip` always writes a ZIP.

Entry paths use `/` and are relative to the archive's root, without a leading `./` or a trailing `/`. `listEntries` lists folders the archive stores as entries of their own, with `isDirectory` set, and gives each entry's uncompressed `size` as the archive records it. `extract` fails, rather than skipping the entry, when an entry would land outside `destDir` (an absolute path, a `..` part, or a link already in `destDir`), is a symbolic or hard link, or would overwrite a file already in `destDir`, another entry's included, and `readEntry` won't read a link. A failed `extract` can leave the entries before the failure in `destDir`, so extract into a new folder in `shisho.fs.tempDir()`.

When an archive can't be opened, these methods throw an `Error` whose `code` says why, so a converter can tell the user what to do:

| `code` | Meaning |
|--------|---------|
| `unsupported_format` | Not a ZIP or RAR archive, or one made with a compression method, RAR version, or encryption method Shisho can't read. |
| `password_protected` | An entry, or the whole archive, needs a password. `listEntries` can still list an archive whose entries alone are encrypted. |
| `multi_part` | One part of an archive split into several files. Split archives can't be opened. |
| `damaged` | The archive is cut short or corrupt, or opening it crashed. |
| `too_large` | An entry is over 256 MiB, the entries total over 4 GiB, there are over 100,000 entries, or a RAR needs a dictionary over 256 MiB. |
| `unsafe_entry` | An entry would land outside `destDir`, is a link, would overwrite a file already there (such as another entry of the same name), or has a name the filesystem refuses. |
| `entry_not_found` | `readEntry` found no entry by that path. |

Other failures, such as a path the plugin can't access or a full disk, throw without a `code`. A damaged archive that never finishes decoding stops when the hook times out.

The ZIP-only methods are deprecated in favor of the ones above, and still work:

```typescript
shisho.archive.extractZip(archivePath: string, destDir: string): void; // use extract
shisho.archive.readZipEntry(archivePath: string, entryPath: string): ArrayBuffer; // use readEntry
shisho.archive.listZipEntries(archivePath: string): string[]; // use listEntries
```

`extractZip` needs read access to the archive and write access to the destination. Their entry paths use the names stored in the ZIP.

## XML

```typescript
interface XMLElement {
  tag: string;
  namespace: string;
  text: string;
  attributes: Record<string, string>;
  children: XMLElement[];
}

shisho.xml.parse(content: string): XMLElement;
shisho.xml.querySelector(
  doc: XMLElement,
  selector: string,
  namespaces?: Record<string, string>,
): XMLElement | null;
shisho.xml.querySelectorAll(
  doc: XMLElement,
  selector: string,
  namespaces?: Record<string, string>,
): XMLElement[];
```

XML selectors match a local tag name such as `title`, or a namespace-qualified form such as `dc|title` with a prefix map. Queries search the supplied element and its descendants.

```javascript
var root = shisho.xml.parse(xmlText);
var title = shisho.xml.querySelector(root, "dc|title", {
  dc: "http://purl.org/dc/elements/1.1/",
});
var value = title ? title.text.trim() : "";
```

`parse` returns the document's root element, skipping the XML declaration, doctype, comments, and processing instructions. It throws when the content has no element or has an XML syntax error. `text` is direct character data for that element, including whitespace and CDATA. Walk `children` when descendant text also matters.

## HTML

```typescript
interface HtmlElement {
  tag: string;
  attributes: Record<string, string>;
  text: string;
  innerHTML: string;
  children: HtmlElement[];
}

shisho.html.parse(html: string): HtmlElement;
shisho.html.querySelector(
  doc: HtmlElement,
  selector: string,
): HtmlElement | null;
shisho.html.querySelectorAll(
  doc: HtmlElement,
  selector: string,
): HtmlElement[];
```

HTML queries support CSS selectors and can start from the parsed document or a previous query result. `text` includes descendant text; `innerHTML` preserves the element's inner markup.

```javascript
var document = shisho.html.parse(response.text());
var node = shisho.html.querySelector(
  document,
  'script[type="application/ld+json"]',
);
var jsonLd = node ? JSON.parse(node.text) : null;
```

Use this API instead of regular expressions for HTML scraping.

## YAML

```typescript
shisho.yaml.parse(content: string): unknown;
shisho.yaml.stringify(value: unknown): string;
```

No capability is required. Parsing returns plain JavaScript objects, arrays, primitives, or `null`; invalid YAML throws. Mapping keys are exposed as strings. Stringification returns YAML text.

```javascript
var value = shisho.yaml.parse("title: My Book\npages: 100\n");
var output = shisho.yaml.stringify({ title: value.title, valid: true });
```

## Encoding

```typescript
interface Base64Options {
  urlSafe?: boolean; // default false
  padding?: boolean; // default true
}

shisho.encoding.base64Encode(data: ArrayBuffer, options?: Base64Options): string;
shisho.encoding.base64Decode(str: string, options?: Base64Options): ArrayBuffer;
shisho.encoding.hexEncode(data: ArrayBuffer): string;
shisho.encoding.hexDecode(str: string): ArrayBuffer;
shisho.encoding.utf8Encode(str: string): ArrayBuffer;
shisho.encoding.utf8Decode(data: ArrayBuffer): string;
```

Needs Shisho 0.13.0 or later, so set `minShishoVersion` when you use it. `urlSafe` switches to the `-` and `_` alphabet. `base64Decode` accepts padded and unpadded input and skips line breaks. `hexEncode` writes lowercase. Use `utf8Encode` to turn a string into bytes for `crypto` and `compress`, which only take `ArrayBuffer`.

```javascript
var bytes = shisho.encoding.utf8Encode("shisho");
shisho.encoding.base64Encode(bytes); // "c2hpc2hv"
shisho.encoding.hexEncode(bytes); // "73686973686f"
```

## Cryptography

Needs Shisho 0.13.0 or later, so set `minShishoVersion` when you use it. Every input and output is an `ArrayBuffer`, and keys and certificates are DER. A typed array's `.buffer` is its whole backing buffer, so for a view into part of one, pass `view.buffer.slice(view.byteOffset, view.byteOffset + view.byteLength)`. Invalid input, such as a wrong key length, bad padding, a failed GCM tag, a malformed key, certificate, or bundle, or a wrong PKCS#12 password, throws an error that says what is wrong.

### Hashes and Random Bytes

```typescript
shisho.crypto.hash(
  algorithm: "md5" | "sha1" | "sha256" | "sha512" | "crc32",
  data: ArrayBuffer,
): ArrayBuffer;
shisho.crypto.hmac(
  algorithm: "md5" | "sha1" | "sha256" | "sha512",
  key: ArrayBuffer,
  data: ArrayBuffer,
): ArrayBuffer;
shisho.crypto.randomBytes(length: number): ArrayBuffer;
```

CRC32 is the IEEE polynomial, returned as 4 big-endian bytes. `randomBytes` is cryptographically secure and returns at most 65536 bytes per call.

```javascript
var signature = shisho.encoding.hexEncode(
  shisho.crypto.hmac(
    "sha256",
    shisho.encoding.utf8Encode(apiSecret),
    shisho.encoding.utf8Encode(stringToSign),
  ),
);

// OAuth PKCE
var verifier = shisho.encoding.base64Encode(shisho.crypto.randomBytes(32), {
  urlSafe: true,
  padding: false,
});
var challenge = shisho.encoding.base64Encode(
  shisho.crypto.hash("sha256", shisho.encoding.utf8Encode(verifier)),
  { urlSafe: true, padding: false },
);
```

### AES, RC4, and PC1

```typescript
shisho.crypto.aes.encrypt(
  mode: "cbc" | "ecb" | "gcm",
  key: ArrayBuffer,
  iv: ArrayBuffer | null,
  data: ArrayBuffer,
  options?: { padding?: boolean; additionalData?: ArrayBuffer },
): ArrayBuffer;
shisho.crypto.aes.decrypt(/* same arguments */): ArrayBuffer;

shisho.crypto.rc4.encrypt(key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer;
shisho.crypto.rc4.decrypt(key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer;

shisho.crypto.pc1.encrypt(key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer;
shisho.crypto.pc1.decrypt(key: ArrayBuffer, data: ArrayBuffer): ArrayBuffer;
```

AES keys are 16, 24, or 32 bytes, RC4 keys 1 to 256 bytes, and PC1 (Pukall) keys 16 bytes. CBC takes a 16-byte IV, GCM takes a nonce of 1 to 128 bytes (12 bytes is standard), and ECB takes `null`. CBC and ECB add and remove PKCS#7 padding unless `padding` is `false`, in which case the data must be a multiple of 16 bytes. GCM output is the ciphertext followed by the 16-byte tag, and decryption expects the same layout; `additionalData` is authenticated but not encrypted.

```javascript
var key = shisho.crypto.randomBytes(32);
var nonce = shisho.crypto.randomBytes(12);
var sealed = shisho.crypto.aes.encrypt("gcm", key, nonce, data);
var opened = shisho.crypto.aes.decrypt("gcm", key, nonce, sealed);
```

### RSA

```typescript
interface RSAEncryptOptions {
  hash?: "md5" | "sha1" | "sha256" | "sha512"; // OAEP only
  mgfHash?: "md5" | "sha1" | "sha256" | "sha512"; // OAEP only
  label?: ArrayBuffer; // OAEP only
}

shisho.crypto.rsa.generateKey(bits: number): {
  privateKey: ArrayBuffer; // PKCS#8
  publicKey: ArrayBuffer; // SPKI
};
shisho.crypto.rsa.encrypt(
  padding: "pkcs1v15" | "oaep",
  publicKey: ArrayBuffer,
  data: ArrayBuffer,
  options?: RSAEncryptOptions,
): ArrayBuffer;
shisho.crypto.rsa.decrypt(
  padding: "pkcs1v15" | "oaep",
  privateKey: ArrayBuffer,
  data: ArrayBuffer,
  options?: RSAEncryptOptions,
): ArrayBuffer;
shisho.crypto.rsa.sign(
  padding: "pkcs1v15" | "pss",
  hash: "md5" | "sha1" | "sha256" | "sha512",
  privateKey: ArrayBuffer,
  data: ArrayBuffer,
): ArrayBuffer;
shisho.crypto.rsa.verify(
  padding: "pkcs1v15" | "pss",
  hash: "md5" | "sha1" | "sha256" | "sha512",
  publicKey: ArrayBuffer,
  data: ArrayBuffer,
  signature: ArrayBuffer,
): boolean;
```

`generateKey` takes 1024 to 4096 bits, and keys shorter than 1024 bits are refused. Private keys may be PKCS#1 or PKCS#8, and public keys SPKI or PKCS#1; a private key also works where a public key is expected. OAEP hashes with SHA-256 unless `options.hash` says otherwise, and uses the same hash for MGF1 unless `options.mgfHash` does; Java's `OAEPWithSHA-256AndMGF1Padding`, for example, needs `{ mgfHash: "sha1" }`. `sign` and `verify` hash the data themselves. PSS signatures use a salt as long as the hash, and `verify` accepts any salt length. `verify` returns `false` for a signature that doesn't match.

### Certificates and PKCS#12

```typescript
shisho.crypto.publicKeyFromCertificate(certificate: ArrayBuffer): ArrayBuffer;
shisho.crypto.decodePKCS12(data: ArrayBuffer, password: string): {
  privateKey: ArrayBuffer; // PKCS#8
  certificate: ArrayBuffer;
  caCertificates: ArrayBuffer[];
};
```

`publicKeyFromCertificate` returns the certificate's SPKI public key. `decodePKCS12` opens a `.p12` or `.pfx` bundle holding one private key and its certificate, plus any CA certificates. `certificate` is the one whose public key matches the private key, wherever it sits in the bundle. Each bundle sets how much work opening it takes, so opening one ends when the hook times out, or after a minute in a hook with no timeout, such as `onUninstalling`. `data` may be at most 1 MiB and `password` at most 1024 characters.

```javascript
var bundle = shisho.crypto.decodePKCS12(
  shisho.fs.readFile(shisho.dataDir + "/client.p12"),
  shisho.config.get("bundlePassword"),
);
var signature = shisho.crypto.rsa.sign("pkcs1v15", "sha256", bundle.privateKey, body);
```

## Compression

```typescript
shisho.compress.deflateRaw(data: ArrayBuffer, options?: { level?: number }): ArrayBuffer;
shisho.compress.inflateRaw(data: ArrayBuffer, options?: { maxOutputSize?: number }): ArrayBuffer;
shisho.compress.zlibCompress(data: ArrayBuffer, options?: { level?: number }): ArrayBuffer;
shisho.compress.zlibDecompress(data: ArrayBuffer, options?: { maxOutputSize?: number }): ArrayBuffer;
```

Needs Shisho 0.13.0 or later, so set `minShishoVersion` when you use it. `deflateRaw` and `inflateRaw` handle raw deflate streams with no header, as found in ZIP entries and many container formats. The `zlib` pair handles streams with a zlib header and checksum. `level` runs from 0 (none) to 9 (smallest), with -1 for the default. Decompression throws once the output passes `maxOutputSize`, 256 MiB by default and at most 1 GiB; raise it only when you expect larger data.

## FFmpeg

All methods require `ffmpegAccess`. They run the `ffmpeg` and `ffprobe` on the server's `PATH`, which the Docker image includes; a server run outside the image needs them installed, or these calls throw.

### Transcode

```typescript
interface TranscodeResult {
  exitCode: number;
  stdout: string;
  stderr: string;
}

shisho.ffmpeg.transcode(args: string[]): TranscodeResult;
```

Arguments are passed directly to FFmpeg. Network protocols are not enabled. A process that runs but exits unsuccessfully returns a nonzero `exitCode`; a failure to start throws.

```javascript
var result = shisho.ffmpeg.transcode([
  "-i", inputPath,
  "-c:a", "aac",
  outputPath,
]);
if (result.exitCode !== 0) throw new Error(result.stderr);
```

### Probe

```typescript
interface ProbeResult {
  format: ProbeFormat;
  streams: ProbeStream[];
  chapters: ProbeChapter[];
  stderr: string;
  parseError: string;
}

shisho.ffmpeg.probe(args: string[]): ProbeResult;
```

The host adds JSON output and format, stream, and chapter requests. Common `format` values include filename, duration, size, bitrate, and tags. Stream entries include codec type plus optional video, audio, timing, disposition, and tag properties. Chapter entries include ID, time base, start, end, and optional tags. Check `parseError` before relying on parsed fields. See the SDK declaration for the full property list.

### Version

```typescript
interface VersionResult {
  version: string;
  configuration: string[];
  libraries: Record<string, string>;
}

shisho.ffmpeg.version(): VersionResult;
```

Use this to check whether a required codec or build option is available before starting work.

## Shell Commands

```typescript
interface ExecResult {
  exitCode: number;
  stdout: string;
  stderr: string;
}

shisho.shell.exec(command: string, args: string[]): ExecResult;
```

Requires the exact command in `shellAccess.commands`:

```json
{
  "capabilities": {
    "shellAccess": {
      "commands": ["example-convert"]
    }
  }
}
```

The command receives the argument array directly. No command shell interprets pipes, redirects, substitutions, or quoting. A nonzero command exit returns an `ExecResult`; a disallowed command or failure to start throws.

```javascript
var result = shisho.shell.exec("example-convert", [inputPath, outputPath]);
if (result.exitCode !== 0) throw new Error(result.stderr);
```

Prefer a narrower host API such as `ffmpeg`, `archive`, or an in-memory parser when it can perform the same task.
