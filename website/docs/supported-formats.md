# Supported Formats

Shisho has native support for eight main-file formats. See [Reading and Playback](./reading-and-playback.md) for the in-app readers, [Metadata](./metadata.md) for the fields Shisho manages, and [Getting Started](./getting-started.md) for library setup.

## Capability Matrix

| Format | Import | Metadata Extraction | In-App Reader or Player | Generated Download |
|--------|--------|---------------------|-------------------------|--------------------|
| **EPUB** | Yes | Package metadata, navigation, embedded cover data, and [word count](#word-count) | [Ebook reader](./reading-and-playback.md#epub-mobi-and-azw3-reader) | EPUB with supported current metadata and [edited chapters](./metadata.md#chapters) applied |
| **KePub** (`.kepub.epub`, `.kepub`) | Yes | The same as EPUB; see [KePub](#kepub) | [Ebook reader](./reading-and-playback.md#epub-mobi-and-azw3-reader) | KePub with supported current metadata and [edited chapters](./metadata.md#chapters) applied, Kobo markup kept |
| **CBZ** | Yes | `ComicInfo.xml`, page images, and detected chapters | Comic reader | CBZ with supported current metadata applied and chapters written as [folders](#cbz-downloads) |
| **M4B** (`.m4b`, `.m4a`) | Yes | Audiobook metadata, chapters, audio details, and embedded cover data; see [M4B and M4A](#m4b-and-m4a) | Audiobook player | M4B with supported current metadata applied; for an [audiobook of several files](#audiobooks-of-several-files), its files joined into one M4B |
| **MP3** | Yes | ID3 tags, chapters, audio details, and embedded cover data; see [MP3](#mp3) | Audiobook player | MP3 with supported current metadata and chapters applied; for an [audiobook of several files](#audiobooks-of-several-files), a zip of them |
| **PDF** | Yes | Document metadata, page count, bookmarks, and a rendered cover | PDF reader | PDF with supported current metadata and bookmarks applied |
| **MOBI** (`.mobi`, `.azw`, `.prc`) | Yes | Embedded metadata, table of contents, cover, and [word count](#word-count); see [MOBI and AZW3](#mobi-and-azw3) | [Ebook reader](./reading-and-playback.md#epub-mobi-and-azw3-reader) | MOBI with supported current metadata, cover, and [edited chapters](./metadata.md#chapters) applied |
| **AZW3** (`.azw3`) | Yes | Embedded metadata, table of contents, cover, and [word count](#word-count); see [MOBI and AZW3](#mobi-and-azw3) | [Ebook reader](./reading-and-playback.md#epub-mobi-and-azw3-reader) | AZW3 with supported current metadata, cover, and [edited chapters](./metadata.md#chapters) applied |

Generated downloads are format-specific. Each format can represent a different set of metadata, so Shisho cannot write every database field or replace a cover in every generated file. The source file is not modified.

When a generated copy can't be made, such as for a damaged EPUB or a PDF that needs a password, OPDS, the eReader Browser, Kobo Sync, and Share Links send the unmodified file instead. A failed [conversion](#conversions) to another file type fails with an error instead, and the server log names the file. In the web app, a failed download reports the error, and **Download unmodified file** sends the file as it is on disk. See [Troubleshooting](./troubleshooting.md#downloads-or-readers-fail-or-cache-usage-is-high).

CBR is not a native format. Install the official **CBR Converter** [plugin](./plugins/overview.md) from **Administration > Plugins > Discover**, and scans and the file watcher copy every CBR's pages into a CBZ beside it, which imports like any other CBZ. It also converts a `.cbz` that is really a RAR archive, which Shisho can't open otherwise, to `Name (converted).cbz`, and names a CBR's copy that way when another file already has its CBZ name, such as a CBZ you made yourself, so nothing already there is replaced or taken for the copy. The original stays on disk unless you turn on [Delete originals after converting](./plugins/overview.md#delete-originals-after-converting). A CBR it can't convert, such as one that needs a password, is split into parts, has no page images, or is damaged, is listed with the library's [skipped files](./troubleshooting.md#a-file-a-plugin-converts-never-appears) with the reason. Other plugins may add parsers or converters for other formats.

## DRM-Protected Files

Shisho never imports a DRM-protected file of any format, such as an EPUB or PDF bought from a store or borrowed from a library, a KePub bought from the Kobo store and copied off a Kobo, or a Kindle book. Each one is named in the scan's job log; see [Troubleshooting](./troubleshooting.md#a-drm-protected-file-never-appears). A PDF protected only by a password is not DRM-protected: one that opens without a password but restricts printing or copying imports as usual (see [PDF Downloads](#pdf-downloads)), and one that needs a password to open can't be read, so the scan's job log reports it as a failed file instead.

## Download Filenames

A generated download is named `Author - Series 2 - Title.epub`, and an audiobook adds its narrator: `Author - Series 2 - Title (Narrator).m4b`. Series and volume numbers are padded to as many digits as the series' highest number has, such as `02` in a series of 12, so a series sorts in order by filename. A supplement is named after its book, followed by its own name, such as `Author - Series 2 - Title - Map.pdf`. A Kindle names its downloads from the link instead, as [eReader Browser](./ereader-browser.md) describes.

Accented letters become plain ones, so `Les Misérables` downloads as `Les Miserables`, and characters that are invalid in filenames are removed. A KePub's name also drops letters of other scripts, such as Japanese or Cyrillic, which other downloads keep. The book's metadata keeps every character.

## First Downloads

The first download of a CBZ, of a KePub converted from another file type, or of an EPUB made from a CBZ or KePub shows no size or progress, and an interrupted one starts over. The same goes for an MP3 or M4B audiobook of several files, and for an audiobook converted to M4B or MP3. An AZW3 converted from another file type shows its size, but its first download starts only once the whole file is built. Re-encoding audiobooks runs on up to one fewer CPU core than the server has, or two on a smaller server, and a conversion to M4B can use all of them by itself; limiting the container's CPUs lowers this. On a busy server an audiobook conversion, or an M4B whose files need re-encoding (see [Audiobooks of Several Files](#audiobooks-of-several-files)), can wait for others before its download starts. Later downloads of the same file show their size while it stays in the download cache.

## KePub

A KePub is the EPUB variant Kobo's own reader is built for. Shisho imports any file named `.kepub.epub`, or just `.kepub` as Calibre stores one, as a **KePub**, and every other `.epub` as an EPUB. A scan reads a KePub the same way it reads an EPUB. The file keeps its own extension on disk and when downloaded unmodified; a generated KePub download is always named `.kepub.epub`.

A KePub downloaded as KePub gets Shisho's current metadata, cover, and chapter edits and keeps its Kobo markup, so it still opens in Kobo's own reader. It can also be downloaded as a plain EPUB for readers that aren't Kobos; see [Conversions](#conversions).

## M4B and M4A

A single-file audiobook named `.m4a` is imported as an **M4B**, the same as one named `.m4b`: the two are the same format, and [Delivery Rules](#delivery-rules) send it under their M4B rule. The file keeps its `.m4a` extension on disk, but a generated download is named `.m4b`. **Download unmodified file** sends the `.m4a` as it is.

An audiobook split into several `.m4a` or `.m4b` files becomes one M4B audiobook; see [Audiobooks of Several Files](#audiobooks-of-several-files).

## MP3

`.mp3` files are imported as **MP3** audiobooks, either one file per book or [several](#audiobooks-of-several-files). A scan reads these fields from their ID3 tags:

- Title from the album tag, without the disc marker, such as "(Disc 01)", when a CD rip names each disc in its album tags. A book of one MP3 falls back to its title tag, and then to its folder's name.
- Authors from the artist tag, or the album artist tag when there is none.
- Narrators from the composer tag.
- Series, genre, tags, description, publisher, release date, and the link to the file's webpage as its URL, from the first file.
- Chapters, audio details, and the embedded cover.

A downloaded MP3 has its tags replaced with Shisho's metadata and chapters. Its audio is sent as it is on disk.

## Audiobooks of Several Files

An audiobook can be one audio file or several played in order, such as one MP3 per chapter, a CD rip, or an M4B split into parts. A scan joins a book's audio files into one audiobook file when they have the same file type and narrators, read from their tags or from `{Narrator}` in their names. It plays as one audiobook, with one listening position, one chapter list, and one set of bookmarks. M4B and MP3 files are never joined, and neither are two narrations in one directory, such as `Title {Alice}.m4b` and `Title {Bob}.m4b`, or a file you made a [supplement](./supplement-files.md).

The files play in order of their track number tags, or of disc and then track number when every file also has a disc number tag. When the tags leave the order unclear, such as when only some files have a disc number tag or two files share a number, they play in order of their folder and file names, with numbers compared by value, so `2 Chapter.mp3` comes before `10 Chapter.mp3`. Folders named for a disc, such as `CD1`, `Disc 2`, or `Disk 03`, belong to the book in the folder above them, so a CD rip stays one book. So does a folder with the book's title before the disc number, such as `The Hobbit (Disc 1)`, when the folder above it is named for that title too. In a folder named otherwise, such as the author's, each titled disc folder stays its own book, so two books' CD rips aren't joined:

```text
The Hobbit/
├── CD1/
│   ├── 01 An Unexpected Party.mp3
│   └── 02 Roast Mutton.mp3
└── CD2/
    ├── 01 Queer Lodgings.mp3
    └── 02 Flies and Spiders.mp3
```

Each file's embedded chapters become the audiobook's chapters. A file without any adds one chapter where it starts, named from its title tag, or else from its name without the extension and leading track number. When every file has the same title tag, such as the book's title on each part, their file names are used instead. A name that [file organization](./libraries.md#file-organization) gave, such as `The Hobbit {Andy Serkis} - 01.mp3`, gives chapters named `Track 1`, `Track 2`, and so on.

A download of an MP3 audiobook of several files is a zip of them, each carrying the book's metadata and its own chapters, and named in play order with the book's title, such as `01 - The Hobbit.mp3`. An M4B audiobook of several files downloads as one M4B joined with FFmpeg, which [the Docker image includes](./deployment-and-maintenance.md). Its audio is copied when the files share their encoding, and otherwise re-encoded, which takes longer (see [First Downloads](#first-downloads)). If you run Shisho outside the image, install `ffmpeg` on its `PATH`; without it, the M4B downloads as a zip of its unmodified files. **Download unmodified file** sends a zip of the files as they are on disk. OPDS apps and the eReader browser are never offered a zip and don't list a book that only has one, so download those audiobooks from the web app.

Every scan joins the files again from what is on disk. A file added beside them joins the audiobook, and one removed or replaced updates its file list, duration, and chapters. Listening positions and bookmarks keep their times, so after a file before them is removed, they point at later audio than before.

### Splitting, Combining, and Reordering

When a scan joins files that are really separate audiobooks, choose **Split into separate Files** from the audiobook's actions menu: each of its files becomes an audiobook of its own. Files that share an embedded title are named after their file names instead, such as `Tidewater - Part 2`; **Refresh all metadata** and **Reset to file metadata** bring the embedded title back. To join audiobooks the scan kept apart, such as parts tagged with different narrators, choose **Combine Files** from the book's actions menu, or **Combine with other Files** from one audiobook's actions menu, then pick the files of one file type and the order they play in. To combine parts the scan made separate books, such as `Part 1` and `Part 2` folders, first [merge the books](./managing-books-and-files.md#merging-books).

When an audiobook's files play in the wrong order, choose **Reorder Tracks** from its actions menu and put them in order. With [file organization](./libraries.md#file-organization) on, the files are renamed so their numbers follow the new order. Splitting, combining, and reordering all need Books Write.

Bookmarks, listening positions, reading sessions, and edited chapters move with the audio they belong to, and chapters you haven't edited are rebuilt for the new order. Later scans, including **Reset to file metadata**, keep what you split, combined, or reordered: a file added beside a split audiobook becomes another audiobook, and a combined or reordered audiobook that loses a file keeps the rest.

## MOBI and AZW3

Kindle files are imported as two file types: **MOBI** for `.mobi`, `.azw`, and `.prc` files, and **AZW3** for `.azw3` files. A file keeps its own extension on disk, but a generated download is named with its file type, so an `.azw` or `.prc` file downloads as `.mobi`.

A scan reads these fields from the file:

- Title
- Authors, with "Last, First" names such as `Doe, Jane` turned into `Jane Doe`
- Description, with HTML removed
- Publisher, using the imprint when the file has one
- Release date and language
- ISBN and ASIN identifiers
- Subjects, as genres, split on `;`
- The embedded cover
- The table of contents, as chapters with their nesting. A `.mobi` converted by Calibre without a KF8 book has no nested chapters.
- The [word count](#word-count)

Series, tags, and author roles have no place in these formats. Set them through [sidecar files](./sidecar-files.md), [metadata plugins](./plugins/overview.md), or your own edits.

Downloads write the same fields back with Shisho's current values: title, authors, description, publisher, release date, language, ISBN and ASIN, genres, and the cover, along with [chapter edits](./metadata.md#chapters). A field Shisho has no value for keeps the value already in the file, unless you [cleared it](./metadata.md#editing-and-identify). Series, tags, author roles, and narrators are not written. Every download is marked as a personal document, so a Kindle shows its cover but lists it under **Docs**, not **Books**. Some older files store text in an encoding that has no room for non-Latin scripts, and those characters are written as `?`.

[DRM-protected files](#drm-protected-files) are never imported. KFX, Topaz, and other Kindle formats that are not MOBI or AZW3 are skipped, even when they use the `.azw` extension.

## Word Count

EPUB, KePub, MOBI, and AZW3 files show how many words they hold wherever an audiobook shows its duration or a comic its pages: under the file's name, in its details, and as the words left beside your progress. Only the book's text in reading order is counted, and a scan counts it again when the file changes on disk.

Some files have no word count: a fixed-layout EPUB, a book that is mostly pictures, such as a comic or manga made into an EPUB, MOBI, or AZW3, and a file whose text Shisho can't read. The scan that finds an unreadable file names it in its job log.

## CBZ Page Images

Native CBZ parsing recognizes PNG, JPEG (`.jpg` and `.jpeg`), WebP, and GIF page images.

Pages are read in file name order, folder names included, with numbers compared by value: `page2.jpg` comes before `page10.jpg`, and `Chapter 2/` before `Chapter 10/`. macOS metadata such as `._page1.jpg` files and anything under `__MACOSX/` is not a page.

## CBZ Downloads

A downloaded CBZ holds the file's top-level chapters as folders named after them, with the pages before the first chapter at the top level. KOReader lists these folders as the comic's chapters, and scanning the download into Shisho finds the same chapters when there are two or more. When the chapter names would not sort in reading order, the folders are numbered, as in `1. Prologue`, and a scan leaves the numbers out of the chapter names. A comic with no chapters, or whose folders already match its chapters, keeps its own folder and page names. When you delete every chapter, the pages are written at the top level, named by page number.

A downloaded CBZ also carries the file's [Reading Direction](./metadata.md#reading-direction) in `ComicInfo.xml` (right to left as `Manga` set to `YesAndRightToLeft`), so a copy scanned into another library keeps it.

## PDF Bookmarks

Scanning a PDF turns its bookmarks into chapters, flattened into a single list. A bookmark that does not point at a page is skipped. Its nested bookmarks are still imported when they point at pages.

## PDF Downloads

A downloaded PDF keeps the original file's contents and adds Shisho's title, authors, description, tags, language, chapters, and [Reading Direction](./metadata.md#reading-direction), which PDF readers show. Because the original is kept as it is:

- The file can be slightly larger than the original.
- A PDF optimized for fast web viewing (linearized) loses that optimization, so a browser may need the whole file before it shows the first page.
- A digital signature still verifies, but PDF readers report the document as changed after signing, and a certified PDF that permits no changes is shown as altered.

A permission-restricted PDF, one that opens without a password but limits actions such as printing or copying, keeps its original encryption and permissions. A PDF that needs a password to open, or whose internal structure Shisho cannot read, can't get Shisho's metadata, so its downloads [fall back to the unmodified file](#capability-matrix).

## Conversions

A file can be downloaded as its own file type or converted to another while the download is sent. The file in your library is not changed. These conversions exist:

| From | To | Result |
|------|----|--------|
| **EPUB** | **KePub** | A Kobo-optimized EPUB with the book's metadata, named `.kepub.epub` |
| **CBZ** | **KePub** | A fixed-layout KePub with one page per image, named `.kepub.epub` |
| **CBZ** | **EPUB** | A fixed-layout EPUB 3 with one page per image, for readers that open EPUB but not CBZ |
| **KePub** | **EPUB** | A plain EPUB with the book's metadata and the Kobo markup removed, for readers that aren't Kobos |
| **AZW3** | **EPUB** | An EPUB 3 with the book's metadata, for readers that open EPUB but not Kindle files |
| **MOBI** | **EPUB** | The same |
| **EPUB** | **AZW3** | A Kindle book (KF8) with the book's metadata, for Kindles and the Kindle apps |
| **MP3** | **M4B** | One M4B of all the book's files, with its metadata, cover, and chapters, for players that handle M4B better than MP3 |
| **M4B** | **MP3** | One MP3 of all the book's files, with its metadata, cover, and chapters, for players that don't open M4B |

Conversions chain, so an AZW3 or MOBI also reaches KePub through EPUB, and a KePub, CBZ, or MOBI reaches AZW3 through EPUB. PDF files download only as themselves.

The audiobook conversions re-encode the audio with FFmpeg, which [the Docker image includes](./deployment-and-maintenance.md). If you run Shisho outside the image, install `ffmpeg` on its `PATH`; without it, they aren't offered and no Delivery Rule can name them.

What each conversion keeps:

- **AZW3 or MOBI to EPUB** keeps the text, images, stylesheets, embedded fonts, internal links, and table of contents. A file that cannot be converted, such as a damaged one, fails with an error instead of sending a broken EPUB.
- **EPUB to AZW3** keeps the text, images, stylesheets, cover, table of contents, footnotes and other internal links, TrueType and OpenType fonts, a right-to-left direction, and a writing mode such as vertical Japanese text. Kindles show no WOFF fonts, so text in a WOFF font uses the Kindle's own font. It carries the metadata a [MOBI or AZW3 download](#mobi-and-azw3) writes, except the ASIN. A comic converted from CBZ becomes a fixed-layout AZW3 that shows one whole page per screen.
- **KePub to EPUB** keeps the text, images, and internal links.
- **MP3 to M4B** keeps the channels and sample rate, at a bitrate close to the source's. **M4B to MP3** picks the standard MP3 bitrate nearest the source's, up to 192 kbps.
- **CBZ to EPUB or KePub** keeps every page in reading order, uses the file's cover page as its cover, lists its chapters in the table of contents, and runs right to left when the file's [Reading Direction](./metadata.md#reading-direction) does. Pages are resized to fit an e-reader screen, and PNG pages become JPEG.

In the web app, the **Download as** menu beside each file's download button lists every file type the file can become, and the button itself follows your [Delivery Rules](#delivery-rules). [Share Links](./sharing.md#what-recipients-see) offer the same menu. See [Kobo Sync](./kobo-sync.md), [eReader Browser](./ereader-browser.md), and [OPDS Catalog](./opds.md) for the file types each device receives.

## Delivery Rules

Delivery Rules decide which file type the web app's download button sends and what the [OPDS catalog](./opds.md) offers when you sign in with your account password. Edit your default rules under **Preferences > Delivery Rules**. Each [Device](./users-and-permissions.md#delivery-rules-of-a-device) follows your default, follows its type's preset, or has its own list, which decides what its eReader browser and OPDS catalog offer and what [Kobo Sync](./kobo-sync.md#what-syncs) sends.

The rules are an ordered list with at most one rule per file type, each naming what to send that type as: itself, or a type a [conversion](#conversions) reaches, such as CBZ as EPUB. Each book delivers every file of the highest-listed file type it has, so two EPUB editions both appear. Ebooks and audiobooks are decided separately, so a book with an EPUB and an M4B delivers both when both have a rule.

Until you edit them, your rules follow Shisho's defaults, which send every file type as itself, preferring EPUB, then KePub, AZW3, MOBI, CBZ, PDF, M4B, and MP3, so a book with an EPUB and a PDF offers only the EPUB over OPDS. Once you save a change, the list is your own and later changes to Shisho's defaults don't affect it. **Reset to Shisho's defaults** makes it follow them again.

A file type with no rule is left out of OPDS and the eReader browser, along with books, series, and authors that have nothing left to offer. The web app's download button still sends such a file as itself, and its **Download as** menu offers every file type.

## Audiobook Browser Compatibility

Most M4B files use AAC-LC or HE-AAC, which play in every current browser. Two other encodings play through Shisho's direct audio stream only in Safari and iOS browsers:

- **xHE-AAC**: Firefox cannot play it, and Chrome does not support it in this progressive-streaming setup.
- **ALAC (Apple Lossless)**: Chrome and Firefox cannot play it.

In a browser that cannot play the file, the player shows a warning naming the codec. If broad browser playback matters, encode audiobooks as AAC-LC or HE-AAC.
