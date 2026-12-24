# Metadata

Shisho combines metadata from file paths, embedded file data, plugins, sidecars, and your edits. Books hold shared descriptive metadata, while files hold edition-specific details.

## Books and Files

A **book** groups one or more main files. Its shared fields include title, sort title, subtitle, description, authors, series, genres, and tags.

A **file** represents a particular EPUB, KePub, AZW3, MOBI, CBZ, M4B, MP3, or PDF edition. File fields include display name, narrators, publisher, release date, language, URL, identifiers, chapters, abridged status, and, for CBZ and PDF files, [Reading Direction](#reading-direction). [Supplements](./supplement-files.md) belong to a book but are excluded from metadata review and most main-file behavior.

### Preferred Covers

When a book has multiple main files in the same cover category, edit a file and select **Preferred ebook cover** or **Preferred audiobook cover**. The chosen file must have a cover. Without a preferred ebook file, Shisho uses an EPUB's cover when the book has one.

### Reading Direction

CBZ and PDF files have a **Reading Direction**: **Left to right**, or **Right to left** as most manga run. A scan reads it from the file when the file says:

- A CBZ is right to left when its `ComicInfo.xml` has `Manga` set to `YesAndRightToLeft`, and left to right when `Manga` is `Yes` or `No`.
- A PDF is right to left when its viewer preferences set `Direction` to `R2L`, and left to right when they set `L2R`.

Any other file reads left to right until you edit it and choose a **Reading Direction**. A direction you choose is kept through later scans. The [comic and PDF reader](./reading-and-playback.md#cbz-and-pdf-readers) turns pages in this direction, and [CBZ](./supported-formats.md#cbz-downloads) and [PDF](./supported-formats.md#pdf-downloads) downloads and a CBZ's [conversions](./supported-formats.md#conversions) carry it.

## People and Roles

A person can appear as an author or narrator. CBZ creators can also have roles such as writer, penciller, inker, colorist, letterer, cover artist, editor, or translator. Renaming the person updates every place that uses that shared record.

People and series support sort names. Shisho generates them automatically, but a manual sort name stays in effect until you clear it.

## Series and Ranges

A book can belong to multiple series. Series positions may be integers, decimals such as `1.5`, or contiguous omnibus ranges such as `1-3`. Some export targets only support one numeric position, so they use the range start.

For CBZ books, a series position may also be marked as a volume or chapter. Edit the advanced settings on a series row to manage range and unit values.

## Genres, Tags, and Publishers

Genres and tags categorize books. Publishers belong to files, so different editions can have different publishers. Publishers can be arranged in a manually curated parent and child hierarchy for imprints and related organizations.

### Tag Namespaces

A library can group tags that share a prefix, such as the circle a doujin came from or the magazine a chapter ran in. List the prefixes under **Tag Namespaces** in the library's **Settings**, which requires Libraries Write. With **Circle** listed, a tag named `Circle: Moon Factory` or `Circle:Moon Factory` belongs to the Circle namespace and shows as **Moon Factory**.

The **Tags** page, the tag picker in **Filter**, the book page, and the [Shisho app](./shisho-app.md#browsing-and-searching-offline) then group tags by namespace.

Namespaces only change how tags are displayed. Tag names stay as they are in Shisho, in sidecars, and in file metadata, so adding, renaming, or removing a namespace changes no tags.

## Identifiers

Identifiers belong to files. A file can have one value for each identifier type, including ISBN-10, ISBN-13, ASIN, UUID, Goodreads, Google, and types added by plugins.

During a scan, identifiers from the plugin result the scan uses and identifiers embedded in the file are combined by type. When both supply the same type, the plugin's value is kept. Manual and sidecar identifiers are left alone.

## Aliases and Resource Merges

People, series, genres, tags, and publishers can have aliases. Name lookups use aliases to resolve variants to one canonical resource. Renaming a resource keeps its old name as an alias by default. Keep it when your files still use the old name: without it, **Scan for new metadata** finds no resource by that name, creates a separate one, and moves those books to it, and the renamed resource is removed once it has no books left. The rename dialog warns when you remove it.

Merging these resources moves their relationships to the target, adds the source name and aliases to the target, and removes the source resource. Both resources must be in the same library. When a book is in both series of a series merge, it keeps the target's series number, or takes the source's number when the target has none. Renaming a genre, tag, or publisher to the name of another one merges the two. Renaming a series or person to the name of another one is rejected instead; merge them to combine them. This is different from [merging books](./managing-books-and-files.md#merging-books), which keeps the target book metadata and moves source files without combining source book metadata.

## Deleting Resources

:::warning[Deleting a Genre or Tag in Use]
Deleting a genre or tag removes it from every book that has it, and the delete cannot be undone. Those books keep their other genres and tags, and the field counts as a manual edit from then on. Files and sidecars on disk are not changed. Check the book count in the confirmation first. To keep those books grouped under another genre or tag instead, [merge](#aliases-and-resource-merges) it into that one.
:::

On a person, series, or publisher page, **Delete** appears only when nothing uses that resource. A person must have no authored books and no narrated files. A series must have no books. A publisher must have no files, including files of any publisher below it in the hierarchy. To take one of these out of your library while it is still in use, [merge](#aliases-and-resource-merges) it into another one instead.

Each field a delete changes counts as a manual edit, so a normal scan does not add the resource back, even when a sidecar, a plugin, or the file's embedded metadata still names it. **Refresh all metadata**, **Reset to file metadata**, and the rescan [library monitoring](./configuration.md#library-monitor) runs when a file changes on disk can fill the field again, and importing a new file that names the resource creates it again. A child of a deleted publisher keeps its files and moves to the top of the hierarchy.

## Editing and Identify

:::warning[Identify Can Move Files]
When **Organize file structure during scans** is enabled, applying path-affecting fields can rename or move media files. These path changes are not automatically reversible. Back up the media and verify the selected library before applying changes, or turn off organization under **Administration > Libraries** first if you need to preserve the current layout.
:::

Use **Edit** on a book or file for direct changes. Use **Identify** to search configured metadata plugins, compare proposed book and file values, and choose which fields to apply. Review every checked field when identifying a second edition because shared book metadata may differ between editions.

To replace a file's cover in **Edit File**, choose **Upload cover**, paste a copied image anywhere in the dialog, or choose **From URL** and enter the URL of a JPEG, PNG, or WebP image. When Shisho is served over HTTPS, a **Paste image** button also reads the image from your clipboard. CBZ and PDF files take their cover from a page instead, chosen with **Select page**. Your browser loads an image URL first, so an image on your own network works as long as its site allows other sites to load it. When your browser can't load it, the Shisho server downloads it, but refuses private and local network addresses and doesn't use proxy settings such as `HTTPS_PROXY`. An image at a URL can be at most 10 MB, and no cover can be over 25 megapixels.

What you apply in Identify decides how later scans treat each value:

- **A proposed value applied unchanged** counts as plugin metadata. A normal scan keeps it even when a plugin's automatic search later finds something different, so a match you corrected in Identify stays corrected. **Refresh all metadata** or identifying again can replace it.
- **A proposed value changed before applying** counts as a manual edit, which normal scans protect, the same as a change made through **Edit**. For **Authors**, **Series**, **Genres**, **Tags**, **Narrators**, and **Identifiers**, adding, removing, or changing any entry, or reordering authors or narrators, makes the whole list a manual edit.
- **A value that already matches what is saved** changes nothing.

The proposed **Identifiers** are the result's, plus the file's own of every type the result doesn't have. When you are fixing a wrong match, remove any kept identifier that belongs to the other book before applying, or later searches may find that book again.

If the proposed cover can't be downloaded, extracted, or decoded, the current cover stays, the other checked fields are still applied, and a warning says the cover was skipped.

Changing **Title** through Identify also regenerates the sort title, unless you set the sort title yourself in **Edit**.

See [Metadata Source Priority](#metadata-source-priority) for how sources are ranked during a scan.

:::warning[Clearing Metadata]
Clearing a checked field removes that value or relationship from the book or file and rewrites its sidecar metadata. It does not delete the media file or shared people, genre, tag, series, or publisher records. Before applying, verify every checked row and back up the database and sidecars if the current metadata matters. You can restore a value by editing it, identifying again, or using **Refresh all metadata**, but a custom value may not be recoverable. Leave a field unchecked to preserve it.
:::

If you check a field and remove its value, applying the result clears that metadata, including lists such as authors, genres, narrators, and identifiers. Title is required and cannot be cleared. A cleared field counts as a manual edit, so a normal scan leaves it empty even when a plugin's automatic search finds the same match again. A cleared field is also left out of downloads and conversions, even when the file on disk still has its own value, except that an EPUB keeps the one identifier every EPUB needs. **Refresh all metadata** and **Reset to file metadata** can fill it again. With file organization enabled, clearing authors or narrators also updates their names in the folder or filename.

## Metadata Source Priority

During a normal scan, Shisho resolves conflicting values in this order:

1. Manual edits
2. [Sidecar Files](./sidecar-files.md)
3. Plugin metadata
4. Embedded file metadata
5. Filepath-derived values

Manual values are protected during normal scans. They are not permanently immutable: **Refresh all metadata** and **Reset to file metadata** can overwrite or remove them.

Plugin metadata comes from one result per file. Every metadata plugin that runs for new files searches, and the scan uses the result **Identify** would list first: the highest confidence among results that meet their plugin's [confidence threshold](./plugins/overview.md#configure-a-plugin), with ties going to the plugin order. Fields that result doesn't have keep the file's own values; details only another plugin had are not used. To take fields from a second plugin, apply its result in **Identify**. **Identify** also marks the results a scan skips for falling below their threshold, which you can still apply there. The scan's job log names the plugin used for each file and its score, and warns when results came back but none met its threshold, so you know which books to identify yourself.

Two refinements apply during normal scans:

- **A sidecar outranks plugins only where it differs from what Shisho has saved**, such as a sidecar from another library or one you edited on disk. Shisho writes sidecars itself after every scan and edit, so a sidecar value that matches the saved one does not block a plugin.
- **A plugin value is not replaced by another plugin value.** A scan fills empty fields and replaces values that came from the file or its path, but keeps a value already set by a plugin, including one you applied in Identify. A cover you uploaded or chose also stays, while a cover from the file can be upgraded to a larger plugin cover. **Refresh all metadata** replaces plugin values.

When a book has more than one main file, such as an EPUB and a PDF, the book's first main file supplies its title, subtitle, description, authors, series, genres, and tags from embedded metadata. A file moved or merged into the book later doesn't take over. During a normal scan, the other files only fill those fields when they are empty or came from the filepath. Refreshing another file, including the automatic refresh when its contents change on disk, applies its values until the supplying file is scanned again. To keep a value from another file, edit the field.

## Normal Scans, Refresh, and Reset

The rescan choices have intentionally different effects:

- **Scan for new metadata** respects source priority and protects manual values from lower-priority sources. To run it on every book in a library at once, for example after installing a metadata plugin, see [Scanning a Library for New Metadata](./libraries.md#scanning-a-library-for-new-metadata).
- **Refresh all metadata** bypasses source priority, can overwrite manual values, rebuilds metadata from current sources, and runs plugins again.
- **Reset to file metadata** clears existing values, including manual values, then rebuilds metadata from the file without plugin enrichment. Missing title and author data can fall back to the filepath.

Use refresh or reset only after reviewing what will be replaced. Keep sidecars and a backup if the current metadata matters.

## Reviewing Metadata

Review status is tracked per main file. A book is **Reviewed** only when all of its main files are reviewed; if any main file needs review, the book appears under **Needs review**. Supplements do not affect the result.

Automatic review checks the fields configured under **Administration > Review Criteria**. Defaults require authors, description, cover, and genres for every main file, plus narrators for audiobook files. Adding a missing required value can mark the file reviewed, and removing one can return it to needs review. Admins can change the required fields and recompute review status there.

To set review status by hand, check or uncheck **Reviewed** under **Review** in **Edit**. A manual choice overrides automatic calculation and stays until it is cleared, even if metadata or review criteria later change. To clear it, select **Use automatic**, then save. On a book, this clears the override on every main file.

Use the gallery's **Review status** filter to work through the queue.

## Chapters

A file's page lists the chapters a scan found under **Chapters**, and a user whose role has Books Write can choose **Edit chapters** to change them. EPUB, KePub, MOBI, and AZW3 chapters can be renamed and deleted, but not added or reordered. Deleting a chapter also deletes the chapters nested under it. In an EPUB or KePub, **Save** stays disabled while a heading, such as a part title, has no chapters left under it; delete the heading too.

Edited EPUB, KePub, MOBI, and AZW3 chapters appear in the web reader's table of contents and in downloads of the file, including EPUB and KePub conversions. The exception is a `.mobi` holding only an older Mobipocket book, whose web reader shows the table of contents printed in its text. A download keeps the book's original table of contents when every chapter is deleted or the chapters no longer match it. A table of contents printed as a page inside the book's text is left as written. The file on disk is not changed.

CBZ chapters are written into generated CBZ downloads as folders of pages; see [CBZ Downloads](./supported-formats.md#cbz-downloads).

Edited M4B and MP3 chapters are written into downloads of the audiobook.

When you delete every chapter of an M4B, MP3, CBZ, or PDF, its download has none, even if the file on disk has its own.

## Fetch Chapters from Audible

For an M4B or MP3 file, a user whose role has Books Write can choose **Fetch from Audible** above the file's chapters, which opens chapter editing with the fetch dialog. Enter an ASIN if the file has none. Shisho sends the ASIN to [Audnexus](https://audnex.us), an external service that provides Audible chapter data.

The dialog compares the Audible runtime and chapter count with the local file. It can account for a removed Audible intro, but you should verify the detected offset. A substantial duration difference often indicates a different edition, and imported timestamps may not align.

Choose one of these staged changes:

- **Apply titles only** keeps local timestamps and is available only when chapter counts match.
- **Apply titles + timestamps** replaces both using the fetched data and selected intro-offset setting.

Fetched chapters remain staged until you click **Save** in the chapter editor. Spot-check playback before saving, or cancel to discard the staged changes.

Audnexus can be unavailable, rate-limited, or time out. After correcting the ASIN or waiting for the service, use **Retry**.

## Chapters from a Table of Contents Page

For a CBZ or PDF file, a user whose role has Books Write can choose **Use table of contents page** above the file's chapters to build the chapter list from the book's own table of contents page, the printed page that lists its chapters and the pages they start on.

1. Pick the table of contents page. Choose **Read this page**, or, when art surrounds the chapter list, drag a box around the list and choose **Read this area**.
2. Review the rows against the thumbnail beside each, which shows the page that chapter would start on.
3. Choose **Apply**, then **Save** in the chapter editor. Nothing is saved until then. Saved chapters count as manual edits, so a later scan keeps them.

When the table of contents runs over several pages, choose **Add next page** to read the following page as well.

A PDF whose pages hold their text is read by your Shisho server, in any language. Every CBZ and every scanned PDF is read by text recognition in your browser, which works without internet access and needs Safari 16.4, Chrome 91, Firefox 89, or later. Recognition reads English only, and a file with no language set is read as English. In an older browser, **Use table of contents page** is disabled for files in English or with no language set. For a CBZ or scanned PDF in another language, or a page recognition finds no text on, the rows open empty beside the page for you to type in.

### Where Rows Start

The page numbers a table of contents prints rarely match the file's pages, because covers and front matter take up pages too. Each row starts on its printed page plus a **Page offset**. When the thumbnails don't show the chapters' title pages, change the **Page offset**, which moves every row.

When a PDF has page labels, which number pages the way the book does (such as i, ii, iii, then 1, 2, 3) and which your PDF reader shows as page numbers, a row whose printed page is a label starts on that page exactly.

You can also select a row's thumbnail and pick its real start page. On the first checked row, every row moves. On a later row, that row and every row after it move, which fixes the drift an unnumbered insert causes partway through a book.

### Editing the Rows

The rows start with a **Table of Contents** row and, unless the table of contents is the file's first page, a **Cover** row on the first page, so every page is in a chapter. Uncheck or remove them to leave them out.

A title printed entirely in capitals is shown in title case unless you check **Keep original capitalization**. Fix a misread title or page number in its row, and use **Add row** for a chapter recognition missed. The page beside the rows outlines each line read from it, so a line with no outline was missed.

Rows that need a look, such as a line with no page number or a page number lower than the row before it, are flagged. Rows with no page number or a Roman numeral page start unchecked. **Apply** stays disabled while a checked row has no start page or would start outside the file.
