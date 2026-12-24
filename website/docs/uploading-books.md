# Uploading Books

You can add ebooks and comics to a library from your browser, without copying them into its folder yourself. Uploading needs a role with Uploads Write, such as the built-in **librarian** role, and access to the library the books go to. See [Users and Permissions](./users-and-permissions.md#built-in-roles).

## Upload Files

Open a library and select **Add books**, or drop files or folders anywhere on the library page. On the upload page you can also select **Choose files** or **Choose a folder**. Shisho lists every file as soon as you choose it, and the files start sending right away.

Shisho skips hidden files, [sidecar files](./sidecar-files.md), and files matching the `supplement_exclude_patterns` setting. Audiobooks can't be uploaded yet.

Each user has one upload open at a time. While yours is open, the library page's button says **Continue upload**, and files dropped there are refused until you finish or discard it.

### While Files Send

You can keep using Shisho while files send: the indicator in the corner shows what's left and leads back to the upload. Keep the tab open until they arrive. Your browser asks before you leave Shisho or close the tab while files are still sending.

A dropped connection or a server restart doesn't lose what has arrived, and sending picks up where it stopped. If you reload or close the tab, the files that finished stay in the upload. Choose the unfinished files again, from the same place, to continue them.

## Review the Books

As files arrive, Shisho groups them into books by title and author, whichever folders they came from, so an EPUB and a PDF of one title become one book. Select a book to see its files.

Each book starts in the library you uploaded from. Change where one book goes with its library menu, or use **Set for all**. A library with several folders lists each one, and a folder Shisho can't write to is shown with the reason. Take a book or one of its files out of the upload with its remove button. Your choices save as you make them, so you can leave and come back.

**Can't be added** lists files Shisho can't open, with the reason, such as DRM protection, a damaged file, or a format Shisho doesn't support.

Shisho doesn't check whether a book is already in the library: an uploaded copy is added as a new book.

## Add the Books

The bar at the top of the review counts the books ready to add. Select its button, such as **Add 3 books**, to add every book whose files have arrived. Books still arriving keep sending, and you can add them once they're in. Each book is placed in its own folder in the library you chose, named the way the library's **Organize file structure during scans** setting names scanned books. In a library without it, the files keep the names they were uploaded with. A book that can't be added, for example because the library folder ran out of space, stays in the review with the reason.

When everything is added, the page lists each new book with a link, what you took out, and what couldn't be added. Select **Done** to finish the upload.

### Discard an Upload

**Discard upload** deletes the files that weren't added from the server. Books already added stay in the library. An upload you leave untouched for 7 days is discarded the same way.

## Server Requirements

Files wait in the `upload_dir` folder until they're added. It must not be inside a library folder, or contain one; if it overlaps one, uploading stays off and the upload page says why. See [Configuration](./configuration.md#cache).

Shisho refuses a file that would leave less than 1 GB free on the disk that holds `upload_dir`, counting the files still on their way, and checks the library folder's free space again before adding each book.

A reverse proxy in front of Shisho needs no changes for uploads, but a larger request body limit makes them faster. See [HTTPS and Reverse Proxies](./deployment-and-maintenance.md#https-and-reverse-proxies).
