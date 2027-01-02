# Tracking Your Reading

Each user can record their reading of a book, rate it, and look back at its history. This record is private: other users, admins included, never see your statuses, history, or ratings.

## Reading Status

A book's **Reading Status** shows on its page and as a bookmark on its cover wherever books are listed. It is one of:

| Status                | Meaning                                                                                                          |
| --------------------- | ---------------------------------------------------------------------------------------------------------------- |
| **Currently Reading** | You started the book and haven't finished or abandoned it.                                                       |
| **Paused**            | You started the book and set it aside for now.                                                                   |
| **To Read**           | The book is on your [To Read](#to-read) queue.                                                                   |
| **Read**              | The last time you read the book, you finished it.                                                                |
| **Did Not Finish**    | The last time you read the book, you abandoned it.                                                               |
| **Reference**         | You dip into the book rather than read it through, such as a cookbook or a textbook. See [Reference Books](#reference-books). |

A book you have never tracked has no status.

A book you're reading or have paused shows that. Otherwise **To Read** and **Reference** come before how your latest Read-through ended, so a book you finished and added back to To Read shows **To Read**. Editing or deleting a Read-through can change the status.

## Changing the Status

On a book's page, open the status button (**Track reading** on a book you haven't tracked) and choose an action. The menu offers only the actions that make sense from the current status:

- **Add to To Read** or **Remove from To Read** puts the book at the end of your [To Read](#to-read) queue or takes it off.
- **Start reading** begins a new Read-through dated today. It's called **Read again** once you have read the book before, and the earlier Read-throughs stay in the history.
- **Pause** sets aside the book you're reading. **Resume** picks it back up with its original start date.
- **Mark as read** finishes your current Read-through, dated [the day you last read it](#last-read). With nothing underway, it records a finished Read-through that ended today with no start date, for a book you read before you used Shisho.
- **Mark as Did Not Finish** ends your current Read-through as abandoned, dated the same way.
- **Mark as not started** takes back your current Read-through, as if you had never started it: it's deleted from the history, every main file of the book opens at the start again, and a book that left To Read when you started it goes back to its place there.
- **Mark as Reference** and **Remove from Reference** set and clear [Reference](#reference-books).

"Today" is the date in [your time zone](#your-time-zone). To correct a date afterwards, use **Edit dates** in [Reading History](#reading-history).

### Changing Many Books at Once

To fix the status of many books together, such as books a device's reading history marked **Currently Reading** that you finished long ago, select them in a library gallery or on the [Currently Reading page](#currently-reading-page) and open **Reading** on the selection toolbar (in **Actions** on a phone). It offers **Mark as read**, **Mark as not started**, **Mark as Reference**, and **Remove from Reference**. Books an action doesn't apply to are skipped, so a book already **Read** doesn't gain a second finished Read-through. When an action deletes Read-throughs, Shisho says how many and asks you to confirm first.

## Reference Books

Some books you dip into rather than read through: a cookbook opened for one recipe, a textbook for one chapter. Mark such a book **Reference** so a visit doesn't leave it **Currently Reading** for days and then force you to call it **Read** or **Did Not Finish**.

**Mark as Reference** in the status menu:

- takes the book off To Read;
- turns your current Read-through, paused or not, into plain reading sessions. The Read-through is deleted from your [reading history](#reading-history) and can't be restored, but the reading time recorded during it still counts toward your [Reading Stats](./reading-stats.md), and every file keeps its place. Because this deletes a Read-through, Shisho asks you to confirm first.

While a book is **Reference**:

- Reading it in Shisho or on a device moves your place and adds reading time, but never starts, finishes, or resumes a Read-through, and it never shows on the [Currently Reading page](#currently-reading-page).
- Its earlier finished and abandoned Read-throughs stay in the history and keep counting in Reading Stats.
- Only your own choices in Shisho change its status. [KOReader](./koreader.md#statuses-and-ratings) and a [Kobo](./kobo-sync.md#reading-progress) can't, though their reading time and place still come through.

To stop treating a book as Reference, choose another status. **Remove from Reference** records nothing: the book shows **Read** or **Did Not Finish** again if you read it before, or no status if you never did.

## Reading on Devices

[KOReader](./koreader.md), [CrossPoint and CrossInk](./crosspoint.md), and a [Kobo](./kobo-sync.md#reading-progress) can sync your reading with Shisho, which starts, resumes, and finishes Read-throughs by the same [rules](#starting-and-finishing-automatically) as reading in Shisho, with these differences:

- **KOReader** with the [KOReader plugin](./koreader.md#sync-reading-with-the-plugin) dates reading done offline by when you read it, and syncs KOReader's own [statuses and stars](./koreader.md#statuses-and-ratings) both ways. It marks a book **Read** once its position reaches 99%; see [Finishing a Book](./koreader.md#finishing-a-book).
- **A Kobo** says outright when you are reading a book and when you finish it, so opening a book on the Kobo starts it even on its first page, and a finish from the Kobo is never undone the way an automatic finish can be.
- **[CrossPoint and CrossInk](./crosspoint.md#what-syncs)** send only your place, and Shisho estimates your reading time from when they sync. CrossInk with [Reading Stats](./crosspoint.md#reading-stats-on-crossink) on sends the time it measures instead, along with its **Mark as Finished** and **Mark as Unfinished**.
- **The [Shisho app](./shisho-app.md)** follows the same rules as the Shisho reader and the web player, and reading or listening done offline is dated by when you did it.

### Moving Between Readers

Your place carries between the Shisho reader, KOReader, CrossPoint and CrossInk, and a Kobo in every direction:

- **EPUB and KePub books** carry the exact spot between the Shisho reader, the Shisho app, and KOReader, whether KOReader holds the book as an EPUB or as a KePub.
- **On [CrossPoint and CrossInk](./crosspoint.md#what-syncs)**, an EPUB opens at or near the same passage, since each lays out pages its own way.
- **On a Kobo**, places are estimates within the chapter, usually within a page or two. This needs the Kobo to hold the book as a KePub.
- **Comics and PDFs** carry the page.
- **MOBI and AZW3 books** don't carry between the Shisho reader and KOReader: KOReader shows no progress for a place the Shisho reader saved.
- **A KOReader copy you [linked](./koreader.md#books-shisho-doesnt-recognize)** carries only its percentage, since its file isn't the one in your library.

When the exact spot can't be found, such as after the file was replaced with another edition, the book opens in the same chapter, or at the same percentage when the chapter is gone.

The Shisho reader and the Shisho app agree on how far through an EPUB you are. KOReader and a Kobo count their own pages, so their percentage can be a point or two away from Shisho's at the same spot.

If you switch between KOReader and another device, such as the Shisho app, set the KOReader plugin's **Turn Wi-Fi on to sync** to **When going to sleep and waking**, at some cost in battery. See [Your Place](./koreader.md#your-place).

### Reading Time From Devices

Reading time from the Shisho reader, the Shisho app, KOReader with the plugin, and CrossInk with Reading Stats on is measured, and so is listening time from the Shisho player and app. Elsewhere, Shisho estimates it. How each device reports its time:

- **KOReader with the plugin** sends the time its statistics recorded on each page. KOReader leaves out pages you turned past quickly and caps the time counted on any one page; both are **Read page duration limits** under **Reading statistics > Settings** in KOReader.
- **CrossInk with Reading Stats on** sends each session it measured, with when it started and how long you read.
- **KOReader without the plugin**, using progress sync, doesn't report how long you read. A session runs from when KOReader pulls your position on opening a book to its last push before you close it.
- **CrossPoint, and CrossInk with Reading Stats off,** send only your place when you sync. A session runs from one sync of a book to its next sync on the same reader, when your place moved forward and the two are at most an hour apart, so a sitting longer than an hour with no sync in it records nothing. Syncing when you open a book and when you stop, or using Sync On Sleep, records more of it, though time the reader spends asleep between two syncs counts too.
- **A Kobo** counts the minutes it spends on each book, but each report arrives as one session, so reading over a few days with Wi-Fi off becomes one session.

## Reading in Shisho

Every reader keeps your place and your reading history current as you read or listen, with nothing to click: EPUB, KePub, MOBI, and AZW3 books, CBZ comics, PDFs, and M4B and MP3 audiobooks. [Reading and Playback](./reading-and-playback.md) covers the reader itself.

### Resuming Where You Left Off

A book opens where you stopped reading it. Each file of a book keeps its own place, and each user has their own, so listening to a book's audiobook doesn't move your page in its ebook.

- The ebook, comic, and PDF readers save your place right away when you switch to another tab or close the reader, and the audiobook player when you pause or seek.
- In the comic and PDF reader, opening a link to a page, such as a shared `?page=` link, saves that page as your place.
- Reading the same book in two browsers, the place you reached most recently wins.
- **Read again**, or deleting the Read-through you're on from **Reading history**, sends every main file of the book back to the start.
- To send one file back to the start, choose **Clear saved position** from the file's actions menu, on the book's page or the file's own page. Your status and reading history stay as they are. A KOReader or Kobo that has the book keeps its own place, and sends it to Shisho again the next time you read the book there.

### Starting and Finishing Automatically

- **Starting**: turning past the first page of a book you have never read, or listening to a few seconds of its audiobook, starts a Read-through dated today, as **Start reading** would, and takes the book off To Read. Opening a book and closing it without turning a page changes nothing.
- **Rereading**: a book you have read or abandoned starts again only when you choose **Read again**, or when you've added it back to To Read to plan a reread. Otherwise you can open it to look something up, and only your place in it is saved.
- **Resuming**: reading or listening to a paused book makes it **Currently Reading** again.
- **Finishing**: reaching the last page finishes the Read-through, dated today. An audiobook finishes when playback ends or you're within its last minute, so end credits don't stop it being marked read.
- **Peeking at the end**: going back before the end within 15 minutes of an automatic finish, in the reader that finished it, undoes it, so jumping to the end to look at the back matter doesn't mark the book read. A finish you chose with **Mark as read** is never undone this way.

### Reading Time

The Shisho reader leaves out pages you flip past and caps the time counted on any one page, so a page left open while you step away doesn't count as reading. Audiobooks count all the time they play.

### Supplements

A supplement keeps your place like any other file, but reading it never starts, resumes, or finishes a Read-through, and it doesn't count toward [last read](#last-read).

### Last Read

The page of a book you're reading or have paused shows when you last read it, such as **Last read 5 days ago**, and so does its card on the [Currently Reading page](#currently-reading-page). It's the latest time you read any of the book's main files during your current Read-through. Listening [imported from Audible](./importing-reading-history.md#from-audible) counts too, by its day alone.

**Mark as read** and **Mark as Did Not Finish** date the Read-through's end by the day you last read the book, not today, so a book you put down before the epilogue and close out a week later shows when you really stopped. With no reading sessions to go on, such as a book you marked **Start reading** and read elsewhere, they use today.

### Currently Reading Page

**Currently Reading** in a library's sidebar lists the books in that library you're reading, most recently read first. It works like **Books**, with the same search, filters, sort, and selection, except that its sort can't be saved as the library's default.

Paused books aren't listed until you resume them. To find them, filter **Books** by the **Paused** status.

### Your Time Zone

Starts and finishes are dated by the day in your time zone, under **Preferences > Reading > Time zone**. Shisho fills it in from your browser while it's unset. Changing it later, when you travel for example, doesn't change any date already recorded.

## To Read

**To Read** is your queue of books to read next, in the order you plan to read them. Open it from the top of the **Lists** page or **To Read** in the user menu. It sits with your lists and opens like one, but it isn't a list: it's yours alone, can't be shared, renamed, or deleted, and follows your reading as described below. It lists the books on it from every library you can access.

- **Add a book** from the status button on its page, or by checking **To Read** at the top of **Add to list**. A book joins at the end of the queue.
- **Reorder** by dragging books on the To Read page, as on an [ordered list](./lists.md#sorting-and-reordering). Dragging is available when the whole queue fits on one page of up to 100 books.
- **Remove a book** from any of the same places.

Starting a book, or marking it read, takes it off To Read. To plan a reread, add a book you have finished: it shows **To Read** again and opens at the start, and its earlier Read-throughs stay in the history.

To queue a whole [list](./lists.md), use [Copy to To Read](./lists.md#copying-to-to-read) on its page.

## Finding Books by Status and Rating

Your statuses and ratings are ways to browse, in a library's gallery and on any [list](./lists.md). Each user filters and sorts by their own.

- **Filter** has a **Reading status** picker, including **No status** for books you have never tracked, and a **Rating** range in quarter stars. Unrated books match only while both ends of the range are at **Any**.
- **Sort** offers **Reading status**, **Rating**, **Date finished**, and **Last read**. **Reading status** puts the books you're reading first. **Date finished** is the end date of your latest finished Read-through, so a book you abandoned has none. [Last read](#last-read) only applies to books you're reading or have paused. Books with no rating or date come last in either direction. Lists offer these as their own [sort options](./lists.md#sorting-and-reordering).

Filters apply before the gallery or list pages, so the count and every page hold only matching books. An ordered list can't be dragged into a new order while it's filtered.

A list's saved default sort can be by any of these. Each person viewing the list then sees it in the order of their own statuses, ratings, and dates. A library's saved default sort can be too, and it orders that library in the [OPDS](./opds.md) catalog and [eReader Browser](./ereader-browser.md) by your own statuses, ratings, and dates.

Reading apps can download your To Read queue and the books you're reading or have paused through the [OPDS catalog](./opds.md#catalog-structure).

## Reading History

Each time you read a book is a **Read-through**: when it started, when it ended, and whether you finished or abandoned it. Once a book has a Read-through, its page shows **Reading history** below its files, with every Read-through, newest first.

- **Edit dates** changes a Read-through's start and end dates. Clear a date you don't know. A Read-through you're still on has no end date.
- **Delete** removes a Read-through you logged by mistake. It no longer counts toward the history or the status, the reading time recorded during it is deleted with it, and this can't be undone. Deleting the one you're on is the same as **Mark as not started**.

### Reading History Page

**Reading History**, in the user menu, lists every Read-through you have, across every library. Filter by year, by **Finished**, **Did Not Finish**, or **Underway**, and with **Unlinked only** to see only Read-throughs that aren't on a book, such as those of books that were deleted, of books read in KOReader that you [dismissed](./koreader.md#books-shisho-doesnt-recognize), or of books you [imported](./importing-reading-history.md) that Shisho doesn't have. A year lists what you finished or didn't finish in it, or began in it when there's no end date, and what you were still reading. Each row's menu offers **Edit dates** and **Delete**, as on the book's page, **Change book**, and ways to start a reread or end a Read-through you're still on. **Import** brings in your history from [Goodreads, StoryGraph, or Audible](./importing-reading-history.md).

**Change book** links a Read-through to a book in any library you can access, moves it to another book, or unlinks it. Linking a Read-through you've ended leaves the book's place on To Read and where its files open as they are. If the book already has the same Read-through, the two become one.

When a book turns up that an unlinked Read-through might be of, one with the same ISBN, ASIN, or Goodreads ID, or failing that the same title and an author in common, Reading History suggests it under that Read-through. Shisho never links one on its own. **Not this book** stops suggesting that book for good, for every Read-through of the same book.

A Read-through with recorded time shows how many sessions it has. Select it to list each one, with where you read it. A book's page lists them the same way under **Reading history**, along with sessions that aren't part of any Read-through, such as listening again after finishing a book, under **Not in a Read-through**. Deleting a session can't be undone: its time stops counting toward your [Reading Stats](./reading-stats.md). A session [imported from Audible](./importing-reading-history.md#from-audible) comes back the next time you import your Audible history.

A book in a library you no longer have access to shows its title with no link or cover, marked **No access to this library**. Its Read-throughs still count, and you can still edit or delete them.

## Ratings

Rate a book with the stars next to its status, in quarter stars. Choose the **×** beside the stars to clear a rating. A rating doesn't depend on status, and rereading keeps it.

With the KOReader plugin, ratings sync with KOReader's stars, which are whole stars; see [Statuses and Ratings](./koreader.md#statuses-and-ratings).

## Merging and Deleting Books

When [merging books](./managing-books-and-files.md#merging-books) removes a book, every user's reading history moves to the book it merged into. The merged book keeps its own rating and place on To Read, taking a removed book's only when it has none. If both books were being read, the two Read-throughs become one, starting on the earlier start date.

Moving only some of a book's files moves no reading data. A user who loses access to a library keeps their reading data, and sees it again if their access returns.

Deleting a book, or the library it's in, keeps every user's Read-throughs of it, with the book's title and authors as they were. They stay on [Reading History](#reading-history-page) marked **Unlinked** and keep counting until the user deletes them. Ratings and places on To Read are deleted with the book. Adding the same book again starts it with no history; Reading History suggests it for those Read-throughs, and linking each one gives them back.
