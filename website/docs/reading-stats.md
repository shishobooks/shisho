# Reading Stats

**Reading Stats**, in the user menu, sums up your own reading for one year or for all time. It's private: other users, admins included, never see it.

It has two tabs. **Overview** sums up one year: it opens on the current year, and the range picker offers every year you have reading in, plus **All time**. [Calendar](#calendar) shows your reading day by day. **Manage reading history** opens [Reading History](./reading-tracking.md#reading-history-page), where you can fix dates or delete a Read-through that shouldn't count.

Everything here comes from your [reading history](./reading-tracking.md#reading-history): the Read-throughs you start and end, and the time each reader records as you read.

## Summary

| Figure             | What it counts                                                                                                            |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------- |
| **Books finished** | Read-throughs you finished in the range, counted on the day each ended. A book you finished twice counts twice.           |
| **Did Not Finish** | Read-throughs you abandoned in the range, counted on the day each ended.                                                  |
| **Reading time**   | Time spent reading ebooks, comics, and PDFs.                                                                              |
| **Listening time** | Time spent listening to audiobooks, kept apart from reading time.                                                         |
| **Words read**     | How far you read through books with a [word count](./supported-formats.md#word-count) in the range.                       |
| **Average Rating** | The average of your current ratings of the books you finished in the range, each book once.                               |

A Read-through with no end date has no year, so it counts only under **All time**.

## Time

Reading and listening time includes every session in the range, whether or not it belongs to a Read-through, so time spent looking something up in a book you already finished counts too.

Time is split into days in your time zone, under **Preferences > Reading > Time zone**, or in UTC while it's unset. Changing your time zone moves time to the days it fell on in the new zone, but never moves a Read-through's start or end date. Listening [imported from Audible](./importing-reading-history.md#from-audible) knows only its day, so it counts on that day in any time zone.

**Kobo time, CrossPoint time, CrossInk time with its [Reading Stats setting](./crosspoint.md#reading-stats-on-crossink) off, and KOReader time without the [KOReader plugin](./koreader.md#sync-reading-with-the-plugin), is estimated.** [Reading Time From Devices](./reading-tracking.md#reading-time-from-devices) explains how. KOReader time the plugin sends, and CrossInk time with its Reading Stats setting on, is measured.

## Pace

**Pace** shows how fast you read and listen, for each kind you have enough timed reading of:

- **Ebooks**: words per minute in EPUB, KePub, MOBI, and AZW3 books that have a [word count](./supported-formats.md#word-count).
- **Comics**: pages per hour in CBZ files.
- **PDFs**: pages per hour, kept apart from comics since pages of text take far longer.
- **Audiobooks**: how fast you get through the recording, where **1.5× real time** means 90 minutes of audio in an hour.

Only timed sessions count toward Pace: those from the Shisho reader and player, the Shisho app, the [KOReader plugin](./koreader.md#sync-reading-with-the-plugin), CrossInk with its Reading Stats setting on, a Kobo, and listening imported from Audible when Shisho has the audiobook. KOReader time without the plugin, CrossPoint time, and CrossInk time with that setting off, is left out. A session far faster or slower than your usual pace, such as a jump to the end of a book or a book left open while you were away, is left out too. A kind shows no pace until you have five timed sessions of it that moved forward in a book.

Your reading history shows the pace of each Read-through and reading session by the same rules, so a session without a pace doesn't count toward Pace, and a Read-through without one has no session that does.

## Charts and Breakdowns

- **Books finished by month** and **Reading and listening by month**: books finished and time spent in each month of the year. Under **All time**, they become **by year**.
- **Genres**, **Tags**, and **Authors**: how many books you finished under each, using the book's current genres, tags, and authors. A book with several genres counts once under each, so their percentages can add up to more than 100%.
- **Kind**: how many books you finished as ebooks, comics, or audiobooks, from the files you read them in.
- **Ratings**: how many of the books you finished have each rating.
- **Where you read**: reading time in the **Shisho web reader**, listening time in the **Shisho web player**, listening you imported from Audible as **Audible**, and time on each of your devices, by name. Time from a device you've since removed shows as **Kobo**, **KOReader**, **CrossPoint**, **CrossInk**, **Shisho app reader**, or **Shisho app player**.

Select a row in **Genres**, **Tags**, **Authors**, **Kind**, or **Ratings** to list only those books under [Finished](#finished), such as the fantasy you read this year. Rows from different breakdowns combine, so a genre and a rating list the books that match both.

## Finished

Every book you finished in the range, latest first, with the date you finished it, how many days it took, the time recorded for that Read-through, its pace, and your rating. A book you finished twice is listed twice.

A book that was deleted from Shisho, or that you [imported](./importing-reading-history.md) and Shisho doesn't have, shows as **Unlinked**, and one in a library you no longer have access to shows as **No access to this library**. Both still count toward your totals and time, but an unlinked book has no genres, tags, authors, or rating to count in the breakdowns. To count one in them, link its Read-through to a book with **Change book** on [Reading History](./reading-tracking.md#reading-history-page).

## Calendar

The **Calendar** tab isn't tied to the range picker.

**Reading by day** is a heatmap of the last 12 months, or of a calendar year you pick beside it. Select a square to open that day in the calendar below.

The calendar shows one month, with a bar for every book you read each day and a check on the day you finished a book. A Read-through you logged by hand, with no recorded time, shows only its check. A book deleted from Shisho still shows, by the title it had. So does a book you [dismissed](./koreader.md#books-shisho-doesnt-recognize) on a KOReader Device's page, by the title KOReader knows it by, until you link it.

Select a day to see each session: when it started and ended in your time zone, how far through the book it took you, your pace, and where you read it. Sessions imported from Audible show no time of day.

You can delete a session that wasn't really reading, such as a book left open overnight. Deleting a session can't be undone: its time leaves your totals, the heatmap, the calendar, and the time shown under [Finished](#finished). Only a session [imported from Audible](./importing-reading-history.md#from-audible) comes back, the next time you import your Audible history. To delete one, select the trash can beside it in a day's list and confirm. A Read-through's sessions can also be deleted from [Reading History](./reading-tracking.md#reading-history-page).
