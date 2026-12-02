# Shisho App

:::note[In Development]
The Shisho app is under development and isn't available to install yet. This page describes what the server supports for it, and grows as the app does.
:::

The Shisho app is Shisho's own app for iPhone and iPad. It keeps a copy of every library you can access on the device, so browsing works without a connection, and it syncs with your server whenever it can reach it.

## Server Requirements

The app needs Shisho 0.10.0 or newer. A server that's too old, or an app that's too old for its server, gets a message naming the versions involved; anything already on the device keeps working while the two sides catch up.

The app can't sign in to a server in [Demo Mode](./demo.md), including the public demo. It says so when you try.

## Sign In

In the app, enter the server's address and the same username and password you use on the web. The address is the one you open in a browser, such as `https://shisho.example.com`. Your password manager can fill the username and password.

Each sign-in adds a **Shisho app** [Device](./users-and-permissions.md#devices) to your account, named after the iPhone or iPad. The Device list shows the app's version and when it last connected.

A user who must change their password signs in on the web first: the app refuses the sign-in until the password is changed. The role needs Books Read.

After signing in, the app downloads a copy of every library you can access. A large library takes a while: a bar at the top of each tab shows how far the download has got, and **Home** and **Library** fill in once it finishes. If the download stops partway, such as when the phone goes offline, they show what arrived so far, and the download carries on at the next sync.

## Staying Signed In

The app stays signed in until one of these happens:

- You sign out in the app, under **Account > Sign Out**.
- The Device is deleted from **Devices**, by you or by an admin revoking it.
- The user is deactivated.

Changing your password doesn't sign the app out. A signed-out account keeps what's on the device until you sign in again. If another account in the app is still signed in, the app switches to it and says which account was signed out, with a button to sign in again; otherwise it asks you to sign in. The sign-in screen also lists your other signed-in accounts, so you can open one instead.

Signing out in the app first sends changes it hasn't sent yet, such as listening done offline, when it can reach the server. Offline, it signs out at once and keeps those changes to send when you sign in again.

## Setting Up a Server Again

The app tells a server apart from one set up again from scratch at the same address, such as a fresh install with a new database. An app still signed in finds out at its next sync: it sends that server nothing and asks you to sign in again, as described in [Staying Signed In](#staying-signed-in). Signing in to that server again makes a new account in the app. The account the app had for the same user on the earlier server is removed with its copy of the libraries, its [downloads](#downloads), and any changes made in the app that hadn't reached that server yet, since they belong to a server that's gone. The app says how many changes were removed.

Restoring a [backup](./deployment-and-maintenance.md#restore-a-backup) taken since the app first signed in keeps the server's identity, so the app carries on as the same account and sends what it hasn't sent. A backup from a Shisho release before the app could tell servers apart has no identity yet, so an app that has synced with the server since it was upgraded treats the restored server as one set up again.

After restoring a backup, sign out of the Shisho app and sign in again (**Account > Sign Out**). Signing in downloads the libraries again, so the app drops books the restore removed and picks up changes it could otherwise miss. Changes made in the app that hadn't reached the server are sent first when the server can be reached.

## Browsing and Searching Offline

Everything in the libraries you can access is on the device: books with their descriptions, series, authors and narrators, genres, tags, publishers, and files, plus your [lists](./lists.md) and the lists shared with you. The **Library** tab browses it by series, people, genres, tags, and publishers, and the **Lists** tab shows your lists. A publisher's page, as on the web, lists its sub-publishers and its files, including theirs. **Filter** narrows the library by reading status, a range of ratings, file type, genres, tags, and language, as on the web, or to only the books [downloaded](#downloads) to the phone, and **Sort** orders it by several fields, each ascending or descending. Sort starts from the sort you [saved for the library on the web](./gallery-sort.md); a sort you pick in the app stays on that device, and **reset to default** goes back to the saved one. The **Library** tab opens on your [default library](./browsing-search-bulk-actions.md) at first, then on whichever library you last picked on that device. With **All Libraries** picked, Sort starts from your default library's saved sort, or, without a default, from a sort every library shares. Each book shows your [reading status](./reading-tracking.md#reading-status) and rating, which you can change in the app as described in [Your Reading Record](#your-reading-record), and tapping a file opens its page, as on the web, with its edition details, chapters, and where it sits on disk. Tapping an audiobook's chapter there plays from that chapter, and tapping the file's publisher opens the publisher's page. At the bottom of a book, the **Series**, **Author**, and **Lists** tabs show the books around it, as on the web. A list shows who it's shared with to its owner and anyone who can manage it, as on the web.

In a library with [tag namespaces](./metadata.md#tag-namespaces), the app groups tags as the web does: the tags list has a tab for each namespace, the tag picker in **Filter** can narrow to one, a book lists each namespace as its own row after **Tags**, and a namespaced tag's page names its namespace. With **All Libraries** picked, each tag goes by its own library's namespaces.

Search, from the magnifying glass at the top of the **Home**, **Library**, and **Lists** tabs, finds books by title, author, narrator, series, an identifier such as an ISBN, or the names of their files and folders on the server, and finds series, people, genres, tags, and publishers, including by their [aliases](./metadata.md#aliases-and-resource-merges). It searches the copy on the device, so it works in airplane mode, and it matches words and ranks results the way the web's search does.

Edits on the web reach the app the next time it syncs. When an admin changes which libraries a user can access, or a list is shared or unshared, the app follows on its next sync: a library you lose leaves the device, and one you gain downloads in the background. A user whose role can no longer read books keeps nothing from the server on the device.

Covers download as you browse. To have every cover on the device before going offline, including the covers of files that have their own, such as an audiobook's, turn on **Download all covers on Wi-Fi** in **Download Settings**, the gear at the top of the **Downloads** tab. It applies to every account on the phone.

### When the Server Can't Be Reached

The app knows when the phone has no network, and when it has one but your server doesn't answer, as with a home server when you're away from home. A bar above the tabs says **Offline** or **Can't reach your server**, and everything on the phone keeps working: browsing, searching, and your downloads. Books with nothing downloaded look dimmed in the library, and listening to or reading something that isn't downloaded shows that it needs a connection, with its button dimmed, rather than waiting for a server that won't answer. When the server can be reached again, the bar goes, and a book you tried to open opens.

## Your Reading Record

You manage your reading from the phone the way you do on the web, with or without a connection. Changes made offline show at once and reach your server the next time the app syncs.

- **Reading status**: the status button on a book's page has the web's [status menu](./reading-tracking.md#changing-the-status): start, pause, resume, mark as read or Did Not Finish, **Mark as Reference** and **Remove from Reference**, and **Mark as not started** while you're reading it. Choices that delete a Read-through ask first, as on the web.
- **Rating**: tap the stars beside the status to rate. The picker that opens rates in quarter stars, as on the web: tap or drag across its large stars, or step a quarter star at a time with **−** and **+**. **Clear Rating** there removes it.
- **To Read**: **Add to To Read** in the status menu queues a book. The book's page shows its place, such as **#3 on To Read**.
- **Lists**: **Add to List** on a book's page checks the lists it's in and makes a new one. **+** on the **Lists** tab makes a list, and a list's **…** menu renames or deletes it, and removes its books or, in an ordered list, drags them into a new order. What you can do follows your [permission](./lists.md) on the list.
- **Clear saved position**: press and hold a file in a book's list of files, or use the **…** menu on the file's page, to clear your place in it, as on the web. The app's own place in the file goes too, so the reader or player opens at the start.

The **Home** tab, where the app opens, has a row for each of these, which you swipe through. Tap a row's heading to see all of it on its own page:

- **Currently Reading**, the books you're reading, most recently read first. As on the web, a paused book waits until you resume it.
- **Recent Reference**, the [Reference](./reading-tracking.md#reference-books) books you've opened on this phone lately, so you can jump back into one. Nothing records that you're reading a Reference book, so this is kept on the phone only. Opening one again moves it to the front; **Remove from Recent**, or **Clear** on its page, takes books off.

A book in these two is a card with a **Listen** or **Read** button that fills as far as you are: tapping it goes straight back to the player or reader where you left off, in the file you used last. Press and hold one for **Open Book Page** or to download it.
- **To Read**, in your order. Drag books to reorder them with **Edit**, or press and hold one to move it to the top or bottom or remove it.
Below the rows are:

- **Reading History**, every Read-through, as on the web's [Reading History page](./reading-tracking.md#reading-history-page). Swipe one to delete it.
- **Reading Stats**, for this year at first, or another year or all time, as on the web, from the copy the app last fetched from your server, so it opens offline. Reading and listening time, the time by period and by where you read, and the Finished, Did Not Finish, and reread counts include what you've done on the phone since it last synced, and a note says how much of the time hasn't synced yet. The breakdowns by genre, author, and tag, pace, words read, and the average rating catch up at the next sync. Tapping a row under **Genres**, **Tags**, **Authors**, or **Ratings** lists the books you finished that it counts, as the web's [Finished](./reading-stats.md#finished) section does, from the books on the phone, so it works offline; **Kind** rows don't open a list in the app. The **Calendar** tab has the web's [heatmap, month calendar, and each day's sessions](./reading-stats.md#calendar). A year, month, or day you've opened shows offline as it was when last fetched, with the reading sessions and finishes from the phone that haven't synced yet added on their days and marked as not synced in each day's list. One you haven't opened shows only the phone's reading sessions until the app syncs. Sessions can be deleted only on the web.

Something you did on the phone that your server hasn't confirmed yet, such as a book you started or finished offline, or reading time not sent yet, has a small cloud mark in Reading History and beside the status. It goes once the app syncs.

When the phone and the web change the same thing while the phone is offline, the server keeps the one made later, by when each was made rather than when it arrived:

- **Ratings**: the later rating wins.
- **To Read and ordered lists**: the latest move of each book wins. Books moved only on one side keep that side's move.
- **Reading status**: the later choice wins. A status chosen on the phone before a later choice on the web doesn't apply when it syncs. A book marked read or Did Not Finish offline before you marked it Reference elsewhere is still recorded in Reading History, and the book stays Reference.

## Accounts

The app can be signed in to several servers, or several accounts on one server, at once. **Account > Add Server** signs in to another server, or as someone else on the same one, and tapping an account in that list switches to it. Each account keeps its own copy of its libraries, so switching shows it at once, even offline. Signing out of one account switches to another that's still signed in.

Each account has an avatar, shown in the top corner and in the list of accounts. Tap the avatar under **Account** to give the account a color and an icon, so accounts with the same username on different servers are easy to tell apart. The avatar is kept on the phone or tablet, not on your server.

## Listening

Books with an M4B audiobook have a **Listen** button that streams it from your server, or plays it from the phone once it's [downloaded](#downloads). Before you start, it shows the audiobook's length and size. A book with more than one audiobook, such as an abridged and an unabridged edition, has a listen button on each in its list of files, and **Listen** plays the one you listened to last. Playback goes on with the phone locked, and the lock screen and Control Center show the chapter, its length, and your speed, with controls to play, pause, and skip. Headphone and car controls skip too; chapters change in the app and in [CarPlay](#carplay). Calls and other apps' audio pause playback and resume it afterwards, and unplugging or disconnecting headphones pauses it.

The chapters are the ones Shisho has for the file, so [editing them](./metadata.md#chapters) changes them in the app too. Tap the chapter's name under the title, or **Chapters** under the player, to list them and go to one. Tap the time left under the position bar, which is at your current speed, to switch the bar between the chapter and the whole book.

Speed moves in steps of 0.1, from 0.5x to 4x, and is kept for each audiobook file on that phone, since it usually suits the narrator; a new one starts at 1x. The **…** menu at the top of the player sets how far skip back and skip forward go, separately, from 5 to 90 seconds, 30 by default; the lock screen, headphones, and car use the same lengths. **Rewind After a Pause**, on by default and turned off there too, goes back a few seconds when you resume after a minute or more, further the longer the pause. The AirPlay button beside the menu plays to a speaker or other output.

**Sleep** stops playback after a set time, counting only time spent playing, or at the end of the chapter. The last seconds fade out. Shake the phone while the timer runs to start its time over.

The app saves your place every few seconds while playing and when you pause, and sends it, with your listening time, the next time it reaches your server. Listening done offline, such as on a plane, counts at the time you listened, not when it synced: [Reading History](./reading-tracking.md#reading-history) and [Reading Stats](./reading-stats.md) show it on the right day, under the phone's Device. Listening starts and finishes a book's Read-through by the same rules as the [web player](./reading-tracking.md#starting-and-finishing-automatically).

Opening an audiobook takes you to your latest place from any device, unless you've also listened on this phone since it last synced. Then it stays where the phone was and offers the other place, without jumping. The offer names the [Device](./users-and-permissions.md#devices) the place came from, or says it's from the web. A place that arrives while you listen, or while the player is open, is only offered too. While the player is open on screen, the app checks your server for a newer place about 30 seconds after it opens and every couple of minutes after that, so a place you just saved on another device shows up without leaving the app. It doesn't check this way in the background.

If the server turns down a change the app made offline, for example listening to a book that has since been deleted, or making a list with a name you already use, the app drops it and says so in the library.

### Bookmarks

**Bookmark** under the player adds a [bookmark](./reading-and-playback.md#bookmarks) at the current moment; tap **Add Note** in the message that follows to write a note. The **Bookmarks** tab beside **Chapters**, also in the **…** menu, lists them in time order: tap one to go to its moment, or use its buttons to edit its note or delete it. Bookmarks work offline and sync with your account, so ones you add on the web show in the app after it syncs, and ones you add in the app show on the web. If a note was edited in two places, the later edit wins, and a deleted bookmark stays deleted.

### CarPlay

In a car with CarPlay, Shisho has three tabs: **Recent**, the audiobooks you're partway through with the one you listened to last first, **Downloads**, the audiobooks on the phone, and **Library**, your libraries with audiobooks, or the audiobooks themselves if only one library has any. A library lists its audiobooks in the same order as the library in the app. Recent leaves out books whose [status](./reading-tracking.md#reading-status) is Read, Paused, or Did Not Finish. Each audiobook is listed with its own cover, and a book with more than one audiobook lists each, with the file's name after the author. Pick one to play it and open Now Playing, which has previous and next chapter buttons beside skip back and skip forward at your skip lengths; the car's own skip buttons use the same lengths.

CarPlay doesn't need the app open on the phone, and it works offline for downloaded audiobooks; others need a connection to your server, as on the phone. Listening in the car saves your place and counts in your reading history and stats, as on the phone.

## Reading

Books with an EPUB, KePub, MOBI, AZW3, CBZ, or PDF file have a **Read** button, which shows an ebook's [word count](./supported-formats.md#word-count) or a comic's or PDF's page count, and the file's size, before you start, and once you've started, the chapter you're in and the pages left in the book. Each of those files has a read button in the book's list of files; **Read** opens the one you read last. The reader needs the whole book before it can show a page, so opening a book that isn't on the phone [downloads](#downloads) it. It stays on the phone, and opens without a connection, until you remove it.

A book that isn't downloaded downloads when you open it, since the reader needs the whole book to show a page, and the reader shows how far that download has got. If you close the reader before the book arrives, it keeps downloading in **Downloads**, where **Download on Wi-Fi only** applies again.

A tap on the left or right third of the page turns it, and a tap in the middle shows or hides the controls. A tap on a link follows it, and in the middle of the page so does a tap near one; a tap near a footnote reference opens it anywhere on the page. A tap on a picture in the middle of the page opens it on its own: pinch or double-tap to zoom, and drag down to close it. A footnote opens in a card beside its reference, with **Go to Note** to read it in place. Press and hold to select text and use **Copy**, **Look Up**, and the rest of the system's menu; while text is selected, dragging moves the selection instead of turning the page.

In **Scrolled** layout, swipe left or right to go to the next or previous chapter, or pull past the end of a chapter and let go to go on to the next, or past its start for the one before.

The controls have:

- **Contents**, the book's chapters. For EPUB and KePub books these are the chapters Shisho has for the file, so [editing them](./metadata.md#chapters) changes them in the app too; a file Shisho has no chapters for uses the table of contents inside it. MOBI and AZW3 books use the table of contents inside the file. A book with no chapters at all has no **Contents** button.
- A bar across the bottom to move through the book, with a mark where each chapter starts, and at its ends, [back and forward](./reading-and-playback.md#going-back-after-a-jump) to where you were before a jump. In the app, going to another device's place is a jump too.
- **Search**, which finds a word or phrase anywhere in the book, as [search in the Shisho reader](./reading-and-playback.md#searching-inside-a-book) does, and lists each result in its sentence under its chapter. A single character searches when you tap **Search** on the keyboard. Choose a result to go to it: every match on the page is shaded, and the one you chose more strongly. The bar over the page then counts the results and steps to the previous or next one, and its search button shows the list again. With a keyboard, Command-F opens search, Command-G and Shift-Command-G step through the results, and Escape closes it. A search counts as one [jump](./reading-and-playback.md#going-back-after-a-jump), however many results you step through.
- **Settings**: the Shisho reader's [display settings](./reading-and-playback.md#display-settings), with the same options and steps: font, font size, force font size, line spacing, horizontal and vertical margins, justify text, theme, layout, and pages. Each change applies right away and keeps your place. Settings are kept on each phone or tablet, so an iPad can read at a different size than a phone, and they apply to every book and account on it. The theme starts on **System**, which is Light or Dark to match the app's appearance. Fixed-layout books always turn page by page, whatever the layout setting, as in the Shisho reader.

To read in your own font, open **Font** in the settings and tap **Import Font** to choose a TTF, OTF, or WOFF2 file from Files. The font stays on the phone or tablet, never on your server, and every account on it can use it; tap the remove button beside its name to delete it. The included fonts are the Shisho reader's own.

The screen stays on while a book is open, past the auto-lock time.

Under the page, with or without the controls, are the chapter and how far through the book you are, and in Paginated layout, the pages left in the chapter. Tap the pages left to count the pages left in the book instead. Where the contents don't say where the chapter ends, the count is the book's. Pages past the chapter showing are estimated from the pages read so far, so the count settles as you read.

The app saves your place on every page turn, and a book opens at the same place in the app and the [Shisho reader](./reading-and-playback.md#epub-mobi-and-azw3-reader). Reading time is counted as the [Shisho reader counts it](./reading-tracking.md#reading-time-from-devices), and reading starts and finishes a book's Read-through by the same [rules](./reading-tracking.md#starting-and-finishing-automatically). Places and reading time reach your server when the app syncs, such as when you close the book or open the app; reading done offline counts at the time you read. Opening a book follows the same rule as listening: your latest place from any device, unless you've also read on this phone since it last synced, when the other place is offered instead. While a book is open on screen, the app keeps checking for a newer place as it does in the player, and sends its own, so you can put down your e-reader and carry on in the app, or the other way round. A place on the page you're reading isn't offered, even when the other device counts it as a slightly different percentage.

### Comics and PDFs

CBZ and PDF files open in a page reader of their own, which turns pages the same way: tap the left or right third, or swipe, and tap the middle for the controls. Pinch, or double-tap anywhere on the page, to zoom into a panel. A tap waits a moment to see whether a second follows, but once a page has turned, taps on the sides turn at once, so tapping through pages stays quick. A zoomed page pans to its edge before a swipe turns it, a tap anywhere shows the controls, and a double-tap zooms back out. Turned sideways, pages show two at a time, with the cover and any wide page (two printed pages scanned as one) on their own. In the **Scrolled** flow, pages fill the screen's width; zoomed, the column scrolls down as before and pans sideways.

The pages come in the same order as in the [Shisho reader](./reading-and-playback.md#cbz-and-pdf-readers), so a page number means the same page in both, and the app keeps your place as a page. A comic's or PDF's file page lists its pages in a grid, as on the web; tap one to open the reader there. The grid shows each page's picture, from your server until the file is [downloaded](#downloads) and from the phone after that; without a connection, a file that isn't downloaded shows page numbers for the pages it hadn't shown yet. Opening a page from the grid doesn't count as reading, so looking at one leaves your place where it was; turning on from it does, and starts a [Read-through](./reading-tracking.md#starting-and-finishing-automatically) there, so you can skip the pages before the story. Seeing the last page, including in a spread after turning the phone sideways, finishes the book.

The controls have:

- **Contents**, the chapters Shisho has for the file, such as a PDF's outline, each going to the page it starts on. [Editing them](./metadata.md#chapters) changes them in the app too. A file with no chapters has no **Contents** button.
- A bar across the bottom to move through the book, which shows the page you'd land on while you drag it, with [back and forward](./reading-and-playback.md#going-back-after-a-jump) at its ends.
- **Settings**: the **Paginated** or **Scrolled** flow, and **Follow Reading Direction**. As in the Shisho reader, a book opens scrolled when the pages after its cover are tall strips, as a webtoon's are, until you pick a flow for it. The flow you pick is kept for the book in your account, so the Shisho reader and your other devices use it too, and one picked in the Shisho reader reaches the app. A file whose [Reading Direction](./metadata.md#reading-direction) is right to left, such as manga, turns the other way, and so does the bar; turn off **Follow Reading Direction** to have every book turn left to right on that phone or tablet.

Under the page, with the controls hidden, are the chapter, the pages left in it, and how far through the book you are, as in the ebook reader, in either flow. Tap the pages left to count the pages left in the book instead; the choice holds in both readers. The bar with the controls shows the page you're on.

## Downloads

The **Download** button under **Listen** and **Read** at the top of a book's page downloads all of the book's files at once, supplements included, and says how much space they take. While they download it shows how far they've got, and tapping it offers to stop. Once they're all on the phone it says **Downloaded**, and tapping it offers to remove them. Each file in a book's list of files also has its own download button, so you can keep a book's audiobook without its ebook, or the other way round. The download button at the top of a series or a list downloads every file of every book in it in one tap, supplements included. A file type this version of the app doesn't support shows as not supported, with its download button turned off.

A book with a file on the phone has a small download mark in the corner of its cover, wherever covers show, so you can tell at a glance what plays and opens offline. While a book's files download, the mark is a ring that fills as they arrive. Press and hold a book's cover on Home, in the library, a series, a list, or a person's, genre's, or tag's page to **Download** it, **Cancel Download** while it's on its way, or **Remove Download** once it's on the phone. Pressing and holding a file in a book's list of files offers the same for that file.

Downloads go on in the background when you switch to another app or lock the phone. One that's interrupted, by losing the connection or by the app closing, carries on from where it stopped instead of starting over. Downloads go on for the account you're using; another account's pause until you switch back to it. A downloaded audiobook plays, and a downloaded book opens, without a connection.

The app downloads each file as it is in your library. Titles, authors, covers, and chapters always come from the app's copy of your library, so an edit on the web shows in the app at its next sync without downloading anything again.

The **Downloads** tab lists what's downloaded and what's on its way, with the space they take and what's left on the phone. Each download shows whether you've started it, how far you are, or that you've finished it, to help you choose what to remove. Tap a download's remove button, or **Remove All Downloads**, to free the space; tapping a download opens its book. Books you've opened in the reader are listed too, since opening one downloads it.

These settings in **Download Settings**, the gear at the top of the **Downloads** tab, apply to every account on the phone, and each starts off:

- **Download on Wi-Fi only**: downloads wait while the phone is on cellular or a network iOS treats as limited, such as a personal hotspot, and carry on from where they stopped once it's on Wi-Fi. A book you open in the reader still downloads on any network, since the reader needs the whole book to show a page, just as an audiobook streams on any network.
- **Remove when finished**: a download is removed once you listen to or read it to the end. A book in the reader is removed when you close it, unless you went back from the end. Supplements are never removed this way.
- **Download the top of To Read**: the first books on your [To Read](#your-reading-record) list download by themselves, with all of their files, so the next ones are ready offline. Choose how many, from 1 to 20. A book downloads when it moves into that many, wherever you change the order, and **Download on Wi-Fi only** still applies. Nothing is removed when a book moves down the list. If you remove a book's download, it isn't downloaded again while it stays in that many; once it moves down and back up, it downloads again.

A downloaded file that's deleted from your library, or is in a library you lose access to, is removed from the phone at the next sync. One whose file in your library is replaced by a copy of a different size downloads again at the next sync, and the copy already on the phone plays or opens until the new one arrives.

### Sharing a File

**Share**, on a file's page, sends the file out of the app through the share sheet, such as to **Files** or another app. The copy carries the metadata Shisho has for the book now, as a download from the web does. Your server prepares that copy before sending it, which can take a while for a large audiobook the first time; it's kept in the server's [download cache](./deployment-and-maintenance.md#maintain-server-caches), so sharing it again is quick. A file Shisho can't add its metadata to, such as a supplement, is shared as it is in your library. Sharing needs a connection to your server.

## Diagnostics

**Account > Export Diagnostics** shows the app's log of syncs, playback problems, books that wouldn't open, and downloads that failed, with the app, iOS, and server versions, and shares it as a text file. Server addresses and sign-in details are always removed. Books and files are named by id unless you turn on **Include titles**. Read it before you send it anywhere.

## Paths the App Uses

The app calls these paths on your server. A reverse proxy has to pass them, as [HTTPS and Reverse Proxies](./deployment-and-maintenance.md#https-and-reverse-proxies) describes. If an authentication proxy sits in front of Shisho, let them through without the proxy's login, as you would for [OPDS](./opds.md) or [Kobo Sync](./kobo-sync.md): Shisho authenticates them itself.

| Path | Used for |
|------|----------|
| `/mobile/*` | Signing in, syncing the library, your lists, and your reading and listening, covers, comic and PDF page thumbnails, downloads, sharing files, and playing audiobooks |

## Local Network and Certificates

The app connects over HTTPS. It also connects over plain HTTP to a server on your local network: a private IP address such as `192.168.1.20`, a Tailscale address (`100.64.0.0` to `100.127.255.255`), a `.local` or `.localhost` name, or a name without dots. Typing an address without `http://` or `https://` picks HTTP for those and HTTPS for anything else. The app refuses plain HTTP to any other address, since your password would cross the internet unencrypted. The first time it connects to the local network, iOS asks to allow it.

A server with a certificate from your own certificate authority works once the authority's profile is installed on the iPhone or iPad and turned on under **Settings > General > About > Certificate Trust Settings**. The app trusts what iOS trusts.

## Troubleshooting

### An Audiobook Won't Play

**Symptom:** Now Playing says the audiobook couldn't be played.

**Likely cause:** The phone can't reach the server, or the file is missing from the library on disk.

**Verify:** Play the same book in the web player.

**Fix:** Reconnect and press play again. A file the web player can't play either needs a [rescan](./libraries.md) or restoring on disk.

### A Book Won't Open

**Symptom:** The reader says the book couldn't be downloaded.

**Likely cause:** The phone can't reach the server to download a book it hasn't kept yet, or the file is missing from the library on disk.

**Verify:** Open the same book in the web reader.

**Fix:** Reconnect and tap **Try Again**. A file the web reader can't open either needs a [rescan](./libraries.md) or restoring on disk.

### A Download Doesn't Start

**Symptom:** A download says it's waiting for Wi-Fi or for a connection, or that it kept stopping.

**Likely cause:** **Download on Wi-Fi only** is on and the phone is on cellular or a limited network, the phone has no connection, or it can't reach your server.

**Verify:** Check the **Downloads** tab, which says why each download is waiting, and open the server's address in the phone's browser.

**Fix:** Join Wi-Fi, turn off **Download on Wi-Fi only**, or reconnect. A download that failed shows why under the file; tap its download button to try again.

### Sharing a File Fails

**Symptom:** Sharing a large audiobook says the server couldn't be reached, or answers with an error, after a minute or two.

**Likely cause:** A reverse proxy in front of Shisho gave up waiting while the server prepared the file. Shisho finishes preparing it anyway.

**Verify:** Check the proxy's timeout for responses, which is often 60 or 100 seconds.

**Fix:** Share it again once the server has had time to finish, which is quick, or raise the proxy's timeout for `/mobile/*`.

### The Server Is Too Old for the App

**Symptom:** Signing in says the server's Shisho is too old for the app.

**Likely cause:** The server runs a release from before Shisho 0.10.0.

**Verify:** Check the image tag or release the server runs.

**Fix:** [Update Shisho](./deployment-and-maintenance.md#update-shisho-safely).

### The App Can't Reach the Server

**Symptom:** Signing in says it couldn't reach the server.

**Likely cause:** The address is wrong, the phone isn't on the same network as a local server, or iOS was told not to allow the app on the local network.

**Verify:** Open the same address in the phone's browser.

**Fix:** Correct the address, or turn on Shisho under **Settings > Privacy & Security > Local Network**.

### Signing In Fails Behind an Authentication Proxy

**Symptom:** Signing in or syncing fails away from home, where an authentication proxy guards the server, while the web app works after the proxy's login. The app says something in front of the server turned it away, or that the server's Shisho is too old.

**Likely cause:** The proxy answers `/mobile/*` with its own login page or refusal.

**Verify:** While signed out of the proxy, open `https://your-server/mobile/server` in a browser. Shisho answers with a short JSON document; a login page means the proxy caught it.

**Fix:** Exempt `/mobile/*` from the proxy's login, as in [Paths the App Uses](#paths-the-app-uses).
