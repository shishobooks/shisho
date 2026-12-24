# Libraries, Scanning, and File Organization

A library connects Shisho to one or more directories that contain your media. This page explains how paths, scans, organization, and file move detection work.

## Creating a Library

Go to **Administration > Libraries**, then select **Add Library**. Choose a name, cover aspect ratio, and one or more paths.

Paths must be visible from inside the Shisho container. A host path such as `/mnt/books` is not usable unless it is mounted into the container, and the library path must use the container side of that mount. Shisho also needs suitable read and write permissions if file organization is enabled.

A path may be a symbolic link to a directory. A path entered twice in one library is saved once.

Saving a library queues a global scan of all libraries, unless a scan is already pending or running. Books appear in the gallery as the scan imports them. If your role has Jobs Read, the scan's log is under **Administration > Jobs**.

### Cover Aspect Ratio

**Cover Display Aspect Ratio** controls gallery covers and which cover Shisho prefers for books with both ebook and audiobook editions:

- **Book Cover (2:3)** prefers an ebook cover and always displays it in a 2:3 frame. If only an audiobook cover is available, it uses that cover in the same 2:3 frame.
- **Audiobook Cover (1:1)** prefers an audiobook cover and always displays it in a square frame. If only an ebook cover is available, it uses that cover in the same square frame.
- The two fallback modes use the preferred cover type when available, but adopt the available cover's native frame shape when falling back to the other type.

### Tag Namespaces

A library's settings can also list tag namespaces, which group tags such as `Circle: Moon Factory` under their own tabs and rows. See [Tag Namespaces](./metadata.md#tag-namespaces).

## Directory Grouping

Shisho works best when each book has its own directory. Supported main files in that directory, such as an EPUB and an M4B edition, can be grouped as one book. Files directly in a library path that share a name apart from the extension, such as `Story.epub` and `Story.pdf`, are grouped as one book the same way. Files discovered beside the main files may be tracked as [supplements](./supplement-files.md).

A simple unmanaged layout is:

```text
/library/
├── Project Hail Mary/
│   ├── Project Hail Mary.epub
│   └── Project Hail Mary.m4b
└── The Martian/
    └── The Martian.epub
```

Keep unrelated books in separate directories when you manage the layout yourself. A book's audio files, including those in disc folders such as `CD1`, can make up one audiobook; see [Audiobooks of Several Files](./supported-formats.md#audiobooks-of-several-files).

## File Organization

The per-library **Organize file structure during scans** setting is on by default for new libraries. When enabled, Shisho can move and rename media into its standardized author and title layout during scans and after metadata changes, identification, file moves, or book merges. Associated covers and file sidecars move with their media files.

