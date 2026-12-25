# Uploading Books

You can add ebooks and comics to a library from your browser, without copying them into its folder yourself. Uploading needs a role with Uploads Write, such as the built-in **librarian** role, and access to the library the books go to. See [Users and Permissions](./users-and-permissions.md#built-in-roles).

## Upload Files

Open a library and select **Add books**, or drop files or folders anywhere on the library page.

Shisho skips hidden files, [sidecar files](./sidecar-files.md), and files matching the `supplement_exclude_patterns` setting. Audiobooks can't be uploaded yet.

Each user has one upload open at a time. Finish or discard yours before starting another.

### While Files Send

You can keep using Shisho while files send, but keep the tab open until they arrive.

A dropped connection or a server restart doesn't lose what has arrived, and sending picks up where it stopped. If you reload or close the tab, the files that finished stay in the upload. Choose the unfinished files again, from the same place, to continue them.

## Review the Books

As files arrive, Shisho groups them into books by title and author, whichever folders they came from, so an EPUB and a PDF of one title become one book.

Each book starts in the library you uploaded from, and you can send any book to another library or library folder you can access. Your choices save as you make them, so you can leave and come back.

Files you remove, alone or with their book, stay on the server until the upload ends, so you can put them back until then.

Shisho doesn't check whether a book is already in the library: an uploaded copy is added as a new book.

## Add the Books

You can add books as soon as their files arrive, while others are still sending. Each book gets a new folder of its own in the library you chose, named after its author and title, such as `[Frank Herbert] Dune`. In a library with **Organize file structure during scans** on, the book's files are renamed the way scanned books' files are. Otherwise they keep the names they were uploaded with.

### Discard an Upload

**Discard upload** deletes the files that weren't added from the server. Books already added stay in the library. An upload you leave untouched for 7 days is discarded the same way.

## Server Requirements

Files wait in the `upload_dir` folder until they're added. See [Configuration](./configuration.md#cache) for where it can go.

Shisho refuses a file that would leave less than 1 GB free on the disk that holds `upload_dir`, counting the files still on their way.

A reverse proxy in front of Shisho needs no changes for uploads, but a larger request body limit makes them faster. See [HTTPS and Reverse Proxies](./deployment-and-maintenance.md#https-and-reverse-proxies).
