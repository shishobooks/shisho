# Tracking Your Reading

Each user can record their reading of a book, rate it, and look back at its history. This record is private: other users, admins included, never see your statuses, history, or ratings.

## Reading Status

A book's **Reading Status** shows on its page, next to its actions, and as a bookmark hanging from the top of its cover, on its page and on its card wherever books are listed. Each status has its own bookmark color and icon, and hovering over the bookmark names it. It is one of:

| Status                | Meaning                                                                                                          |
| --------------------- | ---------------------------------------------------------------------------------------------------------------- |
| **Currently Reading** | You started the book and haven't finished or abandoned it.                                                       |
| **Paused**            | You started the book and set it aside for now.                                                                   |
| **To Read**           | The book is on your [To Read](#to-read) queue.                                                                   |
| **Read**              | The last time you read the book, you finished it.                                                                |
| **Did Not Finish**    | The last time you read the book, you abandoned it.                                                               |
| **Reference**         | You dip into the book rather than read it through, such as a cookbook or a textbook. See [Reference Books](#reference-books). |

A book you have never tracked has no status and no bookmark.

The status follows your history. A book you are reading or have paused shows that, whatever happened before. Otherwise a book on To Read shows **To Read**, even if you have read it before. Otherwise a book you marked **Reference** shows that, even if you finished or abandoned it before. Otherwise it shows how your latest Read-through ended, where latest means the latest end date. A Read-through with no end date counts as older than any dated one, so editing or deleting a Read-through can change the status.

## Changing the Status

On a book's page, open the status button (**Track reading** on a book you haven't tracked) and choose an action. The menu offers only the actions that make sense from the current status:

- **Add to To Read** or **Remove from To Read** puts the book at the end of your [To Read](#to-read) queue or takes it off. It isn't offered while you're reading the book or have paused it.
- **Start reading** begins a new Read-through dated today. It's called **Read again** once you have read the book before, and the earlier Read-throughs stay in the history.
- **Pause** sets aside the book you're reading. **Resume** picks it back up with its original start date.
- **Mark as read** finishes your current Read-through, dated [the day you last read it](#last-read). With nothing underway, it records a finished Read-through that ended today with no start date, for a book you read before you used Shisho.
- **Mark as Did Not Finish** ends your current Read-through as abandoned, dated the same way.
- **Mark as not started** takes back your current Read-through, as if you had never started it: it's deleted from the history, every main file of the book opens at the start again, and a book that left To Read when you started it goes back to its place there.
- **Mark as Reference** and **Remove from Reference** set and clear [Reference](#reference-books).

"Today" is the date in [your time zone](#your-time-zone) when you choose the action. To correct a date afterwards, use **Edit dates** in [Reading History](#reading-history).

### Changing Many Books at Once

To fix the status of many books together, such as books a device's reading history marked **Currently Reading** that you finished long ago, select them in a library gallery or on the [Currently Reading page](#currently-reading-page) and open **Reading** on the selection toolbar (in **Actions** on a phone):

- **Mark as read** does what it does on one book for each selected book. Books already **Read** are skipped, so they don't gain a second finished Read-through.
- **Mark as not started** does what it does on one book for each selected book you're reading or have paused, after you confirm how many Read-throughs it deletes. Other books are skipped.
- **Mark as Reference** does what it does on one book for each selected book. When any of them are being read or paused, you confirm first, told how many Read-throughs it deletes. Books already **Reference** are skipped.
- **Remove from Reference** does what it does on one book for each selected **Reference** book. Other books are skipped.

A message says how many books changed and how many were skipped.

## Reference Books

Some books you dip into rather than read through: a cookbook opened for one recipe, a textbook for one chapter, an anthology for one story. Mark such a book **Reference** so a visit doesn't leave it **Currently Reading** for days and then force you to call it **Read** or **Did Not Finish**. Reference is your own choice for the book, like your rating: other users see their own status.

**Mark as Reference** in the status menu:

- takes the book off To Read;
- turns your current Read-through, paused or not, into plain reading sessions. The Read-through is deleted from your [reading history](#reading-history) and can't be restored, but the reading time recorded during it still counts toward your [Reading Stats](./reading-stats.md), and every file keeps its place. Because this deletes a Read-through, Shisho asks you to confirm first. With no Read-through underway, it applies right away.

While a book is **Reference**:

- Reading it in Shisho or on a device moves your place and adds reading time, but never starts, finishes, or resumes a Read-through. Reaching the last page doesn't mark it read, and **Undo** on an earlier automatic finish is refused.
- It never shows on the [Currently Reading page](#currently-reading-page).
- Its earlier finished and abandoned Read-throughs stay in the history and keep counting in Reading Stats, so a textbook you finished in 2024 still counts in 2024.
- Only your own choices in Shisho change its status. [KOReader](./koreader.md#statuses-and-ratings) and a [Kobo](./kobo-sync.md#reading-progress) can't, though their reading time and place still come through.
- You can still rate it.

To stop treating a book as Reference, choose another status. **Mark as read**, **Add to To Read**, and **Start reading** (**Read again** on a book you read before) each clear it, and starting sends the book's main files back to the start, as it always does. **Remove from Reference** clears it and records nothing: the book shows **Read** or **Did Not Finish** again if you read it before, or no status if you never did, and a book you never read starts a Read-through the next time you turn past its first page.

A status chosen in the [Shisho app](./shisho-app.md#your-reading-record) while it was offline counts from when you chose it, so a later choice made elsewhere wins when the app syncs.

## Reading on Devices

[KOReader](./koreader.md) and a [Kobo](./kobo-sync.md#reading-progress) can sync your reading with Shisho, which starts, resumes, and finishes Read-throughs, with the same [rereading](#starting-and-finishing-automatically) rule as reading in Shisho.

- **KOReader** starts and finishes a book by where you are in it, as the Shisho reader does. With the [KOReader plugin](./koreader.md#sync-reading-with-the-plugin), reading done offline is dated by when you read it: a book you start offline starts on the day you read it. The plugin also syncs KOReader's own [statuses and stars](./koreader.md#statuses-and-ratings) both ways, so finishing, pausing, or rating a book in KOReader counts in Shisho, and so does opening one for the first time, which KOReader counts as reading it.
- **A Kobo** says outright when you are reading a book and when you finish it, so opening a book on the Kobo starts it even on its first page, and a finish from the Kobo is never undone the way an automatic finish can be.
- **The [Shisho app](./shisho-app.md)** follows the same rules as the Shisho reader and the web player, and reading or listening done offline is dated by when you did it.

### Moving Between Readers

Your place carries between the Shisho reader, KOReader, and a Kobo in every direction:

- **EPUB and KePub books** carry the exact spot between the Shisho reader, the Shisho app, and KOReader, whether KOReader holds the book as an EPUB or as a KePub. A book you read in KOReader opens in the Shisho reader and the Shisho app where KOReader left off, and KOReader offers to jump to where you stopped in either of them.
- **On a Kobo**, places are estimates within the chapter. The Kobo opens at the sentence nearest where you were, usually within a page or two, and the Shisho reader, the Shisho app, and KOReader open at or near the sentence the Kobo was on. This needs the Kobo to hold the book as a KePub.
- **Comics and PDFs** carry the page.
- **MOBI and AZW3 books** don't carry between the Shisho reader and KOReader: KOReader shows no progress for a place the Shisho reader saved.
- **A KOReader copy you [linked](./koreader.md#books-shisho-doesnt-recognize)** carries only its percentage, since its file isn't the one in your library: the Shisho reader and your other devices open the book at that percentage.

When the exact spot can't be found, such as a place saved before the file was replaced with another edition, the book opens nearby: in the same chapter when the chapter is still there, and at the same percentage of the book when it isn't.

The Shisho reader and the Shisho app measure how far through an EPUB you are by its text, so they agree on the percentage at the same spot, give or take the page on screen. KOReader and a Kobo count their own pages, which can put them a point or two away from Shisho's at the same spot.

If you switch between KOReader and another device, such as the Shisho app, set the KOReader plugin's **Turn Wi-Fi on to sync** to **When going to sleep and waking**. KOReader then sends your place each time the e-reader sleeps and checks for a newer one each time it wakes or you open a book, at some cost in battery. [Your Place](./koreader.md#your-place) covers what it does.

### Reading Time From Devices

Reading time from KOReader with the plugin and from the Shisho app, and listening time from the Shisho app, are measured. Elsewhere, Shisho estimates it:

- **KOReader with the plugin** sends the time its statistics recorded on each page. A break of more than ten minutes starts a new session, and a session's time counts only the time spent on its pages, so it can be shorter than the span from its start to its end. KOReader's statistics also leave out a page you turned past in under 5 seconds and count at most 2 minutes on any one page, by default; both are **Read page duration limits** under **Reading statistics > Settings** in KOReader.
- **KOReader without the plugin**, using progress sync, doesn't report how long you read. A session runs from when KOReader pulls your position on opening a book to its last push before you close it.
- **A Kobo** counts the minutes it spends on each book. Each time it reports more, the extra minutes become one session that ends when the Kobo reported them, so reading over a few days with Wi-Fi off becomes one session.
- **The Shisho app** times reading as the [Shisho reader](#reading-time) does. Leaving the app or locking the phone ends a session too, and coming back within 30 seconds continues it.
- **The Shisho app** times listening on the phone. A session counts only the time playing. Each pause sends the session so far, so it shows here moments later, or when the phone next connects. Playing again within 5 minutes of a pause or phone call continues the same session; a longer break starts a new one.

A session that reaches Shisho late belongs to the Read-through you were on when it started, or to none if you weren't reading the book then, and counts toward your reading time either way.

## Reading in Shisho

Every reader keeps your place and your reading history current as you read or listen, with nothing to click: EPUB, KePub, MOBI, and AZW3 books, CBZ comics, PDFs, and M4B audiobooks. [Reading and Playback](./reading-and-playback.md) covers the reader itself.

### Resuming Where You Left Off

A book opens where you stopped reading it. Each file of a book keeps its own place, and each user has their own, so listening to a book's audiobook doesn't move your page in its ebook. Each file with a saved place shows how far through it you are, as a ring with the percentage, on the book's page and on the file's own page. While you're reading a book, its bookmark shows your progress through the book in place of its icon: the furthest you've reached in any of its main files. Wherever books are listed, a bar sits under its cover showing the same progress.

- The ebook reader saves your place a few seconds after you turn pages, and right away when you switch to another tab or close the reader.
- The comic and PDF reader saves each page you turn to. In the **Scrolled** flow, it saves every few seconds as you scroll, and right away when you switch to another tab or close the reader. A link to a page, such as a shared `?page=` link, a page thumbnail, or a chapter, opens that page and saves it as your place, but doesn't start or finish the book until you turn a page.
- The audiobook player saves every 15 seconds while playing, and right away when you pause or seek.
- Reading the same book in two browsers, the place you reached most recently wins, so opening the book on your laptop after reading on your phone continues from the phone's place.
- **Read again**, or deleting the Read-through you're on from **Reading history**, sends every main file of the book back to the start.
- To send one file back to the start, choose **Clear saved position** from the file's actions menu, on the book's page or the file's own page. Your status and reading history stay as they are, and an automatic finish in that file can no longer be undone by going back. A KOReader or Kobo that has the book keeps its own place, and sends it to Shisho again the next time you read the book there.

### Starting and Finishing Automatically

- **Starting**: turning past the first page of a book you have never read, or listening to 5 seconds of its audiobook in one sitting, starts a Read-through dated today, as **Start reading** would, and takes the book off To Read. Opening a book and closing it without turning a page changes nothing, and neither does seeking around an audiobook, short of its last 60 seconds, or listening to less than 5 seconds of it, as when you press play by accident. Sittings don't add up, but pausing for under 5 minutes doesn't end one. The seconds that start a Read-through count toward it, and the Read-through is dated from when you started listening.
- **Rereading**: a book you have read or abandoned starts again only when you choose **Read again**, or when you've added it back to To Read to plan a reread. Otherwise you can open it to look something up, and only your place in it is saved.
- **Resuming**: turning a page of a paused book, or listening to 5 seconds of it in one sitting, makes it **Currently Reading** again.
- **Finishing**: reaching the last page finishes the Read-through, dated today. An audiobook finishes when playback ends or you're within its last 60 seconds, so end credits don't stop it being marked read. A message says **Marked as read**, with stars to rate the book and **Undo**, which makes it **Currently Reading** again.
- **Peeking at the end**: going back before the end within 15 minutes of an automatic finish, in the reader that finished it, undoes it, so jumping to the end to look at the back matter doesn't mark the book read. A finish you chose with **Mark as read** is never undone this way, and neither is one from another reader or device, or one in a file whose saved position you cleared since. After 15 minutes, the book stays **Read**.

### Reading Time

The Shisho reader times each page you read. A page counts once you've been on it for 5 seconds, so pages you flip past add nothing, and counts for at most 2 minutes, so a page left open while you step away doesn't count as reading. These are KOReader's defaults, so time read in either adds up the same way. In the **Scrolled** flow, each screenful you scroll through counts as a page. A session ends after 5 minutes with no input, when you switch to another tab, or when you close the reader. Audiobooks count all the time they play.

### Supplements

A supplement keeps your place like any other file, and shows how far through it you are, but reading it never changes the book's status: it doesn't start, resume, or finish a Read-through. Starting a Read-through doesn't send a supplement back to the start either. Supplements don't count toward [last read](#last-read).

### Last Read

The page of a book you're reading or have paused shows when you last read it, such as **Last read 4 hours ago** or **Last read 5 days ago**, and so does its card on the [Currently Reading page](#currently-reading-page). Hovering over it shows the exact date and time. Last read is the latest time you read any of the book's main files during your current Read-through. Opening a place from a link, such as a page thumbnail or a shared `?page=` link, doesn't count as reading. A book you have read or abandoned shows no last read, even if you open it again to look something up.

**Mark as read** and **Mark as Did Not Finish** date the Read-through's end by the day you last read the book, not today, so a book you put down before the epilogue and close out a week later shows when you really stopped. With no reading sessions to go on, such as a book you marked **Start reading** and read elsewhere, they use today.

### Currently Reading Page

**Currently Reading** in a library's sidebar lists the books in that library you're reading, most recently read first. It works like **Books**, with the same search, filters, sort, and selection, except:

- Each card shows when you last read the book.
- There's no **Reading status** filter, since the page is already one status.
- Sorting here can't be saved as the library's default.

Paused books aren't listed until you resume them. To find them, filter **Books** by the **Paused** status.

### Your Time Zone

Starts and finishes are dated by the day in your time zone, under **Preferences > Reading > Time zone**, whether you choose them from the status menu or they happen as you read. Shisho fills it in from your browser while it's unset. Changing it later, when you travel for example, doesn't change any date already recorded.

## To Read

**To Read** is your queue of books to read next, in the order you plan to read them. Open it from the top of the **Lists** page, the top of the lists in the library picker, or **To Read** in the user menu. It sits with your lists and opens like one, but it isn't a list: it's yours alone, can't be shared, renamed, or deleted, and follows your reading as described below. It lists the books on it from every library you can access.

- **Add a book** from the status button on its page, or by checking **To Read** at the top of **Add to list**, on the book's page or its card wherever books are listed. A book joins at the end of the queue.
- **Reorder** by dragging books on the To Read page, as on an [ordered list](./lists.md#sorting-and-reordering). Dragging is available when the whole queue fits on one page of up to 100 books.
- **Remove a book** from any of the same places.

A queued book's page shows its place beside the status button, such as **#3 on To Read**, counting only books you can access. Choose it to open To Read. The **Lists** tab of the page's Related panel also shows To Read first, up to its first 100 books.

Starting a book, or marking it read, takes it off To Read. To plan a reread, add a book you have finished: it shows **To Read** again and opens at the start, and its earlier Read-throughs stay in the history.

To queue a whole [list](./lists.md), use [Copy to To Read](./lists.md#copying-to-to-read) on its page.

Reading apps can download from your queue through the [OPDS catalog](./opds.md#catalog-structure).

## Finding Books by Status and Rating

Your statuses and ratings are ways to browse, in a library's gallery and on any [list](./lists.md). Each user filters and sorts by their own.

- **Filter** has a **Reading status** picker, where you can choose one or more statuses, and **No status** for books you have never tracked. A book matching any chosen status shows. Below it, the **Rating** slider sets a range in quarter stars: drag the left end up to set the lowest rating, and the right end down to set the highest. An end left at its edge, marked **Any**, sets no limit on that side. Unrated books match only while both ends are at **Any**.
- **Sort** offers **Reading status**, **Rating**, **Date finished**, and **Last read**.
  - **Reading status** orders books Currently Reading, Paused, To Read, Read, Did Not Finish, Reference, then books with no status, so the books you're reading come first. Reverse it to put them last. Add another level, such as **Date added**, to order books with the same status.
  - **Rating**, **Date finished**, and **Last read** start highest and latest first. Date finished is the end date of your latest finished Read-through; a book you abandoned, or finished with no end date, has none. [Last read](#last-read) only applies to books you're reading or have paused. Books with no rating or date come last in either direction.
  - A list's sort menu offers **Currently Reading First**, **Currently Reading Last**, **Rating (high to low)**, **Rating (low to high)**, **Recently Finished**, and **Earliest Finished**.

Filters apply before the gallery or list pages, so the count and every page hold only matching books. An ordered list can't be dragged into a new order while it's filtered.

A list's saved default sort can be by any of these. Each person viewing the list then sees it in the order of their own statuses, ratings, and dates. A library's saved default sort can be too, and it orders that library in the [OPDS](./opds.md) catalog and [eReader Browser](./ereader-browser.md) by your own statuses, ratings, and dates.

Reading apps can download the books you're reading, or have paused, through the [OPDS catalog](./opds.md#catalog-structure).

## Reading History

Each time you read a book is a **Read-through**: when it started, when it ended, and whether you finished or abandoned it. Once a book has a Read-through, its page shows **Reading history** below its files, with a summary such as "Read twice, last finished Mar 2024" and every Read-through, newest first.

- **Edit dates** changes a Read-through's start and end dates. Choose **Clear** in a date's calendar if you don't know it, and **Today** for today. Dates after today can't be picked. A Read-through you're still on has no end date.
- **Delete** removes a Read-through you logged by mistake. It no longer counts toward the history or the status, the reading time recorded during it is deleted with it, and this can't be undone. Deleting the one you're on is the same as **Mark as not started**.

The status and summary update after each change.

### Reading History Page

**Reading History**, in the user menu, lists every Read-through you have, across every library, newest first: the ones you're on, then by end date. Each row shows the book's cover, title, and authors, how the Read-through ended, and its dates. Filter by **Finished**, **Did Not Finish**, or **Underway**, and with **Removed from library** to see only Read-throughs of books that were deleted.

Each row's menu offers:

- **Edit dates** and **Delete**, as on the book's page.
- **Start a reread** for a book you can still open and aren't reading now.
- **Mark as finished** and **Mark as Did Not Finish** for a Read-through you're still on, dated the way the status menu dates them.

A Read-through with recorded time shows how many sessions it has, such as **8 sessions**. Select it to list each one, with its date, times, length, how far through the book it took you, and where you read it, naming the Device it came from. A book's page lists them the same way under **Reading history**. Deleting a session can't be undone: its time stops counting toward your [Reading Stats](./reading-stats.md). To delete one, select the trash can beside it and confirm.

A book in a library you no longer have access to shows its title with no link or cover, marked **No access to this library**. Its Read-throughs still count, and you can still edit or delete them.

[Reading Stats](./reading-stats.md) sums up these Read-throughs, and the time you spent on them, by year.

## Ratings

Rate a book with the stars next to its status, in quarter stars from a quarter star to five stars. The rating's number shows beside the stars. Hovering over them previews, in paler stars and with its number, the rating a click would set, and the stars turn solid once it's saved. Click or drag across the stars, or focus them and use the arrow keys. Choose the **×** beside the stars to clear a rating.

Your rating also shows in the bottom-left corner of the book's card wherever books are listed.

A rating doesn't depend on status. You can rate a book you abandoned or one you never marked read, and rereading keeps your rating.

With the KOReader plugin, ratings sync with KOReader's stars, which are whole stars; see [Statuses and Ratings](./koreader.md#statuses-and-ratings).

## Merging and Deleting Books

When [merging books](./managing-books-and-files.md#merging-books) removes a book, every user's reading history moves to the book it merged into:

- The merged book keeps its own rating and its place on To Read. When it has none, it takes those of a removed book, the one added to Shisho first if several have one.
- If both books were being read, the two Read-throughs become one, starting on the earlier start date.
- Whether the merged book is [Reference](#reference-books) follows whichever book you chose a status for more recently. Merging never deletes a Read-through to keep Reference, so a merged book you're reading or have on To Read stops being Reference.

Moving only some of a book's files moves no reading data. A user who loses access to a library keeps their reading data, and sees it again if their access returns.

Deleting a book, or the library it's in, keeps every user's Read-throughs of it, with the book's title and authors as they were. They stay on [Reading History](#reading-history-page) marked **Removed from library**, with no link, and keep counting until the user deletes them. A Read-through that was underway stays underway until the user marks it finished or Did Not Finish, or deletes it. Ratings and places on To Read are deleted with the book. Adding the same book again starts it with no history.
