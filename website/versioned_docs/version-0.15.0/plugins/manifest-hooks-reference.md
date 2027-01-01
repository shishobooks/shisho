# Manifest and Hooks Reference

This is the public reference for `manifest.json`, the global `plugin` object, hook contexts, and metadata returned by plugins. The TypeScript declarations are the source for compile-time contracts:

- [`manifest.d.ts`](https://github.com/shishobooks/shisho/blob/master/packages/plugin-sdk/manifest.d.ts)
- [`hooks.d.ts`](https://github.com/shishobooks/shisho/blob/master/packages/plugin-sdk/hooks.d.ts)
- [`metadata.d.ts`](https://github.com/shishobooks/shisho/blob/master/packages/plugin-sdk/metadata.d.ts)

Install them with `npm install --save-dev @shisho/plugin-sdk`. See [Developing Plugins](./development.md) for a build workflow.

## Artifact Layout

The plugin directory or release ZIP must put these files at its root:

```text
manifest.json
main.js
```

Additional files and directories are allowed. When `main.js` executes, it must create a non-null global object named `plugin`.

## Manifest Fields

```json
{
  "manifestVersion": 1,
  "id": "example-metadata",
  "name": "Example Metadata",
  "version": "1.2.0",
  "overview": "Finds metadata from Example Books.",
  "description": "Longer details shown on the plugin page.",
  "homepage": "https://github.com/example/example-metadata",
  "license": "MIT",
  "minShishoVersion": "0.0.49",
  "capabilities": {},
  "configSchema": {}
}
```

| Field | Required | Contract |
|-------|----------|----------|
| `manifestVersion` | Yes | Integer `1`. Other values are rejected. |
| `id` | Yes | Non-empty plugin identifier. It names the installation directory, so it cannot start with a dot or contain `/`, `\`, or a NUL character. Keep it stable across releases and match the repository entry and installation directory ID; Shisho refuses a package whose manifest `id` differs from the ID being installed or updated. |
| `name` | Yes | Non-empty display name. |
| `version` | Yes | Non-empty release version. Use a comparable semantic version for update handling. |
| `overview` | No | Short one-line summary, separate from the longer description. |
| `description` | No | Longer plugin description. |
| `homepage` | No | Plugin home or source URL. |
| `license` | No | License name or identifier. |
| `minShishoVersion` | No | Minimum compatible Shisho version. Loading fails as incompatible when the running version is older. |
| `capabilities` | No | Hook declarations, identifier registrations, and permissions. |
| `configSchema` | No | Administrator-configurable values available through `shisho.config`. |

A JavaScript hook without its corresponding capability causes plugin loading to fail. A declared capability without a JavaScript hook is ignored. An `onUninstalling` lifecycle callback does not need a manifest capability.

## Hook Capabilities

A plugin can declare and implement any combination of the three hook capabilities.

### Input Converter Capability

```json
{
  "capabilities": {
    "inputConverter": {
      "description": "Converts MOBI to EPUB",
      "sourceTypes": ["mobi"],
      "mimeTypes": ["application/x-mobipocket-ebook"],
      "targetType": "epub"
    }
  }
}
```

- `sourceTypes` is required and lists accepted file extensions without a leading dot.
- Declare exactly one of `targetType`, which names the produced extension, and `targetTypes`, which lists every extension the converter can produce, such as `["epub", "pdf"]` for a converter that repairs both. A manifest with both or neither fails to load. `targetTypes` needs Shisho 0.13.0 or later, so set `minShishoVersion` when you use it.
- `mimeTypes` and `description` are optional. With `mimeTypes`, Shisho detects each file's type from its contents and declines a file whose type isn't listed, with a reason in the skipped files. `description` is shown to admins under **Format Conversion** when they install the plugin and on its page, so say what the converter does with each kind of file.
- `replacesSource` is optional. Set it to `true` only when the output holds everything the source does, so nothing is lost if the source goes. It deletes nothing by itself: it offers admins **Delete originals after converting** in Setup, the install dialog, and the plugin's page, and with that on, Shisho deletes each source once its output is imported (see [Using Plugins](./overview.md#delete-originals-after-converting)). Needs Shisho 0.15.0 or later; older versions ignore it.
- A file with a built-in extension whose contents don't match it, such as a `.cbz` that is really a RAR archive, can't be imported. From Shisho 0.15.0, it is offered to a converter that declares both its extension and its detected type (`cbz` and `application/vnd.rar`). Without one, the scan logs a warning and leaves it out.

An output whose type the manifest doesn't declare is not moved into the library, and Shisho logs a warning naming the plugin: in the scan's job log, or in the server log when the file watcher ran the converter. Shisho treats it as a declined conversion (see [Remembered Conversions](#remembered-conversions)).

Input converters also receive files of built-in types. Shisho does not import DRM-protected files, but a converter that declares a file's extension still receives it, and a DRM-free copy it writes beside the source is imported like any other file. A `.kepub.epub` file's extension is `epub`. MOBI files can also have the `azw` or `prc` extension, so list those too to receive them.

### File Parser Capability

```json
{
  "capabilities": {
    "fileParser": {
      "description": "Reads Example Book metadata",
      "types": ["example"],
      "mimeTypes": ["application/x-example-book"]
    }
  }
}
```

- `types` is required and lists extensions without a leading dot.
- `mimeTypes` and `description` are optional.

When MIME types are present, Shisho compares compatible MIME values rather than requiring byte-for-byte string equality, so registered aliases and MIME parameters can match.

#### Built-in Extensions

Shisho parses these extensions itself: `epub`, `kepub`, `cbz`, `m4b`, `m4a`, `mp3`, `pdf`, `mobi`, `azw`, `prc`, and `azw3`. A file parser that declares one of them is not used for it, and Shisho's own parser reads those files. The parser's other types keep working. Each scan names every such plugin and extension once in its job log.

The set of built-in extensions can grow in any Shisho release, and adding one is not a breaking change. From the release where Shisho starts parsing an extension, a file parser that declares it stops being used for it. Input converters are not affected, so a converter that turns one built-in type into another, such as `m4a` into `m4b`, leaves both files as main files of the book.

### Metadata Enricher Capability

```json
{
  "capabilities": {
    "metadataEnricher": {
      "description": "Searches Example Books",
      "fileTypes": ["epub", "m4b"],
      "fields": ["title", "authors", "description", "language", "abridged"]
    }
  }
}
```

- `fields` is required. Missing or empty fields disable only the enricher hook and produce a load warning.
- `fileTypes` is optional. Omit it to allow every file type. An empty list allows none.
- A `.kepub.epub` or `.kepub` file has the file type `kepub`, which is also the `fileType` its search context reports. An enricher that declares `epub` also runs on KePub files; declare `kepub` alone to run only on them.
- An `.m4a` audiobook has the file type `m4b`, which is also the `fileType` its search context reports, so an enricher that declares `m4b` runs on it. Declaring `m4a` matches no file.
- MP3 audiobooks have the file type `mp3`. An enricher that declares only `m4b` doesn't run on them; add `mp3` to cover them.
- Invalid field names cause plugin loading to fail.

Valid declarations are:

```text
title, subtitle, authors, narrators, series, seriesNumber, genres, tags,
description, publisher, url, releaseDate, cover, identifiers, language,
abridged
```

`seriesNumber` is an alias for the full `series` group. `cover` and series grouping rules are described under [Grouped Metadata](#grouped-metadata).

## Permission Capabilities

```json
{
  "capabilities": {
    "httpAccess": {
      "description": "Calls the Example Books API",
      "domains": ["api.example.com", "*.covers.example.com"]
    },
    "fileAccess": {
      "description": "Reads sidecars next to book files",
      "level": "read"
    },
    "ffmpegAccess": {
      "description": "Transcodes audio"
    },
    "shellAccess": {
      "description": "Runs the Example converter",
      "commands": ["example-convert"]
    }
  }
}
```

| Capability | Required Members | Effect |
|------------|------------------|--------|
| `httpAccess` | `domains: string[]` | Allows synchronous HTTP requests to exact domains or `*.example.com` wildcard patterns, and with `"*"` to any public address (Shisho 0.13.0 or later). Redirect targets are checked too. |
| `fileAccess` | `level: "read" \| "readwrite"` | Grants broad filesystem reads or reads and writes beyond paths supplied to a hook. |
| `ffmpegAccess` | None | Allows `shisho.ffmpeg.transcode`, `probe`, and `version`. |
| `shellAccess` | `commands: string[]` | Allows `shisho.shell.exec` only for listed command names. Arguments do not pass through a shell. |

Each capability can include an optional `description`. Review the precise path rules and APIs in the [Host API Reference](./host-api-reference.md).

## Custom Identifier Types

Register identifiers that Shisho can display and validate:

```json
{
  "capabilities": {
    "identifierTypes": [
      {
        "id": "example_books",
        "name": "Example Books",
        "urlTemplate": "https://example.com/book/{value}",
        "pattern": "^EB-[0-9]+$"
      }
    ]
  }
}
```

`id` and `name` are required, and each `id` may appear only once in the list; a manifest with an empty or repeated `id` is rejected. `urlTemplate` and validation `pattern` are optional. Use `{value}` as the value placeholder. Metadata can then return `{ "type": "example_books", "value": "EB-123" }`.

## Configuration Schema

`configSchema` maps arbitrary keys to form definitions:

```json
{
  "configSchema": {
    "apiKey": {
      "type": "string",
      "label": "API Key",
      "description": "Key issued by Example Books",
      "required": true,
      "secret": true
    },
    "maxResults": {
      "type": "number",
      "label": "Maximum Results",
      "default": 10,
      "min": 1,
      "max": 50
    },
    "strategy": {
      "type": "select",
      "label": "Strategy",
      "options": [
        { "value": "fast", "label": "Fast" },
        { "value": "thorough", "label": "Thorough" }
      ]
    }
  }
}
```

| Member | Required | Meaning |
|--------|----------|---------|
| `type` | Yes | `string`, `boolean`, `number`, `select`, or `textarea` |
| `label` | Yes | Display label |
| `description` | No | Help text |
| `required` | No | Marks the value required in the UI |
| `secret` | No | Masks the stored value when shown again |
| `default` | No | String, number, or boolean default |
| `min`, `max` | No | Numeric input limits |
| `options` | For useful selects | Array of `{ value, label }` string pairs |

At runtime every value is a string, so parse booleans and numbers yourself; see [Configuration](./host-api-reference.md#configuration) in the Host API Reference.

## Input Converter Hook

An input converter must complete within five minutes. `deadline` is when it will be stopped, in milliseconds like `Date.now()`, so a converter can decline a file it can't finish in time. `deadline` needs Shisho 0.13.0 or later.

```typescript
interface InputConverterContext {
  sourcePath: string;
  targetDir: string;
  deadline?: number;
}

interface ConvertResult {
  success: boolean;
  targetPath?: string;
  reason?: string;
  nothingToDo?: boolean;
}
```

```javascript
plugin = {
  inputConverter: {
    convert: function (context) {
      var target = context.targetDir + "/converted.epub";
      // Produce target using shisho.fs, shisho.archive, FFmpeg, or an allowed command.
      return { success: true, targetPath: target };
    },
  },
};
```

Return the actual output path, a file inside `targetDir`; Shisho ignores an output anywhere else. Hook-provided source and target paths are available to filesystem and archive operations without broad `fileAccess`.

Shisho moves the output into the source's folder under the output's file name. If a file the converter didn't make already has that name, the output goes beside it with ` (converted)` before its extension, such as `Saga 01 (converted).cbz`, or ` (converted 2)` and so on when that is taken too. Shisho never replaces a file already there, or counts it as the converter's output: the converter is still offered that file as a source. A converter that keeps the File Type, such as one that writes a repaired EPUB from an EPUB, must name its output differently from its source, for example `Book (repaired).epub`.

Converters run during library scans and, for a library the file watcher monitors, as soon as the watcher sees a new or changed file.

### Remembered Conversions

Shisho remembers each conversion's result, so a converter isn't called on every scan:

- **Converted**: the converter returned an output. Shisho doesn't call it for that source again until the source's size or modification time changes, or you move or rename it. Deleting the output does not bring it back; replace or `touch` the source to convert it again.
- **Declined**: the converter returned `success: false` or no `targetPath`. Return this for a file the converter can't or won't convert, with a `reason` if a user could act on it, such as a missing setting; the reason appears in the scan's job log, and with the file in the library's and the plugin's lists of skipped files. Shisho calls the converter for that source again when the source changes, the plugin's code changes (an update, or **Reload plugin from disk** with new code), or its settings change.
- **Nothing to do**: the converter returned `nothingToDo: true`, for a file it accepts that already needs no conversion, such as a `.cbz` that is already a ZIP. It is remembered like a decline, and called again for the same changes, but the file isn't listed with the skipped files and no reason is logged. Needs Shisho 0.15.0 or later; older versions take it as a decline.
- **Timed out**: the converter ran out of time. It is called again on the next scan, until it has run out of time on the same source three times in a row; after that, the source is skipped like a declined one and listed with the skipped files.
- **Failed**: the converter threw an error. Nothing is remembered, and the converter is called again on the next scan. Throw for failures that may go away, such as a network outage.

Uninstalling a plugin forgets its conversions.

### Chained Conversions

A file a converter produces is offered to the converters again in the same scan, so one converter can unpack or fetch a file that another then converts. A chain stops after four steps; files from the last step are imported and continue the chain on the next scan.

A converter is never offered a file it produced, or a file made from one it produced. Once a converter has made a type from a file, later converters in the plugin order don't add another file of that type from it: one that only makes that type isn't called, and that type's output from one that makes several is dropped. The drop is remembered like a decline, but only while that type is still made from the file.

Shisho tracks sources and outputs by path, and follows the moves its own file organization makes. If you move or rename a folder holding a source and its output yourself, the source is converted again, and a converter that keeps the File Type is offered its old output as a new source. Have such a converter also decline files that already carry its output name.

## File Parser Hook

A file parser must complete within one minute.

```typescript
interface FileParserContext {
  filePath: string;
  fileType: string;
}
```

`fileParser.parse(context)` returns `ParsedMetadata`:

```javascript
plugin = {
  fileParser: {
    parse: function (context) {
      return {
        title: "Example Book",
        authors: [{ name: "A. Writer", role: "writer" }],
        releaseDate: "2025-06-15",
        language: "en-US",
        identifiers: [{ type: "isbn_13", value: "9781234567890" }],
      };
    },
  },
};
```

The parser receives access to `filePath`. Return only metadata actually present or reliably derived.

## Metadata Enricher Hook

A metadata search must complete within one minute.

```typescript
interface SearchContext {
  query: string;
  author?: string;
  identifiers?: Array<{ type: string; value: string }>;
  file?: {
    fileType?: string;
    filePath?: string;
    trackPaths?: string[];
    duration?: number;
    pageCount?: number;
    filesizeBytes?: number;
  };
}

interface SearchResponse {
  results: ParsedMetadata[];
}
```

```javascript
plugin = {
  metadataEnricher: {
    search: function (context) {
      return {
        results: [
          {
            title: "Example Book",
            authors: [{ name: "A. Writer", role: "writer" }],
            description: "A matched edition.",
            coverUrl: "https://covers.example.com/123.jpg",
            confidence: 0.94,
          },
        ],
      };
    },
  },
};
```

`query` is always present. Other search hints are optional. When `file.filePath` is present, the enricher may read exactly that target file without broad `fileAccess`; it may not write it or read siblings unless `fileAccess` grants that access.

An audiobook (M4B or MP3) can be one audio file or several played in order, such as one MP3 per chapter. For an audiobook, `file.trackPaths` lists its audio files in play order, `file.filePath` is the first of them, and `file.duration` covers all of them. The enricher may read every path in `trackPaths` the same way it reads `filePath`. Other file types have no `trackPaths`.

There is no separate enrich hook. Each result contains candidate metadata directly.

During automatic scans, every enricher that runs for new files is searched, and Shisho takes each one's highest-`confidence` result; unscored results rank below scored ones, and ties keep the order you returned them in. A `confidence` below the effective threshold drops the enricher for that file, while an omitted `confidence` is never rejected by the threshold. Of what remains, the scan applies only the one result interactive identification would list first: the highest `confidence`, with ties going to the administrator's order. Fields the manifest doesn't declare, and declared fields an administrator disabled, are removed, and file-parsed metadata fills the rest. Other enrichers' results are not used for that file.

So return complete results, and score them honestly. An enricher that supplies only a field or two adds nothing during a scan unless it scores highest, and when it does, the other enrichers' details are not used. Such an enricher still works through interactive identification.

Interactive identification lists results from every enricher together, highest `confidence` first, with unscored results last. The user reviews candidate fields before applying them.

## Parsed Metadata

All properties are optional unless stated by a nested type.

| Property | Type | Semantics |
|----------|------|-----------|
| `title`, `subtitle`, `description`, `publisher`, `url` | `string` | Text metadata. HTML is removed from descriptions when parsed. |
| `authors` | `ParsedAuthor[]` | Each author requires `name`; `role` is optional. |
| `narrators`, `genres`, `tags` | `string[]` | Resource names are resolved through Shisho's normal canonical names and aliases. |
| `series` | `string` | Series name. |
| `seriesNumber` | `number` | Finite series position, including fractional positions. |
| `seriesNumberEnd` | `number` | Optional inclusive omnibus range end, greater than `seriesNumber`. |
| `seriesNumberUnit` | `"volume" \| "chapter"` | Optional series unit. Chapter units apply to CBZ metadata. |
| `releaseDate` | `string` | `YYYY-MM-DD` or RFC3339 date. Invalid dates are ignored. |
| `language` | `string` | BCP 47 tag such as `en`, `en-US`, or `zh-Hans`; Shisho normalizes accepted tags. |
| `abridged` | `boolean` | `true` abridged, `false` unabridged, omitted unknown. |
| `coverMimeType` | `string` | MIME type for `coverData`. |
| `coverData` | `ArrayBuffer` | Raw image bytes, most useful for parsers extracting embedded covers. |
| `coverUrl` | `string` | Remote image URL. Its domain must be allowed by `httpAccess`. |
| `coverPage` | `number` | Zero-based page index for CBZ or PDF. |
| `duration` | `number` | Audiobook duration in seconds. |
| `bitrateBps` | `number` | Audio bitrate in bits per second. |
| `pageCount` | `number` | Page count. |
| `identifiers` | `ParsedIdentifier[]` | Each entry requires string `type` and `value`. Standard identifier values are canonicalized when stored. |
| `chapters` | `ParsedChapter[]` | Each chapter requires `title`; positions use `startPage`, `startTimestampMs`, or `href`, with optional nested `children`. `startPage` is zero-based; a scan drops a chapter with a negative `startPage`, along with its children. |
| `confidence` | `number` | Enricher match score from `0` to `1`. |

Known author roles include `writer`, `penciller`, `inker`, `colorist`, `letterer`, `cover_artist`, `editor`, and `translator`. Omitting a role creates a generic author association.

### Grouped Metadata

The enricher field declaration `cover` controls `coverData`, `coverMimeType`, `coverUrl`, and `coverPage` together.

- For CBZ and PDF, return `coverPage`. Image data and image URLs are not applied.
- For other formats, return `coverData` or `coverUrl`. `coverData` takes precedence when both are present, and `coverPage` is ignored.
- An invalid or out-of-range page is skipped. During automatic enrichment, an external image must have greater total resolution than the existing file cover before it replaces it.

The `series` or `seriesNumber` declaration controls the series name and all three number properties. The number group is atomic: a finite start is required, a supplied end must be finite and greater than the start, and the unit must be `volume` or `chapter`. If any supplied member is invalid, Shisho discards the complete number group.

## Uninstall Lifecycle

The optional top-level `onUninstalling` function runs before an active plugin is removed:

```javascript
plugin = {
  fileParser: { parse: function () { return {}; } },
  onUninstalling: function () {
    shisho.log.info("Cleaning up Example Parser");
  },
};
```

Use it for best-effort cleanup such as revoking a token or deleting plugin-managed cache files. It receives no arguments and returns nothing. Errors do not stop uninstalling. Do not depend on this hook as the only way to preserve important user data.
