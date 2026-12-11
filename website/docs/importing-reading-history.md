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

Goodreads keeps only the day you last finished a book. Its Read-throughs come in with no start date, and earlier times you read the same book come in with no dates at all. StoryGraph keeps the start and finish of each time you read a book, and they come in as they are. You can [edit the dates](./reading-tracking.md#reading-history) afterward.

Your to-read shelf, other shelves and tags, reviews, and notes aren't imported.

## Reviewing the Import

Shisho looks for each book in every library you can access, and groups the export by how sure each match is. Check the matches, choose a book where it found more than one, and confirm or skip every book before you apply. Your choices are saved as you make them, so you can leave the review and come back to it from **Import**. You can have one import in review at a time.

Skipping a book leaves it out of this import: nothing from the export comes in for it, and nothing Shisho already has for it changes. **Skip all** skips every book in a group, such as the books Shisho doesn't have. **Undo skip** puts a book back, and once a whole group is skipped, **Undo skip all** puts the group back.

When Shisho already has a Read-through that's the same as one in the export, the two become one. Where their dates differ, Shisho's are kept unless you choose the export's.

## Books Shisho Doesn't Have

A book that matches nothing comes in as unlinked Read-throughs on [Reading History](./reading-tracking.md#reading-history-page), with its rating. They count toward your [Reading Stats](./reading-stats.md) totals. When the book turns up in a library, Reading History suggests it, and linking it brings the rating too, unless you've already rated that book.

## Importing Again

You can import again whenever you like, such as after reading more on another service. What Shisho already has is matched rather than added twice, so only what's new comes in, with two exceptions:

- A Read-through you deleted after importing comes back. Skip its book in the review to keep it out.
- A Read-through you said was the same as one Shisho had, keeping Shisho's dates, is asked about again. Answer the same way, or it comes in as another Read-through.

**Reading History** lists each import you've applied, with what it brought in.
