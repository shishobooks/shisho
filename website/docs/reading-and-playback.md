# Reading and Playback

Users with Books Read permission and access to a book's library can open supported files directly in Shisho. Select **Read** for EPUB, KePub, MOBI, AZW3, CBZ, and PDF files or **Listen** for M4B and MP3 audiobooks.

Reader preferences are saved to your Shisho account and follow you between browsers, except **Follow Reading Direction** and the ebook reader's [display settings](#display-settings), which each browser keeps on its own. Every reader also remembers your place and keeps your reading history current, as described in [Reading in Shisho](./reading-tracking.md#reading-in-shisho).

## EPUB, MOBI, and AZW3 Reader

EPUB, KePub, MOBI, and AZW3 files open in the same reader, which provides:

- Table-of-contents navigation
- Previous and next page controls
- A progress bar that can jump within the book, marked where each chapter starts and at each bookmark
- [Search](#searching-inside-a-book) for a word or phrase anywhere in the book
- [Bookmarks and highlights](./bookmarks-and-highlights.md), with notes
- [Back and forward](#going-back-after-a-jump) to where you were before following a link, choosing a chapter, or going to a search result
- [Display settings](#display-settings) for the font, size, spacing, margins, theme, and layout
- Footnotes that open in a popover beside the text
- Optional automatic hiding of the header and footer

In paginated mode, turn pages by clicking or tapping the left and right sides of the page, swiping, or using the Left and Right Arrows or `A` and `D`. Fixed-layout books always turn pages this way, whatever the layout setting. In a book that reads right to left, such as many Arabic, Hebrew, and Japanese books, the sides and arrows swap. When controls are hidden automatically, move the pointer or tap the middle of the page to show them.

Reopening a book returns to where you left off. See [Resuming Where You Left Off](./reading-tracking.md#resuming-where-you-left-off).

### Searching Inside a Book

Select the **Search** button in the reader's header and type a word or phrase. Search ignores capitalization and accents, so `cafe` also finds "café", and it matches inside longer words. A single character searches only when you press Enter.

Select a result to go to it. Press Enter in the search field for the next result and Shift+Enter for the previous one. The reader takes over the browser's find shortcuts, which can't search a whole book:

| Shortcut | Action |
| --- | --- |
| Ctrl+F, or Cmd+F on a Mac or iPad | Open search, or return to its field |
| Ctrl+G or F3, or Cmd+G on a Mac or iPad | Next result |
| Ctrl+Shift+G or Shift+F3, or Cmd+Shift+G on a Mac or iPad | Previous result |

Going to a result moves your place in the book, so reopening the book returns there, and [going back](#going-back-after-a-jump) returns to where you were before the search.

In fixed-layout books, search goes to the page of each match but doesn't highlight it.

### Going Back After a Jump

Following a link, choosing a chapter, selecting a spot on the progress bar, selecting **Go to note** in a footnote, going to a search result, and going to a bookmark or highlight are jumps. To return to where you were before a jump, select **Back to previous location**, the arrow at the left end of the progress bar, however many pages you've turned since. **Forward to next location**, at the right end, returns to where you were when you went back.

Turning pages is never a jump, and a search counts as one jump however many results you step through. The places to go back and forward to start over each time you open the book.

### Display Settings

Use the **Settings** button inside the reader to change how books look:

| Setting | Options |
| --- | --- |
| **Font** | **Book's font** keeps the fonts the book sets. You can also pick an included font or [import your own](#imported-fonts). |
| **Font size** | 10 to 40 px |
| **Force font size** | Off by default. Turn it on when the font size has no effect because the book sets its own text sizes. All text then uses the font size, except headings, small print, and code. |
| **Line spacing** | 1.00 to 2.50 times the font size |
| **Horizontal margins** | 8 to 120 px on each side of the text |
| **Vertical margins** | 0 to 120 px above and below the text. In **Scrolled**, it's the space at the start and end of each chapter. |
| **Justify text** | On justifies and hyphenates paragraphs; off aligns them to the start of the line. |
| **Theme** | **System** (the default), **Light**, **Sepia**, **Dark**, or **Black**. System follows Shisho's own appearance, set under **Preferences > Appearance**. Light keeps the book's own text and background colors; the others replace them. In Dark and Black, images get a white background so transparent images stay visible. |
| **Layout** | **Paginated** or **Scrolled** |
| **Pages** | **Auto** shows two pages side by side when the reader is wider than it is tall and has room for both. **One** always shows a single page, which stops widening so lines stay a comfortable length. Applies only to **Paginated**. |

Display settings apply to every book you open in that browser, in all of these formats.

#### Imported Fonts

Select **Import font** to add a TTF, OTF, or WOFF2 font file you have. The font is stored in that browser and is never uploaded to Shisho, so import it again in each browser where you want it. Clearing the browser's data for Shisho also removes it.

## CBZ and PDF Readers

CBZ and PDF use the same page-based reader. It provides:

- Page and chapter navigation
- [Page bookmarks](./bookmarks-and-highlights.md#bookmarking-a-page)
- A clickable page progress bar, marked where each chapter starts and at each bookmarked page
- **Fit Height** and **Fit Width** display modes
- Configurable preloading of nearby pages
- Optional automatic hiding of controls
- **Paginated** and **Scrolled** flow modes
- Right to left page turns for files that read that way, such as manga

A CBZ or PDF file's page shows its pages as a grid; select one to open the reader on that page.

Reopening a comic or PDF returns to the page you left. See [Resuming Where You Left Off](./reading-tracking.md#resuming-where-you-left-off). The current page is also in the URL as `?page=`, so you can bookmark or share a link to a page.

Use the Left Arrow or `A` for the previous page and the Right Arrow or `D` for the next page. In the **Paginated** flow, you can also tap the left and right sides or swipe.

A file whose [Reading Direction](./metadata.md#reading-direction) is right to left turns the other way: the left side, a swipe to the right, and the Left Arrow or `A` move forward. The **Scrolled** flow runs top to bottom either way. To have every file turn left to right, turn off **Follow Reading Direction** in the reader settings. The browser remembers your choice.

### Scrolled Flow for Webtoons

In the **Scrolled** flow, the reader shows every page in one continuous column, which suits comics made for vertical scrolling, often called webtoons. The flow is saved per book for each user, from the reader settings, and applies to both CBZ and PDF files. Until you choose one for a book, a book whose pages are tall strips opens in the **Scrolled** flow.

## Audiobook Player

The audiobook player provides:

- Play, pause, and seek controls
- 30-second skip controls
- Chapter navigation when chapters are available, with each chapter's start marked on the seek bar
- Playback speed from 0.5x to 4x
- Bookmarks, each marked on the seek bar

Opening an audiobook returns to where you stopped and starts playing. If your browser blocks that, as it can when you open the player's address directly, press play. See [Resuming Where You Left Off](./reading-tracking.md#resuming-where-you-left-off).

Browser audio support depends on the file's codec, and some audiobooks play only in certain browsers. See [Audiobook Browser Compatibility](./supported-formats.md#audiobook-browser-compatibility).

### Playback Speed

Each book remembers its own speed in the browser you set it in, so a fast narrator and a slow one each keep theirs. The speed is not saved to your account, so another browser or device starts that book at 1x until you set it there.

### Bookmarks

A bookmark marks a moment in an audiobook to come back to. Select **Add Bookmark**, the bookmark button in the player's header, to mark the current moment, and add a note if you like. Select **Bookmarks**, beside it, to list them, jump to one, or edit or delete it. Deleting a bookmark cannot be undone.

Bookmarks are saved to your account, so they follow you to any browser and to the [Shisho app](./shisho-app.md#bookmarks). They are private: other users never see yours. Bookmarks belong to one audiobook file, and deleting that file from Shisho deletes its bookmarks too. They also show on the book's page beside the book's other [bookmarks and highlights](./bookmarks-and-highlights.md).

## Reader Settings

Open the user menu and select **Preferences** for shared reader preferences such as **Auto-hide controls**. Format-specific settings are available from the reader itself.