An audiobook is named with its narrators, such as `The Hobbit {Andy Serkis}.mp3`. An [audiobook of several files](./supported-formats.md#audiobooks-of-several-files) numbers each file in play order, such as `The Hobbit {Andy Serkis} - 01.mp3`, all directly in the book's folder: disc folders such as `CD1` are emptied and removed. Its cover and file sidecar are named after its first file.

If another file already uses the organized name, either on disk or in Shisho's records, Shisho adds a number instead of replacing it, such as `Beach Read (1).epub`. If Shisho moves a file but cannot save its new location, it moves the file back to where it was, so the library keeps matching the files on disk.

:::danger[This Setting Changes Files on Disk]
File organization is not only a display preference. Shisho can rename files, create directories, and move content. Confirm the library paths and container permissions, and keep a backup before enabling it for an existing collection.
:::

Turn organization off if another application or your own process controls the directory layout. Shisho can still group and manage records, but actions such as moving a file between existing books change its grouping in Shisho rather than relocating it on disk.

See [Managing Books and Files](./managing-books-and-files.md) before deleting, moving, or merging content.

## Automatic and Manual Scans

Shisho discovers and reconciles content in three ways:

- **Scheduled scans:** `sync_interval_minutes` controls the global schedule and defaults to 60 minutes. Set it to `0` to disable scheduled scans.
- **Filesystem monitor:** `library_monitor_enabled` is enabled by default. It watches library paths and performs targeted rescans after changes settle. The default `library_monitor_delay_seconds` of 60 seconds acts as a debounce, so each new event restarts the wait. Some network filesystems do not provide reliable filesystem events, so scheduled or manual scans remain important.
- **Manual scans:** A user whose role has Jobs Read and Jobs Write, and who has access to every library, can open **Administration > Jobs** and select **Trigger Scan** for an immediate full reconciliation. The scan runs as a background job, and Jobs Read alone is enough to monitor its progress and errors. See [Users and Permissions](./users-and-permissions.md).

The same two permissions let you start a library scan with the resync button beside the library picker in the top navigation.

See [Configuration](./configuration.md) for the server settings behind the schedule and monitor.

## Scanning a Library for New Metadata

A normal scan reads only the files that are new or have changed on disk since the last scan. A metadata plugin installed later therefore never reaches the books you already have. To run your metadata plugins on every book in a library, open the library, select **Library actions** (**⋯**) next to **Select**, and choose **Scan for new metadata**. It needs Jobs Read and Jobs Write, the same as the resync button.

This scan runs **Scan for new metadata** on every main file in the library, including files that haven't changed. On a large library it takes a while, and each enabled metadata plugin calls its service for every book it applies to. It follows the same rules as running **Scan for new metadata** on a single book: plugins fill in empty fields and replace values that came from the files themselves. Manual edits are kept, and so are values another plugin already set (including ones you applied in Identify) and values from [sidecar files](./sidecar-files.md) you carried over from another library or edited by hand. It never refreshes or resets metadata. See [Metadata](./metadata.md#normal-scans-refresh-and-reset).

When you install a metadata enricher from **Administration > Plugins** while any library has books, and your role has Jobs Read and Jobs Write, Shisho offers to enrich your existing books and says how many there are. **Enrich books** starts this scan across every library with only the new plugin. It runs on every book you already have, even when it's last in the plugin order, and your other plugins don't run on those books again. It follows the same rules, so it fills in empty fields and replaces details that came from the files, and keeps manual edits and values your other plugins set. Books the scan finds for the first time get every plugin, as in any scan. In a library where the new plugin runs only when identifying, or not at all, it does nothing. If you choose **Not now**, you can run the scan later from each library's actions menu, which runs every plugin.

## Scan Outcomes

A scan walks every configured library path and updates Shisho to reflect supported files that were added, changed, moved, or removed. It extracts available metadata and covers, applies the configured metadata priority, discovers supplements, and may organize files when organization is enabled.

When a scan finds that a file was removed, it also deletes that file's cover and [sidecar](./sidecar-files.md), and the book's sidecar when the book is removed too, so a file given the same name after that scan doesn't pick up the old file's edits.

A normal scan preserves higher-priority values, including manual edits. Use the refresh and reset choices only when you intentionally want to replace metadata. See [Metadata](./metadata.md#normal-scans-refresh-and-reset).

Review the job log when a scan finishes with warnings. Common causes include unreadable files, unsupported or damaged files, plugin failures, and files changing while the scan is running.

A scan skips a whole library, leaving its books as they were rather than treating its files as removed, when one of its paths does not exist or a folder inside it cannot be read. The other libraries are still scanned. The scan job then fails, and its log under **Administration > Jobs** names each library and path it skipped. A path that exists but is empty is scanned as empty, so a drive that is not mounted but leaves an empty mount point behind looks like every file was removed. Make sure library storage is mounted before a scan runs.

## File Identity and Move Detection

Shisho uses a SHA-256 content fingerprint to recognize a tracked file after a rename or move. When a match is found, Shisho keeps the existing file and book identity, including your edits, instead of importing a duplicate.

Move detection requires all of the following:

- The existing file already has a SHA-256 fingerprint.
- The old stored path no longer exists.
- The new file is in the same library and has the same supported file type.
- The file contents are byte-for-byte unchanged.

If Shisho was offline during a move, the next full scan performs the same reconciliation for main files. Offline reconciliation does not match supplement moves: the scan removes the supplement at its old path and discovers it again at the new one. See [Supplement Files](./supplement-files.md#removed-supplement-files). A move that also rewrites or retags the file changes its fingerprint, so Shisho treats it as a removed file and a new import.

Fingerprint generation runs as a background hash-generation job after discovery. Before renaming or moving many files outside Shisho, wait for that job to finish under **Administration > Jobs**. This matters most after a first scan.

## Deleting a Library

:::danger[Library Deletion Cannot Be Undone]
Deleting a library permanently removes its metadata, settings, access grants, and other Shisho records. Its media, covers, and sidecars remain on disk, but recovering the removed Shisho state requires restoring a database backup. Back up `/config` and verify the selected library before continuing.
:::

Wait for active scans to finish before deleting a library. At the bottom of the library settings page, **Delete library** removes the library and its Shisho records, and that library's pending and in-progress jobs are marked failed. Unlike deleting a book or file, it leaves the media on disk. Type the library name to confirm only after checking that you selected the intended library.

See [Users and Permissions](./users-and-permissions.md) for library management permissions.
