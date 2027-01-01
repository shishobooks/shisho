# Supplement Files

Supplement files are additional files associated with a book, such as companion guides, liner notes, maps, artwork, and errata. Shisho discovers them during [library scans](./libraries.md).

## Main Files and Supplements

Shisho's native main-file formats are EPUB, KePub, AZW3, MOBI, CBZ, M4B (`.m4b` and `.m4a`), MP3, and PDF. CBR is not native, but the CBR Converter [plugin](./plugins/overview.md) converts each CBR to a CBZ that becomes a main file, and the CBR stays on disk unless you have Shisho [delete originals after converting](./plugins/overview.md#delete-originals-after-converting) (see [Supported Formats](./supported-formats.md#capability-matrix)). Files that are not recognized as main files can be linked to a nearby book as supplements.

A supplement is labeled with its current filename, including the extension, unless you give it a display name in its edit dialog. Shisho does not extract embedded book or file metadata from supplements.

## Directory-Based Discovery

For a book stored in its own directory, Shisho recursively links eligible non-main files anywhere below that book directory:

```text
[Author] Book Title/
├── book.epub
├── companion-guide.txt
├── notes.txt
└── extras/
    ├── map.jpg
    └── appendix.txt
```

All four files other than `book.epub` are candidates for supplement discovery.

:::warning
Directory grouping is intentionally broad. If one directory contains unrelated books or general-purpose files, those files may all be attached to the same book. Keep each directory limited to one logical book and its extras.
:::

## Root-Level Discovery

For a main file stored directly at a configured library root, Shisho checks files in that same root. A candidate matches when its basename is equal to, or starts with, the main file's basename.

```text
library/
├── My Book.m4b
├── My Book.pdf
├── My Book - Notes.txt
├── My Booklet.jpg
└── Other Book.txt
```

`My Book - Notes.txt` and `My Booklet.jpg` match the `My Book.m4b` prefix and become supplements. `Other Book.txt` does not match, and `My Book.pdf` stays a main file. Prefix matching is literal, so `My Booklet.jpg` matching `My Book` may not be what you want: use distinctive main filenames or put the book in its own directory if similarly named files should remain separate.

## Exclusions

Discovery skips:

- Native main-file extensions and files already tracked by Shisho as main files.
- Shisho cover files and [Sidecar Metadata Files](./sidecar-files.md).
- Files matching `supplement_exclude_patterns`.

The default exclusion patterns cover hidden files and common operating-system files. Configure exceptions and additional globs in [Configuration](./configuration.md#supplement-discovery) instead of relying on repeated manual demotion. Exclusion only skips a file during discovery; it never deletes it. See [Empty Directory Cleanup](./configuration.md#empty-directory-cleanup) for the files Shisho does remove with an empty directory.

## PDF Auto-Demotion

A newly created PDF is automatically imported as a supplement only when all of these conditions are true:

1. It is part of a directory-based book, not a file at a configured library root.
2. Its basename is an exact, case-insensitive match for a configured `pdf_supplement_filenames` value.
3. The same book directory already has a Shisho book or contains a non-PDF main file.

For example, `Supplement.pdf` can be auto-demoted beside `Book.epub` when `supplement` is configured. `My Supplement.pdf` is not an exact match for `supplement`.

The rule runs only when the PDF is first created in Shisho. Existing PDFs are not reclassified by later scans.

## Removed Supplement Files

When a supplement's file is deleted from disk, the [library monitor](./libraries.md#automatic-and-manual-scans) or the next full scan removes it from the book; the book and its other files stay. A file Shisho cannot check, for example because of a permission error, is kept and the scan logs a warning.

A supplement renamed while Shisho was not watching, or moved along with its book folder, is linked again at its new path as a new file, so a display name you gave it is lost.

## Managing Supplements

Changing file roles requires the Books Write permission and access to the book's library. See [Users and Permissions](./users-and-permissions.md).

:::warning
Demoting a main file clears its extracted format metadata, including its cover and chapters, but does not delete the media file from disk. Verify that the metadata can be recovered from the source or a backup before demoting. Leave the file as main if you only need to download it normally.
:::

You can:

- Download a supplement. A display name you gave it is also used in the download's name.
- Promote a supported supplement to a main file. In the file's **Edit File** dialog, set **File Role** to **Main File** and select **Save Changes**. Promotion triggers metadata extraction for that format.
- Demote a main file to a supplement. Set **File Role** to **Supplement**, then select **Save Changes** twice to confirm.

Supplements are excluded from Kobo Sync, normal bulk-download selection, and other surfaces that distribute main reading files, even when the supplement is an EPUB, CBZ, PDF, or another main-file format.

## Troubleshooting

### A File Was Not Discovered

**Symptom:** An expected supplement does not appear on the book.

**Likely cause:** It is outside the book directory, its root-level basename does not match, an exclusion pattern matched it, or Shisho already treats it as a main file.

**Verify:** Compare its location and basename with the discovery rules above, then review `supplement_exclude_patterns` and its current file role.

**Fix:** Move or rename the file to match the intended book, adjust the exclusion configuration if appropriate, and rescan.

### An Unrelated File Was Attached

**Symptom:** A book shows a supplement that belongs elsewhere.

**Likely cause:** The book directory contains unrelated files or a root-level filename shares a broad prefix.

**Verify:** Check the candidate's directory and compare its basename with the main file's basename.

**Fix:** Separate books into distinct directories or rename root-level files to avoid the shared prefix, then rescan.

### A PDF Has the Wrong Role

**Symptom:** A companion PDF stayed main, or a new PDF became a supplement unexpectedly.

**Likely cause:** Auto-demotion depends on creation time, directory placement, an exact configured basename, and an appropriate sibling.

**Verify:** Check whether the PDF was newly created in a directory-based book, then compare its exact basename with `pdf_supplement_filenames` and inspect the other recognized files in that directory tree.

**Fix:** Promote or demote the file manually for the current book. Adjust `pdf_supplement_filenames` only if the automatic rule should change for future files. See [Libraries, Scanning, and File Organization](./libraries.md), [Configuration](./configuration.md), and [Troubleshooting](./troubleshooting.md).
