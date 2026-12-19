# Importing Reading History

If you tracked your reading on Goodreads or StoryGraph, you can bring that history into Shisho: when you started and finished each book, the books you didn't finish, what you're reading now, your ratings, what you want to read, and your shelves. If you listened on Audible, you can bring in the books you listened to and the time you spent listening, day by day. Each user imports their own, and it stays as private as the rest of your [reading history](./reading-tracking.md#reading-history).

Open **Reading History** in the user menu and select **Import**. Nothing is added until you've reviewed the whole export and applied it, and Shisho doesn't keep the file.

## Getting Your Export

- **Goodreads**: open **My Books**, choose **Import and export**, then **Export Library**. Download the CSV file once it's ready.
- **StoryGraph**: open **Manage Account**, choose **Export StoryGraph Library**, then **Generate export**. Download the CSV file once it's ready.
- **Audible**: request your Audible data on [Amazon's data request page](https://www.amazon.com/hz/privacy-central/data-requests/preview.html). Amazon asks you to confirm the request by email, and the data can take up to a month to arrive, so ask well before you want to import. Download `Audible.zip` once it's ready.

Upload the file as it downloaded. Shisho tells which service it came from, and refuses any other file.

From Audible's zip, Shisho opens only your listening history and your library list, and nothing else in it. Safari on a Mac unzips downloads, so zip the folder again before uploading it, or upload `Listening History.csv` from inside it on its own. That file has no authors, so a book whose ASIN isn't in Shisho is matched by title alone and isn't a sure match: check each one in the review.

## What Comes In

### From Goodreads and StoryGraph

| From the export | In Shisho |
|-----------------|-----------|
| A book you read | A finished [Read-through](./reading-tracking.md#reading-history) for each time you read it |
| A book you didn't finish | A Read-through ended as **Did Not Finish** |
| A book you're reading now | A Read-through underway, or paused when StoryGraph says it is |
| Your star rating | The book's [rating](./reading-tracking.md#ratings), only when you haven't rated it in Shisho |
| Your to-read shelf | The end of your [To Read](./reading-tracking.md#to-read), in Goodreads' shelf order or the order you added books on StoryGraph |
| Your Goodreads shelves or StoryGraph tags | [Lists](./lists.md), one per shelf, or your own List of the same name |

Goodreads keeps only the day you last finished a book. Its Read-throughs come in with no start date, and earlier times you read the same book come in with no dates at all. StoryGraph keeps the start and finish of each time you read a book, and they come in as they are. You can [edit the dates](./reading-tracking.md#reading-history) afterward.

A book you've already read, are reading now, or marked [Reference](./reading-tracking.md#reference-books) isn't added to To Read, and one already there keeps its place. Goodreads' read, currently-reading, and to-read shelves, and any other shelf a book can be on only one of, are statuses rather than shelves, so they don't become Lists.

To Read and Lists hold books in your libraries, so a book Shisho doesn't have is left off both. A shelf that adds to a List you've [shared](./lists.md#sharing) shows its books to the people you shared it with.

Reviews and notes aren't imported.

### From Audible

Audible's export holds every stretch you listened, with its day, how long you listened, and where you were in the book. It has no ratings or shelves.

| From the export | In Shisho |
|-----------------|-----------|
| A book you finished | A finished [Read-through](./reading-tracking.md#reading-history) for each time you listened to it all the way through, from the day you began to the day you finished |
| A book you stopped partway | A Read-through ended as **Did Not Finish**, or one still underway, as you choose in the review |
| Each stretch of listening | A reading session, with **Audible** as where you listened |
| Listening to part of a finished book again, such as going back for a chapter | Listening time, with no new Read-through, unless you make it one in the review |
| A book Audible sells in numbered parts, such as "1 of 3" | One Read-through, finished once every part is |

Audible doesn't record the time of day, so these sessions are listed by their day alone and stay on that day whatever your time zone. They count toward your [Reading Stats](./reading-stats.md#time) on that day.

Samples and previews are left out. So are titles you listened to for under five minutes in all, which the review lists under **Left out**, where you can bring any of them in.

## Reviewing the Import

Shisho looks for each book in every library you can access, and groups the export by how sure each match is. Check the matches, choose a book where it found more than one, and confirm or skip every book before you apply. Your choices are saved as you make them, so you can leave the review and come back to it from **Import**. You can have one import in review at a time.

When several entries in the export match the same book, such as two editions of it, they're reviewed together as that book, and the review shows what the book ends up with once all of them are in.

Skipping a book leaves it out of this import and changes nothing Shisho already has for it. Untick a shelf to leave it out.

When Shisho already has a Read-through that's the same as one in the export, the two become one, and Audible's listening joins it. Where their dates differ, Shisho's are kept unless you choose the export's. A Read-through with no dates, such as one from Goodreads or StoryGraph, is taken to be the same as one with dates that ended the same way, so it gains those dates instead of counting twice, whichever you import first. The review shows each pairing, and you can keep the two separate.

To check an Audible book's dates before choosing, select **Show sessions** under its listening to see each session's day and how far it went, such as a start that stayed at 0% weeks before you really began.

Audible titles matched to the same book combine into one Read-through when their titles say which part they are. Titles without part numbers, such as two editions, stay separate. Use the switch on the book's card to combine or separate them.

Where Shisho worked out that you finished an Audible book, select **Change how it ended** to make it **Did Not Finish** or still listening instead.

For an Audible book you stopped partway, choose whether you gave up on it (**Did Not Finish**) or are still listening. Shisho doesn't choose for you, and you can't confirm the book until you answer. It doesn't ask when a Read-through you already have over those days has ended, and goes by that one instead. Your answer is kept, so a later import asks again only when there's new listening of that book.

## Books Shisho Doesn't Have

A book that matches nothing comes in as unlinked Read-throughs on [Reading History](./reading-tracking.md#reading-history-page), with its rating or its Audible listening, when you choose **Keep unlinked** for it. They count toward your [Reading Stats](./reading-stats.md) totals. When the book turns up in a library, Reading History suggests it, and linking it brings the listening and the rating too, unless you've already rated that book.

## Importing Again

You can import again whenever you like, such as after reading more on another service or requesting a newer Audible export. What Shisho already has is matched rather than added twice, so only what's new comes in. From Audible, that's only listening Shisho doesn't have yet, and a book you've finished since your last import finishes the Read-through that was underway instead of adding another. A Read-through that came in goes to the same book next time, including one you moved to another book with **Change book**, or an unlinked one you linked to a book. One you said was the same as one Shisho had isn't asked about again, whichever dates you kept, and two you kept separate stay separate. How an Audible book ended, its combined parts, and a title you brought in stay as you left them. If you later change a Read-through's dates yourself, the next import asks about that one again.

A Read-through or reading session you deleted after importing comes back. Skip its book in the review to keep it out. The same goes for a book you took off To Read or out of a List.

**Reading History** lists each import you've applied, with what it brought in.
