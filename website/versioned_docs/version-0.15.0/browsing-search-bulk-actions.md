# Browsing, Search, and Bulk Actions

Shisho provides library-scoped search, gallery controls, and selection tools for working with many books at once.

To choose which library opens from the home page, open the user menu, select **Preferences**, and pick a **Default library** under **Library**.

## Search

The global search field in the header is scoped to the current library. It searches **Books**, **Series**, **People**, **Genres**, **Tags**, and **Publishers**. Search requires Books Read, which also covers genres, tags, and publishers. Series results appear only for roles with Series Read, and People results only for roles with People Read. Switch libraries before searching if the item belongs elsewhere.

The search field in the library gallery searches books only. Use it with **Filter** to narrow the gallery without searching other resources.

## Filters

Open **Filter** on the library gallery to combine any of these criteria:

- **Reading status** and **Rating**, from your own [reading history](./reading-tracking.md#finding-books-by-status-and-rating)
- **File type**
- **Genres**
- **Tags**
- **Language**
- **Review status**, including **Needs review** and **Reviewed**

Filters apply together, so a book must satisfy the current combination.

In a library with [tag namespaces](./metadata.md#tag-namespaces), the **Tags** picker can narrow its list to one namespace.

## Gallery Sort

Open **Sort** to build a multi-level sort. Available fields include **Title**, **Author**, **Series**, **Date added**, **Date released**, **Page count**, **Word count**, **Duration**, and your own **Reading status**, **Rating**, **Date finished**, and **Last read** (see [Finding Books by Status and Rating](./reading-tracking.md#finding-books-by-status-and-rating)).

A sort in the page URL is temporary and can be bookmarked or shared. **Save as my default for this library** stores the current sort for you in that library. Without a saved default, books sort by **Date added** with the newest first.

The saved default also controls book ordering in that library's [OPDS](./opds.md) feed and [eReader Browser](./ereader-browser.md). A temporary browser URL sort does not change those views.

## Series, People, Genres, Tags, and Publishers Sort

The **Series**, **People**, **Genres**, **Tags**, and **Publishers** pages have the same multi-level **Sort** control. A publisher's **File count** includes the files of its sub-publishers. These pages sort by **Name** until you choose another sort. Their sort lives only in the page URL and cannot be saved as a default.

On **People**, entries show book covers only for roles with Books Read.

## Books on Series, Person, Genre, and Tag Pages

The book section of a series, person, genre, or tag page has a **Sort** control with the [gallery sort](#gallery-sort) fields. Person, genre, and tag pages list books by **Date released** with the newest first until you choose a sort. A series page keeps series order until you choose a sort, and returns to it when you remove every level.

As on the list pages, the sort lives only in the page URL. Your saved gallery default does not apply here.

## Gallery Size

Open **Size** to choose **S**, **M**, **L**, or **XL** covers. The control is available on the library home, the series list, list detail pages, and the book sections of series, person, genre, and tag pages. The size sets the smallest a cover gets, so a wider window shows more books per row and per page.

**Save as my default everywhere** stores one gallery size for you on every page that has the control. A size in the page URL temporarily overrides it on the current page.

The inline **Size** control is hidden on small screens. On those devices, open the user menu, select **Preferences**, and change the gallery size under **Appearance**.

The first view at a size you haven't used before can load more slowly while Shisho generates thumbnails. See [Maintain Server Caches](./deployment-and-maintenance.md#maintain-server-caches) for cache limits and clearing.

## Jump to a Page

To reach a page of a long list that isn't next to the current one, open **Page _N_ of _M_** below the list and type its number.

## Selecting Books

Click **Select** on the library gallery to enter selection mode, then click books to add or remove them. Selections remain active as you move between gallery pages, but shift-click selects a range only within the current page.

The selection toolbar provides these actions:

- **Add** opens **Add to List**.
- **Reading** marks the selected books read or not started for you. See [Changing Many Books at Once](./reading-tracking.md#changing-many-books-at-once).
- **More** includes **Mark reviewed** and **Mark needs review**.
- **Merge** combines two or more selected books in the same library.
- **Delete** deletes the selected books and their disk content.
- **Download** creates a bulk download.

Merge and delete can have destructive filesystem effects. Read [Managing Books and Files](./managing-books-and-files.md) first.

Merge, delete, and the review actions require Books Write. Users without it still see the selection toolbar for list actions and downloads, but those three actions are hidden. See [Users and Permissions](./users-and-permissions.md#what-a-read-only-role-sees).

## Bulk Downloads

Select books, click **Download**, and choose from the available **EPUB**, **KePub**, **AZW3**, **MOBI**, **M4B**, **MP3**, **CBZ**, and **PDF** types. Shisho includes every matching main file, so a book with multiple editions of the same type contributes each edition. Supplements and sidecar files are not included.

Each file is a generated copy with the book's current metadata written in, and an MP3 audiobook of several files becomes a folder of them. On a server without FFmpeg, an M4B audiobook of several files goes in as a folder of its unmodified files instead; see [Audiobooks of Several Files](./supported-formats.md#audiobooks-of-several-files). [Supported Formats](./supported-formats.md#capability-matrix) lists what each format carries. The source files in the library are not replaced. Shisho prepares the ZIP in a background job, and you can navigate elsewhere while it runs.

### Bulk Download Permissions

Bulk download requires Books Read and access to the library of every selected file. If any selected file is in a library the user cannot access, Shisho rejects the whole request and does not start the job.

Jobs permissions are not needed: the user who started a bulk download can follow its progress and download the ZIP. See [Users and Permissions](./users-and-permissions.md) for roles and library access.

### Bulk Download Cache

Generated files and ZIP archives are stored in the download cache. See [Maintain Server Caches](./deployment-and-maintenance.md#maintain-server-caches) to change or lift its size limit.
