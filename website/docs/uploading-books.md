# Uploading Books

You can add ebooks, comics, and audiobooks to a library from your browser, without copying them into its folder yourself. Uploading needs a role with Uploads Write, such as the built-in **librarian** role, and access to the library the books go to. See [Users and Permissions](./users-and-permissions.md#built-in-roles).

## Upload Files

Open a library and select **Add books**, or drop files or folders anywhere on the library page. To add files to a book you already have, such as another format, choose **Add files** from the book page's menu. Every file in that upload goes to that book.

Shisho skips hidden files, [sidecar files](./sidecar-files.md), and files matching the `supplement_exclude_patterns` setting.

Each user has one upload open at a time. Finish or discard yours before starting another.

### While Files Send

You can keep using Shisho while files send, but keep the tab open until they arrive.

A dropped connection or a server restart doesn't lose what has arrived, and sending picks up where it stopped. If you reload or close the tab, the files that finished stay in the upload. Choose the unfinished files again, from the same place, to continue them.

## Review the Books

As files arrive, Shisho groups them into books by title and author, whichever folders they came from, so an EPUB and a PDF of one title become one book.

Each book starts in the library you uploaded from, and you can send any book to another library or library folder you can access. Your choices save as you make them, so you can leave and come back.

You can put back files you remove, alone or with their book, until you add the rest of the upload or finish it. Removing everything doesn't end the upload, so choose **Finish upload** when you're done.

If Shisho grouped a file wrongly, open the file's menu to move it to another book in the upload or in a library, to make it a separate book, or to switch it between main file and supplement. When Shisho made two books of what is one, open the book's menu and choose **Move files to another book** to move all its files at once.

### Audiobooks

Audio files are grouped into audiobooks the way a scan groups them (see [audiobooks of several files](./supported-formats.md#audiobooks-of-several-files)), except in two ways. Files in one folder whose album tags name different books become separate audiobooks, so a series folder isn't made one audiobook. Files in different folders whose album tags match become one audiobook. An audiobook and an ebook of the same title and author become one book.

An audiobook's menu can reorder its tracks, split it into one file per track, or combine it with another audiobook of the same format in the book. Later scans keep the audiobooks as you left them. Until every file in the folder you chose it from has arrived, it can't be reordered, split, or combined, and Shisho asks nothing about it yet.

### Answer Questions

Shisho asks about:

- **A book you already have.** When a book looks like one in the library you chose, or in another library you can access, choose whether to add its files to that book, to another book you pick, or to a new book.
- **An exact copy of a file in a library.** Choose whether to leave it out or add another copy. A file chosen twice in one upload is added once. An audiobook is a copy only when every one of its tracks is.
- **The order of an audiobook's tracks.** When neither the tags nor the file names number every track, put them in order and confirm it.
- **An audiobook the book already has.** When the book has an audiobook of the same format and narrators, such as one missing a disc you're uploading, choose whether to add the files to it as tracks, placed wherever you put them among its tracks, to add them as another recording of the book, or to make a new book. An audiobook that's an exact copy isn't offered as tracks; added anyway, it's another recording. Listening history stays with the audio it belongs to, and scans keep another recording apart.

Books can be added once every question is answered.

### Supplements

Other files in a book's folder go with it as [supplements](./supplement-files.md). A PDF named like a supplement under the [PDF Auto-Demotion](./supplement-files.md#pdf-auto-demotion) rule, such as `Supplement.pdf`, becomes one when it joins a book already in a library or one with a main file that isn't a PDF, whether or not it came in a folder, and also when you move it there. A file Shisho can't open, such as a LIT file, is listed under the files that can't be added, where **Add as supplement** attaches it to a book.

### Conversions

A file that an [input converter plugin](./plugins/overview.md) handles, such as a CBR with the CBR Converter, is converted before you review it, by the converters of the library its book goes to. If the chosen library has no converter for a file, choose a library that has one. The other books can be added without it.

The original is kept as a supplement of the book unless the plugin has [Delete originals after converting](./plugins/overview.md#delete-originals-after-converting) on, and no later scan converts it again.

### Metadata

When the library a book goes to has [metadata plugins](./plugins/overview.md), choose under **Metadata** how its files are filled in:

- **Identify** shows each file's best match for you to review before the book is added, as [Identify](./metadata.md#editing-and-identify) does on a book page.
- **Automatic** applies the match a scan would apply once the book is added, or leaves the file as it is with **No match found** when no result meets its plugin's confidence threshold.

With a role that can't edit books, your books are filled in automatically. A library without metadata plugins offers no choice; edit its books once they're added.

### Review the Metadata

Once every file has arrived and every question is answered, choose **Review metadata** to see what each book's matches change, or **Add books** when no book is on **Identify**. Choose **Review** on a book to check or change its matches in Identify; what you accept there is kept, not yet written. **Skip all** keeps each file's own metadata, and **Use the matches** undoes it, leaving skipped the files you skipped one by one. **Back** returns to the books with your choices kept.

The file a new book's cover comes from fills in the book's details, such as its title, authors, and series, as its library's [cover aspect ratio](./libraries.md#cover-aspect-ratio) picks it: an EPUB before a PDF, and an audiobook first where covers come from audiobooks. To use another file, choose **Use for the book's details** in that file's menu. Its other files, and files added to a book you already have, change only their own details unless you tick the book's.

Adding the books applies every match not skipped, weak ones included, so look over those marked **Weak** first.

## Add the Books

Each new book gets a folder of its own in the library you chose, named after its author and title, such as `[Frank Herbert] Dune`. Files added to a book you already have go in that book's folder, or beside its files when it has no folder of its own. Details that a plugin or a person set on the book stay as they are. In a library with **Organize file structure during scans** on, the files are renamed the way scanned books' files are. Otherwise they keep the names they were uploaded with.

### Discard an Upload

**Discard upload** deletes the files that weren't added from the server. Books already added stay in the library. An upload you leave untouched for 7 days is discarded the same way.

## Server Requirements

Files wait in the `upload_dir` folder until they're added. See [Configuration](./configuration.md#cache) for where it can go.

Shisho refuses a file that would leave less than 1 GB free on the disk that holds `upload_dir`, counting the files still on their way.

A reverse proxy in front of Shisho needs no changes for uploads, but a larger request body limit makes them faster. See [HTTPS and Reverse Proxies](./deployment-and-maintenance.md#https-and-reverse-proxies).
