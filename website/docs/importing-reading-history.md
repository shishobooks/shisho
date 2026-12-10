# Importing Reading History

If you tracked your reading on Goodreads or StoryGraph, you can bring that history into Shisho: when you started and finished each book, the books you didn't finish, what you're reading now, and your ratings. Each user imports their own, and it stays as private as the rest of your [reading history](./reading-tracking.md#reading-history).

Open **Reading History** in the user menu and select **Import**. Nothing is added until you've reviewed the whole export and applied it, and Shisho doesn't keep the file.

## Getting Your Export

- **Goodreads**: open **My Books**, choose **Import and export**, then **Export Library**. Download the CSV file once it's ready.
- **StoryGraph**: open **Manage Account**, choose **Export StoryGraph Library**, then **Generate export**. Download the CSV file once it's ready.

Upload the file as it downloaded. Shisho tells which service it came from, and refuses any other file.

## What Comes In

| From the export | In Shisho |
|-----------------|-----------|
| A book you read | A finished [Read-through](./reading-tracking.md#reading-history) for each time you read it |
| A book you didn't finish | A Read-through ended as **Did Not Finish** |
| A book you're reading now | A Read-through underway, or paused when StoryGraph says it is |
| Your star rating | The book's [rating](./reading-tracking.md#ratings), only when you haven't rated it in Shisho |

Goodreads records only the day you finished a book, and only for your latest read. Its Read-throughs come in with no start date, and earlier rereads come in with no dates at all. StoryGraph records each read's start and finish, and they come in as they are. You can [edit the dates](./reading-tracking.md#reading-history) afterward.

Your to-read shelf, other shelves and tags, reviews, and notes aren't imported.

## Reviewing the Import

Shisho looks for each book in every library you can access: first by ISBN, ASIN, or Goodreads ID, then by the same title and an author in common. When the export says you listened to the audiobook, a book with an audiobook file is preferred; an ebook or print edition prefers one with an ebook file. The review lists the books in four groups:

- **Needs a choice**: the book matched more than one book in Shisho, or needs you to decide something before it comes in.
- **Suggested matches**: matched by title and author. Check each is the right book.
- **Matched**: matched by ISBN or another identifier.
- **Staying unlinked**: nothing matched.

Each group's **Confirm all** confirms every book in it that's ready. For any single book, **Change** points it at another book, or leaves it unlinked, and **Skip** leaves it out. **Apply** brings everything in at once, after every book is confirmed or skipped.

Your choices are saved as you make them, so you can leave the review and come back to it from **Import**. **Discard** throws the import away without bringing anything in. You can have one import in review at a time.

### Read-Throughs You Already Have

A read the export has and Shisho already has becomes one Read-through, with any missing dates filled in. When the two have different dates, Shisho's are kept unless you choose **Use Goodreads's dates** (or StoryGraph's) for that book, or for every book at once above the groups.

When a book already has a Read-through of the same kind with dates that don't overlap the export's, the review asks whether they're the same one. Unless you say they are, the export's comes in as another Read-through.

A book you're reading in the export that's a [Reference book](./reading-tracking.md#reference-books) in Shisho asks what to do with that read: mark it finished, mark it Did Not Finish, or remove Reference. A book you've finished in Shisho since the export says you started it is flagged, because importing it starts it again; skip it if the export is out of date.

## Books Shisho Doesn't Have

A book that stays unlinked comes in as unlinked Read-throughs on [Reading History](./reading-tracking.md#reading-history-page), with its rating. They count toward your [Reading Stats](./reading-stats.md) totals. When the book turns up in a library, Reading History suggests it, and linking it brings the rating too, unless you've already rated that book.

In the review, **Change** can also add a book to unlinked Read-throughs you already have of it, such as one from an earlier import or a book that was deleted.

## Importing Again

You can import again whenever you like, such as after reading more on another service. Anything Shisho already has from an earlier import is matched rather than added twice, so only what's new comes in. A Read-through you deleted after importing comes back when you import again, unless you skip its book.

**Reading History** lists each import you've applied, with what it brought in.
