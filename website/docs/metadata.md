# Metadata

Shisho combines metadata from file paths, embedded file data, plugins, sidecars, and your edits. Books hold shared descriptive metadata, while files hold edition-specific details.

## Books and Files

A **book** groups one or more main files. Its shared fields include title, sort title, subtitle, description, authors, series, genres, and tags.

A **file** represents a particular EPUB, KePub, AZW3, MOBI, CBZ, M4B, or PDF edition. File fields include display name, narrators, publisher, release date, language, URL, identifiers, chapters, abridged status, and, for CBZ and PDF files, [Reading Direction](#reading-direction). [Supplements](./supplement-files.md) belong to a book but are excluded from metadata review and most main-file behavior.

### Preferred Covers

When a book has multiple main files in the same cover category, edit a file and select **Preferred ebook cover** or **Preferred audiobook cover**. Ebook preference covers EPUB, KePub, AZW3, MOBI, CBZ, and PDF files; audiobook preference covers M4B files. The chosen file must have a cover. Choosing one clears the same preference from other files in that category. Without a preferred ebook file, the book's ebook cover comes from an EPUB first, then a KePub, then an AZW3, then a MOBI, then the other ebook files.

### Reading Direction

CBZ and PDF files have a **Reading Direction**: **Left to right**, or **Right to left** as most manga run. A scan reads it from the file when the file says:

- A CBZ is right to left when its `ComicInfo.xml` has `Manga` set to `YesAndRightToLeft`, and left to right when `Manga` is `Yes` or `No`.
- A PDF is right to left when its viewer preferences set `Direction` to `R2L`, and left to right when they set `L2R`.

Any other file reads left to right until you edit it and choose a **Reading Direction**. A library scan only reads files that changed since the last scan, so for a file already in your library, run **Scan for new metadata** on its book to read the direction the file states. A direction you choose is kept through later scans. The [comic and PDF reader](./reading-and-playback.md#cbz-and-pdf-readers) turns pages in this direction. [CBZ](./supported-formats.md#cbz-downloads) and [PDF](./supported-formats.md#pdf-downloads) downloads carry it, and so do a CBZ's [conversions](./supported-formats.md#conversions).

## People and Roles

A person can appear as an author or narrator. CBZ creators can also have roles such as writer, penciller, inker, colorist, letterer, cover artist, editor, or translator. Renaming the person updates every place that uses that shared record.

People and series support sort names. Shisho generates them automatically, but a manual sort name stays in effect until you clear it.

## Series and Ranges

A book can belong to multiple series. Series positions may be integers, decimals such as `1.5`, or contiguous omnibus ranges such as `1-3`. Some export targets only support one numeric position, so they use the range start.

For CBZ books, a series position may also be marked as a volume or chapter. Edit the advanced settings on a series row to manage range and unit values.

## Genres, Tags, and Publishers

Genres and tags categorize books. Genres often originate in file metadata, while tags are commonly curated by users.

Publishers belong to files, so different editions can have different publishers. Publishers can be arranged in a manually curated parent and child hierarchy for imprints and related organizations.

### Tag Namespaces

A library can group tags that share a prefix, such as the circle a doujin came from or the magazine a chapter ran in. List the prefixes under **Tag Namespaces** in the library's **Settings**, which requires Libraries Write. With **Circle** listed, a tag named `Circle: Moon Factory` or `Circle:Moon Factory` belongs to the Circle namespace and shows as **Moon Factory**. The prefix ignores the case of unaccented Latin letters, and it matches only when the colon follows it directly and a name comes after.

Once a library has namespaces:

- The **Tags** page opens on the tags outside every namespace and adds a tab for each namespace, with a count of its tags.
- In **Filter**, the tag picker can narrow to **All**, the plain **Tags**, or one namespace.
- The book page lists each namespace as its own row after **Tags**, in the order the namespaces are listed in **Settings**.
- The [Shisho app](./shisho-app.md#browsing-and-searching-offline) groups tags the same way.

Namespaces only change how tags are displayed. Tag names stay as they are in Shisho, in sidecars, and in file metadata, so adding, renaming, or removing a namespace changes no tags. A library with no namespaces shows its tags as before.

## Identifiers

Identifiers belong to files. A file can have one value for each identifier type, including ISBN-10, ISBN-13, ASIN, UUID, Goodreads, Google, and types added by plugins. Shisho normalizes common formatting, such as ISBN hyphens and ASIN letter case, for reliable matching.

During a scan, identifiers from metadata enrichers and identifiers embedded in the file are combined by type instead of one set replacing the other. When both supply the same type, the enricher's value is kept because plugin metadata outranks embedded file metadata. Each saved identifier records the source that actually supplied it, so an enricher's ISBN is attributed to the plugin while a UUID read from the EPUB is attributed to the EPUB. The collection's overall source is the highest-priority contributor, which is the enricher whenever it supplied at least one identifier. If a file's saved identifiers match what the scan found but the collection's overall source ranks lower than the one the scan would assign, a normal scan corrects the overall source and every identifier's source without changing the values. When only an individual identifier's source is out of date, use **Refresh all metadata** to correct it. Manual and sidecar identifiers are left alone. See [Metadata Source Priority](#metadata-source-priority) for how sources are ranked.

## Aliases and Resource Merges

People, series, genres, tags, and publishers can have aliases. Name lookups use aliases to resolve variants to one canonical resource. Renaming a resource keeps its old name as an alias by default. Keep it when your files still use the old name: without it, **Scan for new metadata** finds no resource by that name, creates a separate one, and moves those books to it, and the renamed resource is removed once it has no books left. The rename dialog warns when you remove it.

Merging these resources moves their relationships to the target, adds the source name and aliases to the target, and removes the source resource. Both resources must be in the same library, and a resource cannot be merged into itself. When a book is in both series of a series merge, it keeps the target's series number, or takes the source's number when the target has none. Renaming a genre, tag, or publisher to the name of another one merges the two. Renaming a series or person to the name of another one is rejected instead; merge them to combine them. This is different from [merging books](./managing-books-and-files.md#merging-books), which keeps the target book metadata and moves source files without combining source book metadata.

## Deleting Resources

The **Delete** button on a genre or tag page appears whether or not books use it. Its confirmation states how many books will lose that genre or tag.

:::warning[Deleting a Genre or Tag in Use]
Deleting a genre or tag removes it from every book that has it, and the delete cannot be undone. Those books keep their other genres and tags, and the field counts as a manual edit from then on. Files and sidecars on disk are not changed. Check the book count in the confirmation first. To keep those books grouped under another genre or tag instead, [merge](#aliases-and-resource-merges) it into that one.
:::

On a person, series, or publisher page, **Delete** appears only when nothing uses that resource. A person must have no authored books and no narrated files. A series must have no books. A publisher must have no files, including files of any publisher below it in the hierarchy. To take one of these out of your library while it is still in use, [merge](#aliases-and-resource-merges) it into another one instead.

If books or files still use a resource when it is deleted, for example a tag on several books, or a person a scan added after the page loaded, Shisho removes it from them and records each affected field as a manual edit. The affected fields are **Authors**, **Series**, **Genres**, and **Tags** on books, and **Narrators** and **Publisher** on files. This applies even when other entries remain in the field, and those entries are kept. A normal scan then leaves the field alone, even when a sidecar, a plugin, or the file's embedded metadata still names the deleted resource, so it does not come back on those books. Importing a new file that names the deleted resource creates it again. **Refresh all metadata** and **Reset to file metadata** can fill the field again from current sources. See [Normal Scans, Refresh, and Reset](#normal-scans-refresh-and-reset). So can the automatic rescan that [library monitoring](./configuration.md#library-monitor) runs when a file's contents change on disk, because it refreshes that file's metadata. A child of a deleted publisher keeps its files and moves to the top of the hierarchy.

## Editing and Identify

:::warning[Identify Can Move Files]
When **Organize file structure during scans** is enabled, applying path-affecting fields can rename or move media files. These path changes are not automatically reversible. Back up the media and verify the selected library before applying changes, or turn off organization under **Administration > Libraries** first if you need to preserve the current layout.
:::

Use **Edit** on a book or file for direct changes. Use **Identify** to search configured metadata plugins, compare proposed book and file values, and choose which fields to apply. Results from all plugins are listed together, best match first, when the plugin reports how confident it is in each match. A proposed person, series, genre, tag, or publisher that matches one in your library by an [alias](#aliases-and-resource-merges) or different capitalization is shown under its name in your library, so a plugin that still uses an old name doesn't make an unchanged field look changed. Review every checked field when identifying a second edition because shared book metadata may differ between editions.

To replace a file's cover in **Edit File**, choose **Upload cover** to pick an image from your computer, paste a copied image anywhere in the dialog, or choose **From URL** to enter the URL of a JPEG, PNG, or WebP image. When Shisho is served over HTTPS, a **Paste image** button also reads the image from your clipboard. CBZ and PDF files take their cover from a page instead, chosen with **Select page**, and supplements have no cover. When you save, your browser loads the image at the URL first. That works for images on your own network and on sites that block servers, as long as the site hosting the image allows other sites to load it. When your browser can't load it, the Shisho server downloads the image itself, refusing URLs that point to private or local network addresses, such as another server on your home network. The server's download doesn't go through proxy settings such as `HTTPS_PROXY`, so a server that reaches the internet only through a proxy can't download covers this way. Images at a URL over 10 MB are refused, and no cover, uploaded or from a URL, can be over 25 megapixels.

If **Save Changes** fails in **Edit Book** or **Edit File**, the dialog shows an error banner above the save buttons and keeps your edits so you can retry. This includes a rejected cover upload or URL, such as an image file Shisho cannot fully decode. A review status update can fail after metadata has already saved; the error does not roll back that saved metadata.

When [file organization](./libraries.md#file-organization) is enabled for the library, Identify reorganizes files after applying path-affecting changes. This includes an explicitly selected file **Name** and removal of the final series membership, which removes obsolete series-number suffixes from organized CBZ and hybrid book folders.

Identify records a source for each applied **Title**, **Subtitle**, **Description**, **Name**, **Publisher**, **Language**, **Release Date**, **URL**, and **Abridged** value, based on the value you end up applying:

- **Proposed value applied unchanged**: the value is plugin-sourced. A normal scan keeps it even when a plugin's automatic search later finds something different, so a match you corrected in Identify stays corrected. **Refresh all metadata** or identifying again can replace it. Editing a field and then restoring the plugin's proposal counts as applying it unchanged.
- **Proposed value changed before applying**: the value is a manual edit, so normal scans protect it from plugin, embedded, and filepath metadata, the same as a change made through **Edit**.
- **Value already matches what is saved**: nothing changes, including the source. Applying an unchanged manual value keeps it manual. Differences in surrounding whitespace do not count as a change.

Identify uses **aggregate Relationship Provenance** for **Authors**, **Series**, **Genres**, **Tags**, and **Narrators**: one source describes the whole collection, not each entry. Accepting the complete plugin proposal gives the collection the plugin's source. Changing it, including removing only some entries, makes the entire nonempty collection manual and protects it during normal scans with auto-enrichment.

Authors and narrators are ordered lists, so reordering them counts as a change. Changing an author's role also counts. Genres and tags are unordered sets, so reordering alone changes nothing. Names that resolve to the same saved person, series, genre, or tag through its primary name or an alias also preserve the existing source, provided the collection is otherwise unchanged. An author listed more than once in the same role, or a narrator listed more than once, under any of their names, is saved once where it first appears, so repeating someone already saved is not a change.

Series has two separate sources. **Series membership provenance** belongs to the book and describes which series the book belongs to, in what order, and at which positions, including a range end and a volume or chapter unit. Changing any part of a position counts as a change to the membership. **Series name provenance** belongs to the series itself and only describes where its name came from. Identify and scans read the membership source when deciding whether a book's series can be replaced, so renaming a series does not protect or expose the memberships of the books in it, and a membership source never describes the series name. When you rename a series and keep its old name as an alias, scans that still see the old name in file metadata, sidecars, or plugin results treat it as the same series and leave the membership alone. Applying a series with an incomplete or reversed range is rejected before anything is saved, and none of the other checked fields are applied either.

**Identifiers** keep two levels of provenance. The collection as a whole has one source, which decides whether a normal scan may replace the whole set, and each identifier also records where that entry came from. Applying the complete plugin proposal gives the collection the plugin's source, and normal scans keep the set as you applied it. For example, if the proposal lists an ISBN and an ASIN but the file also embeds a UUID, applying the proposal unchanged removes the UUID, and it stays removed. **Refresh all metadata** adds it back. Any other nonempty collection, such as one where you added, removed, or replaced an entry, becomes manual and is protected during normal scans with auto-enrichment. Within the collection, an identifier whose type and value are already saved keeps its own source, an identifier applied unchanged from the proposal gets the plugin's source, and any other identifier you enter is manual. Saved values are compared after normalization, so applying an ISBN with hyphens when the same ISBN is already saved changes nothing at either level. Matching against the plugin proposal is exact, so an identifier you retype in a different format from the proposal counts as a manual entry. A collection that lists the same identifier type twice is rejected before anything is saved, and the same rules for retained entries apply when you edit identifiers in **Edit**.

**Cover** has no edit state. Keeping the current cover changes nothing, including its source. Selecting the proposed cover is always a Proposal Acceptance: the new cover is downloaded or extracted and recorded with the plugin's source, whether the file is an EPUB, M4B, CBZ, or PDF. For CBZ and PDF files the cover is identified by its page number, so choosing a proposed page that is already the current cover page changes nothing and keeps the existing source, unless the cover image is missing from disk, in which case the page is extracted again and recorded with the plugin's source. If the download or extraction fails, the proposed page is out of range, or the downloaded file is not an image Shisho can fully decode, such as an SVG or a download that was cut off partway through, the current cover and its source stay as they were, the other checked fields are still applied, and a warning explains that the cover was skipped. The new cover image is written next to the file before the old one is removed, so a failed replacement leaves the current cover image on disk. The same rules apply outside Identify: a cover uploaded through **Edit** is rejected when Shisho cannot fully decode it, a plugin cover offered during a scan is skipped when it cannot be decoded, and a scan or page selection never removes the current cover image until its replacement is written and recorded.

**Abridged** offers three choices in Identify: **Abridged**, **Unabridged**, and **Not set**. A plugin can propose either **Abridged** or **Unabridged**, and applying the proposed choice records the plugin's source. Choosing the other value yourself is a manual edit. **Not set** clears the value, and later scans leave it empty, as for any other cleared field. This differs from **Edit**, where the abridged checkbox only sets or clears the value.

Changing **Title** through Identify also regenerates the sort title, unless you set the sort title yourself in **Edit**. A sort title you set stays as it is.

See [Metadata Source Priority](#metadata-source-priority) for how sources are ranked during a scan.

Each Identify field has its own apply checkbox. An unchecked field is left untouched.

:::warning[Clearing Metadata]
Clearing a checked field removes that value or relationship from the book or file and rewrites its sidecar metadata. It does not delete the media file or shared people, genre, tag, series, or publisher records. Before applying, verify every checked row and back up the database and sidecars if the current metadata matters. You can restore a value by editing it, identifying again, or using **Refresh all metadata**, but a custom value may not be recoverable. Leave a field unchecked to preserve it.
:::

If you check a field and remove its value, applying the result clears that metadata, including lists such as authors, genres, narrators, and identifiers. Title is required and cannot be cleared. Cover selection only replaces a cover, and narrators are available only for M4B files.

Clearing **Subtitle**, **Description**, **Name**, **Publisher**, **Language**, **Release Date**, **URL**, or **Abridged**, or removing every entry from **Authors**, **Series**, **Genres**, **Tags**, **Narrators**, or **Identifiers**, saves the empty field as a manual edit, the same as clearing it in **Edit**. Normal scans leave it empty, so a value you removed while correcting a bad match does not come back when a plugin's automatic search finds that match again. **Refresh all metadata** and **Reset to file metadata** can fill it again, and so can identifying again or editing the field. With file organization enabled, clearing authors or narrators also updates their names in the folder or filename.

## Metadata Source Priority

During a normal scan, Shisho resolves conflicting values in this order:

1. Manual edits
2. [Sidecar Files](./sidecar-files.md)
3. Plugin metadata
4. Embedded file metadata
5. Filepath-derived values

Manual values are protected during normal scans. They are not permanently immutable: **Refresh all metadata** and **Reset to file metadata** can overwrite or remove them.

Two refinements apply during normal scans:

- **A sidecar outranks plugins only where it differs from what Shisho has saved.** Shisho rewrites sidecars after every scan and edit, so a sidecar value that matches the saved value is only Shisho's own copy, and a plugin can still replace it. A sidecar value that differs, because it came from another library or you edited the file on disk, keeps its priority.
- **A plugin value is not replaced by another plugin value.** A scan fills empty fields and replaces values that came from the file or its path, but keeps a value already set by a plugin, including one you applied in Identify, even when the file changes. The same goes for covers: a cover you uploaded or chose stays, while a cover from the file can be upgraded to a larger plugin cover. **Refresh all metadata** replaces plugin values as before. For formats a plugin parses, the parser's values count as the file's own metadata.

When a book has more than one main file, such as an EPUB and a PDF, the file Shisho imported first owns the book's title, subtitle, description, authors, series, genres, and tags as far as embedded file metadata goes. During a normal scan, embedded metadata from the book's other files only fills those fields when they are empty or derived from the filepath. If the first file is removed, the next oldest main file takes over. **Refresh all metadata** and **Reset to file metadata** on the whole book apply the other files first and the first file last, so its values win. To keep a value from another file, edit the field. **Refresh all metadata** on that file also applies its values, but only until the first file is scanned again. [Library monitoring](./configuration.md#library-monitor) refreshes a file whose contents change on disk, so changing another file's contents also replaces these fields. Plugin metadata follows its own priority and is not affected.

## Normal Scans, Refresh, and Reset

The rescan choices have intentionally different effects:

- **Scan for new metadata** respects source priority and protects manual values from lower-priority sources. To run it on every book in a library at once, for example after installing a metadata plugin, see [Scanning a Library for New Metadata](./libraries.md#scanning-a-library-for-new-metadata).
- **Refresh all metadata** bypasses source priority, can overwrite manual values, rebuilds metadata from current sources, and runs plugins again.
- **Reset to file metadata** clears existing values, including manual values, then rebuilds metadata from the file without plugin enrichment. Missing title and author data can fall back to the filepath.

Use refresh or reset only after reviewing what will be replaced. Keep sidecars and a backup if the current metadata matters.

## Reviewing Metadata

Review status is tracked per main file. A book is **Reviewed** only when all of its main files are reviewed; if any main file needs review, the book appears under **Needs review**. Supplements do not affect the result.

Automatic review checks the fields configured under **Administration > Review Criteria**. Defaults require authors, description, cover, and genres for every main file, plus narrators for M4B files. Adding a missing required value can mark the file reviewed, and removing one can return it to needs review.

On a book's page, a **Needs review** badge on the cover lists what is missing when you hover over it. Select it to open the editor that can fill the gap: the book's when a book field is missing, otherwise the file's. A file's page shows the same badge for that file alone.

To set review status by hand, check or uncheck **Reviewed** under **Review** in **Edit**. A manual **Reviewed** or **Needs review** choice overrides automatic calculation in either direction. The override is sticky until it is cleared, even if metadata or review criteria later change. Admins can change the required fields and recompute review status from **Review Criteria**.

To clear the override on one book or file, select **Use automatic** next to the line that says when it was set by hand, then save. Review status follows the review criteria again. On a book, this clears the override on every main file, including when only some of them were set by hand. **Use automatic** also undoes a change to **Reviewed** that you haven't saved yet.

Use the gallery's **Review status** filter to work through the queue. Bulk selection offers **Mark reviewed** and **Mark needs review**.

## Chapters

A file's page lists the chapters a scan found under **Chapters**, and a user whose role has Books Write can choose **Edit chapters** to change them. EPUB, KePub, MOBI, and AZW3 chapters can be renamed and deleted, but not added or reordered. Deleting a chapter also deletes the chapters nested under it. In an EPUB or KePub, a heading is an entry without its own location, such as a part title. If your deletions leave a heading with no chapters under it, **Save** stays disabled until you delete that heading, because downloads would otherwise drop it.

Renamed and deleted EPUB, KePub, MOBI, and AZW3 chapters appear in the web reader's table of contents and in generated downloads of the file, including a KePub made from an EPUB and an EPUB or KePub made from a MOBI or AZW3. One exception: for a `.mobi` that holds only an older Mobipocket book, the web reader builds its table of contents from the one printed in the book's text, so it shows the chapters as written; the edits are still in the download's table of contents. Downloads keep the book's original table of contents when every chapter is deleted, or when the chapters no longer match it, for example after a sidecar or plugin replaced them. A table of contents printed as a page inside the book's text is left as written. The file on disk is not changed, so the unmodified file still has the original table of contents.

CBZ chapters are written into generated CBZ downloads as folders of pages; see [CBZ Downloads](./supported-formats.md#cbz-downloads).

## Fetch Chapters from Audible

For an M4B file, a user whose role has Books Write can choose **Fetch from Audible** above the file's chapters, which opens chapter editing with the fetch dialog. When the file has an Audible ASIN, the lookup starts right away; otherwise enter one, and **Use a different ASIN** looks up another. Shisho sends the ASIN to [Audnexus](https://audnex.us), an external service that provides Audible chapter data.

The dialog compares the Audible runtime and chapter count with the local file. It can account for a removed Audible intro, but you should verify the detected offset. A substantial duration difference often indicates a different edition, and imported timestamps may not align.

Choose one of these staged changes:

- **Apply titles only** keeps local timestamps and is available only when chapter counts match.
- **Apply titles + timestamps** replaces both using the fetched data and selected intro-offset setting.

Fetched chapters remain staged until you click **Save** in the chapter editor. Spot-check playback before saving, or cancel to discard the staged changes.

Audnexus can be unavailable, rate-limited, or time out. After correcting the ASIN or waiting for the service, use **Retry**. Fetching sends the ASIN outside your Shisho server.

## Chapters from a Table of Contents Page

For a CBZ or PDF file, a user whose role has Books Write can choose **Use table of contents page** above the file's chapters to build the chapter list from the book's own table of contents page, the printed page that lists its chapters and the pages they start on.

1. Pick the table of contents page from the file's pages and check it in the larger view. To read only the chapter list, drag a box around it, which helps when art surrounds the list, then choose **Read this area**; otherwise choose **Read this page**.
2. The page is read:
   - **A born-digital PDF**, one whose pages hold their text, is read from that text by your Shisho server, with no text recognition. The rows appear at once, in any language, with no misread titles or page numbers.
   - **Everything else**, every CBZ and a scanned PDF, is read by text recognition in your browser. The first time, the dialog says it's loading text recognition, which comes from your Shisho server, so it works without internet access. It needs Safari 16.4, Chrome 91, Firefox 89, or later; in an older browser, **Use table of contents page** is disabled for every file in English or with no language set, born-digital PDFs included. Recognition reads English only, and a file with no language set is read as English. For a CBZ whose language is set to another language, the action stays available in any browser: there's no box to draw, you choose **Use this page**, and the rows open beside the page with nothing read, to type in. A scanned PDF page in another language, and a page recognition finds no text on, open the same way.
3. Review the rows. Each has a checkbox, the title, the printed page number, and a thumbnail of the page that chapter would start on. Select the page beside the rows to see it larger. **Read again** goes back to the page to draw a box or read the whole page, and starts the rows over.

When the table of contents page runs over several pages, choose **Add next page** to read the following page, or, where recognition can't read it because the file is in another language, to show it beside the rows. Its rows follow the first page's, and a title that wraps from one page onto the next becomes one row. A table of contents page laid out in columns is read one column at a time, left to right. **Add next page** reads the whole page, even when you drew a box on the first one.

### Where Rows Start

The page numbers a table of contents page prints rarely match the file's pages, because covers and front matter take up pages too. Each row starts on its printed page plus a **Page offset**, first set to the smallest offset that puts the first chapter after the last table of contents page. In a CBZ, a two-page spread stored as one wide page counts as two printed pages, so chapters after it still land on their pages. Check the thumbnails. When they don't show the chapters' title pages, type a new **Page offset** or use the buttons beside it, which move every row. **Add next page** moves the rows to suit the extra table of contents page until you move them yourself; after that, they stay where you put them.

Many PDFs carry page labels, which name each page the way the book numbers it, such as front matter numbered i, ii, iii and then 1, 2, 3, and which your PDF reader shows as the page number. When a PDF has them, each row whose printed page is a label starts on that page exactly, front matter and unnumbered inserts included, and the **Page offset** starts at the first such row's. Rows no label names start on their printed page plus the offset. Labels that only count the pages from 1, or that would put the first chapter on or before the table of contents page, don't match what the book prints, so they're ignored.

You can also select a row's thumbnail and pick its real start page. On the first checked row, every row moves by the same amount. On a later row, that row and every row after it move, which fixes the drift an unnumbered insert causes partway through a book. Changing a row's printed page moves its start page with it.

### Editing the Rows

The rows start with a **Table of Contents** row on the table of contents page and, unless that's the file's first page, a **Cover** row on the first page, so every page is in a chapter. They have no printed page, since the table of contents doesn't list them, and they stay put when the other rows move; the page each starts on shows under its thumbnail. Uncheck or remove them to leave them out.

Titles keep numbering printed in them, such as "Chapter 3: Smoke", but a label on a line of its own above a title, such as "Chapter 1" or "ADVENTURE 1", is left out of the title. A title printed entirely in capitals is shown in title case; check **Keep original capitalization** to keep the capitals. Fix a misread title or page number in its row, uncheck a row you might want back, remove one you don't, and use **Add row** for a chapter recognition missed. To put a row where its chapter goes, drag it by its handle. A moved row with a printed page uses the same offset as the row now above it.

The page beside the rows outlines each line read from it, so a line on the page with no outline is one that was missed. Lines in a checked row have a solid outline, lines in an unchecked row a dashed one, and lines read but left out of every row, such as the page's heading, a dotted one. A chapter's label left out of its title, and artwork read as text, aren't outlined. Removing a row removes its outline.

### Flagged Rows

Rows that need a look are flagged rather than left out. Hover over or focus a flag to see what it means.

- **No page**: a line with no page number, such as a part heading. It starts unchecked.
- **Roman numeral**: front matter numbered in Roman numerals, such as a preface. It starts unchecked with no start page; pick one to keep it. In a PDF whose page labels name it, it starts on its page instead, unflagged, though still unchecked.
- **Goes backward**: a page number lower than the row before it, which is usually a misread.
- **Corrected digits**: a page number read with look-alike letters, such as `2l` read as 21 or `oos` as 005.
- **Page unreadable**: a page number text recognition couldn't read as a number. The row keeps what it read; type the page number in before applying.
- **Past the last page** and **Before the first page**: a row that would start outside the file. **Apply** stays disabled until you fix or uncheck it. A checked row with no start page also keeps **Apply** disabled.

### Applying the Rows

**Apply** replaces the chapter editor's list with the checked rows. When some of them are flagged, the dialog asks you to look them over first, and **Apply anyway** applies them. Nothing is saved until you click **Save** in the chapter editor, and cancelling, or closing the dialog, leaves the chapters as they were. Saved chapters count as edited by hand, so a later scan keeps them. The table of contents page itself isn't stored. If you leave out the **Cover** or **Table of Contents** row, the chapter list notes the pages before the first chapter that aren't in any chapter.
