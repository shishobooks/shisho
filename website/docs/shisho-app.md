# Shisho App

The Shisho app is Shisho's own app for iPhone, iPad, and Android 10 or newer. It keeps a copy of every library you can access on the device, so browsing works without a connection, and it syncs with your server whenever it can reach it.

Install it on iPhone or iPad from the [App Store](https://apps.apple.com/app/id6840226801). The Android app isn't available to install yet.

## Server Requirements

The app needs Shisho 0.10.0 or newer. A server that's too old, or an app that's too old for its server, gets a message naming the versions involved; anything already on the device keeps working while the two sides catch up.

The app can't sign in to a server in [Demo Mode](./demo.md), including the public demo. It says so when you try.

## Sign In

In the app, enter the server's address and your Shisho username and password. The address is the one you open in a browser, such as `https://shisho.example.com`, or the one the server's owner sent you.

An account can have several addresses, such as one on your home network and one for away from home, listed under **Account > Addresses**. The app uses the first address in that list that answers as the same server, so put the home address first.

Signing in adds a [Device](./users-and-permissions.md#devices) to your account, shown as **Shisho iOS app** or **Shisho Android app**. An iPhone or iPad is named after its model, and an Android phone or tablet by the name in its settings, or its make and model when it has none. Signing out keeps the Device, marked **Signed out**, and signing in again on the same phone or tablet takes it back. A Device with no reading history is deleted instead. On iPhone and iPad, signing in after deleting and reinstalling the app takes the Device back too; on Android, only when you signed out before deleting the app.

A user with a temporary password, such as one an admin set when [adding them](./users-and-permissions.md#set-a-password), chooses a new one in the app as they sign in, so they never need the web. The role needs Books Read.

After signing in, the app downloads a copy of every library you can access, which takes a while for a large library. If the download stops partway, such as when the phone goes offline, it carries on at the next sync.

## Staying Signed In

The app stays signed in until one of these happens:

- You sign out in the app, under **Account > Sign Out**.
- The Device is deleted from **Devices**, by you or by an admin revoking it.
- The user is deactivated.

Changing your password doesn't sign the app out. A signed-out account keeps what's on the device until you sign in again.

Signing out in the app first sends changes it hasn't sent yet, such as listening done offline, when it can reach the server. Offline, it signs out at once and keeps those changes to send when you sign in again.

## Setting Up a Server Again

When the server at the app's address has been set up again from scratch, such as a fresh install with a new database, the app sends it nothing at its next sync and asks you to sign in again. Signing in makes a new account in the app, and removes the old one with its copy of the libraries, its [downloads](#downloads), and any changes made in the app that hadn't reached the old server. The app says how many changes were removed.

Restoring a [backup](./deployment-and-maintenance.md#restore-a-backup) taken since the app first signed in keeps the server's identity, so the app carries on as the same account and sends what it hasn't sent. A backup from a Shisho release before the app could tell servers apart counts as a server set up again, which removes the app's unsent changes, so let the app sync before restoring one.

After restoring a backup, sign out of the Shisho app and sign in again (**Account > Sign Out**). Signing in downloads the libraries again, so the app drops books the restore removed and picks up changes it could otherwise miss. Changes made in the app that hadn't reached the server are sent first when the server can be reached.

## Browsing and Searching Offline

Everything in the libraries you can access is on the device: books with their details and files, series, authors and narrators, genres, tags, publishers, and your [lists](./lists.md) and the lists shared with you. **Filter** and **Sort** work as on the web, and **Filter** can also narrow to the books [downloaded](#downloads) to the phone. Sort starts from the sort you [saved for the library on the web](./gallery-sort.md); a sort you pick in the app stays on that device, and **reset to default** goes back to the saved one. The **Library** tab opens on your [default library](./browsing-search-bulk-actions.md) at first, then on whichever library you last picked on that device.

Search, from the magnifying glass at the top of the **Home**, **Library**, and **Lists** tabs, finds books by title, author, narrator, series, an identifier such as an ISBN, or the names of their files and folders on the server, and finds series, people, genres, tags, and publishers, including by their [aliases](./metadata.md#aliases-and-resource-merges). It searches the copy on the device, so it works offline.

Edits on the web reach the app the next time it syncs. When an admin changes which libraries a user can access, or a list is shared or unshared, the app follows on its next sync: a library you lose leaves the device, and one you gain downloads in the background. A user whose role can no longer read books keeps nothing from the server on the device.

Covers download as you browse, and with your [downloads](#downloads). To have every cover on the device before going offline, turn on **Download all covers on Wi-Fi** in **Download Settings**, the gear at the top of the **Downloads** tab. It applies to every account on the phone.

### When the Server Can't Be Reached

When the phone has no network, or your server doesn't answer, as with a home server when you're away from home, a bar above the tabs says **Offline** or **Can't reach your server**. Browsing, searching, and your downloads keep working. Books with nothing downloaded look dimmed, and need a connection to open or play.

## Your Reading Record

You manage your reading from the phone the way you do on the web, with or without a connection. Changes made offline show at once and reach your server the next time the app syncs.

- **Reading status**: the status button on a book's page has the web's [status menu](./reading-tracking.md#changing-the-status).
- **Rating**: tap the stars beside the status to rate, in quarter stars, as on the web.
- **To Read**: **Add to To Read** in the status menu, or in the menu you get by pressing and holding a book's cover, queues a book.
- **Lists**: **Add to List** on a book's page, or in its cover's press-and-hold menu, adds it to lists or makes a new one. **+** on the **Lists** tab makes a list, and a list's **…** menu manages it. What you can do follows your [permission](./lists.md) on the list.
- **Clear saved position**: press and hold a file in a book's list of files, or use the **…** menu on the file's page, to clear your place in it, as on the web. The reader or player then opens at the start.

The **Home** tab, where the app opens, has a row for each of these, which you swipe through. Tap a row's heading to see all of it on its own page:

- **Currently Reading**, the books you're reading. As on the web, a paused book waits until you resume it.
- **Recent Reference**, the [Reference](./reading-tracking.md#reference-books) books you've opened on this phone lately. Nothing records that you're reading a Reference book, so this is kept on the phone only.
- **To Read**, in your order. Press and hold a book to move it to the top or bottom, or drag it to a new place: after tapping **Edit** on iPhone and iPad, or by its handle on Android.

A book in **Currently Reading** or **Recent Reference** has a **Listen** or **Read** button that goes straight back to the player or reader where you left off, in the file you used last.

Below the rows are:

- **Reading History**, every Read-through, as on the web's [Reading History page](./reading-tracking.md#reading-history-page). Swipe one to delete it.
- **Reading Stats**, as on the web's [Reading Stats](./reading-stats.md), from the copy the app last fetched from your server, so it opens offline. Reading time and the Finished, Did Not Finish, and reread counts include what you've done on the phone since it last synced. The breakdowns by genre, author, and tag, pace, words read, and the average rating catch up at the next sync. Reading sessions can be deleted only on the web.

Something you did on the phone that your server hasn't confirmed yet, such as a book you started or finished offline, or reading time not sent yet, has a small cloud mark in Reading History and beside the status. It goes once the app syncs.

When the phone and the web change the same rating, status, or place in To Read or an ordered list while the phone is offline, the change made later wins, by when each was made rather than when it arrived.

## Accounts

The app can be signed in to several servers, or several accounts on one server, at once. **Account > Add Server** signs in to another server, or as someone else on the same one, and tapping an account in that list switches to it. Each account keeps its own copy of its libraries, so switching works offline. Signing out keeps that copy on the phone; to delete it, press and hold the signed-out account in the list, or under the sign-in screen once every account is signed out, and choose **Remove from This Device**, which also deletes its downloads, its settings, and any changes it never sent to your server.

With several accounts, press and hold one in that list and choose **Make Primary** to have the app open on it each time it starts, rather than on the account you used last. An iPhone or iPad can also close the app in the background, after which it starts on the primary account too.

Tap the avatar under **Account** to give an account a color and an icon, so accounts with the same username on different servers are easy to tell apart. The avatar is kept on the phone or tablet, not on your server.

## Listening

Books with an M4B audiobook have a **Listen** button that streams it from your server, or plays it from the phone once it's [downloaded](#downloads). The app also plays MP3 audiobooks and [audiobooks of several files](./supported-formats.md#audiobooks-of-several-files), each as one book, from a server new enough to send them. A book with more than one audiobook, such as an abridged and an unabridged edition, has a listen button on each in its list of files, and **Listen** plays the one you listened to last. Playback goes on with the phone locked, with controls on the lock screen, in Control Center or the notification, on headphones, and in the car.

The chapters are the ones Shisho has for the file, so [editing them](./metadata.md#chapters) changes them in the app too. Tap the time left under the position bar to switch the bar between the chapter and the whole book.

Speed is kept for each audiobook file on that phone, since it usually suits the narrator; a new one starts at 1x. The **…** menu at the top of the player sets how far skip back and skip forward go, which the lock screen, headphones, and car use too, and turns off **Rewind After a Pause**, which goes back a few seconds when you resume after a pause of a minute or more.

**Sleep** stops playback after a set time, counting only time spent playing, or at the end of the chapter. Shake the phone while the timer runs to start its time over.

The app saves your place as you listen and sends it, with your listening time, the next time it reaches your server. Listening done offline, such as on a plane, counts at the time you listened, not when it synced: [Reading History](./reading-tracking.md#reading-history) and [Reading Stats](./reading-stats.md) show it on the right day, under the phone's Device. Listening starts and finishes a book's Read-through by the same rules as the [web player](./reading-tracking.md#starting-and-finishing-automatically).

Opening an audiobook takes you to your latest place from any device, unless you've also listened on this phone since it last synced. Then it stays where the phone was and offers the other place, naming the [Device](./users-and-permissions.md#devices) it came from, or the web. A place that arrives while the player is open is only offered too. While the player is open on screen, the app checks your server for a newer place from time to time, so a place you just saved on another device shows up without leaving the app. It doesn't check this way in the background.

If the server turns down a change the app made offline, for example listening to a book that has since been deleted, or making a list with a name you already use, the app drops it and says so in the library.

### Bookmarks

**Bookmark** under the player adds a [bookmark](./reading-and-playback.md#bookmarks) at the current moment, and the **Bookmarks** tab beside **Chapters** lists them. Bookmarks work offline and sync with your account, so ones you add on the web show in the app after it syncs, and ones you add in the app show on the web. If a note was edited in two places, the later edit wins, and a deleted bookmark stays deleted.

### CarPlay and Android Auto

In a car with CarPlay or Android Auto, Shisho has three tabs: **Recent**, the audiobooks you're partway through, **Downloads**, the audiobooks on the phone, and **Library**, your libraries' audiobooks. **Recent** leaves out books whose [status](./reading-tracking.md#reading-status) is Read, Paused, or Did Not Finish. Now Playing and the car's own skip buttons use your skip lengths. With Android Auto, you can also say "play" and a book's title, then "on Shisho".

The car doesn't need the app open on the phone, and it works offline for downloaded audiobooks; others need a connection to your server, as on the phone. Listening in the car saves your place and counts in your reading history and stats, as on the phone.

## Reading

Books with an EPUB, KePub, MOBI, AZW3, CBZ, or PDF file have a **Read** button. A book with several such files has a read button on each in its list of files, and **Read** opens the one you read last. The reader needs the whole book before it can show a page, so opening a book that isn't on the phone [downloads](#downloads) it, and it stays on the phone, opening without a connection, until you remove it. If you close the reader before the book arrives, it keeps downloading in **Downloads**.

A tap on the left or right third of the page turns it, and a tap in the middle shows or hides the controls. A tap on a footnote reference opens the note in a card beside it, and a tap on a picture in the middle of the page opens it on its own. Press and hold to select text and use **Copy** and the rest of the system's menu.

In **Scrolled** layout, swipe left or right to go to the next or previous chapter.

The controls have:

- **Contents**, the book's chapters. For EPUB and KePub books these are the chapters Shisho has for the file, so [editing them](./metadata.md#chapters) changes them in the app too. MOBI and AZW3 books use the table of contents inside the file.
- A bar across the bottom to move through the book, with [back and forward](./reading-and-playback.md#going-back-after-a-jump) at its ends to where you were before a jump. In the app, going to another device's place is a jump too.
- **Search**, which finds a word or phrase anywhere in the book, as [search in the Shisho reader](./reading-and-playback.md#searching-inside-a-book) does. With a keyboard, Command-F opens search, Command-G and Shift-Command-G step through the results, and Escape closes it. On Android, use Ctrl in place of Command.
- **Settings**: the Shisho reader's [display settings](./reading-and-playback.md#display-settings). Settings are kept on each phone or tablet, so an iPad can read at a different size than a phone, and they apply to every book and account on it.

To read in your own font, open **Font** in the settings and tap **Import Font** to choose a TTF, OTF, or WOFF2 file from Files, or on Android from the file picker. The font stays on the phone or tablet, never on your server, and every account on it can use it.

Tap the line under the page to change the progress it shows: the pages left in the chapter, the pages left in the book, or none. The choice applies to every book on the phone or tablet, comics and PDFs included.

The app saves your place on every page turn, and a book opens at the same place in the app and the [Shisho reader](./reading-and-playback.md#epub-mobi-and-azw3-reader). Reading time is counted as the [Shisho reader counts it](./reading-tracking.md#reading-time), and reading starts and finishes a book's Read-through by the same [rules](./reading-tracking.md#starting-and-finishing-automatically). Places and reading time reach your server when the app syncs, such as when you close the book or open the app; reading done offline counts at the time you read. Opening a book follows the same rule as listening: your latest place from any device, unless you've also read on this phone since it last synced, when the other place is offered instead. While a book is open on screen, the app keeps checking for a newer place as it does in the player, and sends its own, so you can put down your e-reader and carry on in the app, or the other way round. A place on the page you're reading isn't offered, even when the other device counts it as a slightly different percentage.

### Comics and PDFs

CBZ and PDF files open in a page reader of their own, which turns pages the same way. Pinch, or double-tap, to zoom into a panel. Turned sideways, pages show two at a time, with the cover and any wide page on their own.

The pages come in the same order as in the [Shisho reader](./reading-and-playback.md#cbz-and-pdf-readers), so a page number means the same page in both. A comic's or PDF's file page lists its pages in a grid; tap one to open the reader there. Opening a page from the grid doesn't move your place, but turning on from it does, and starts a [Read-through](./reading-tracking.md#starting-and-finishing-automatically) there, so you can skip the pages before the story. Seeing the last page finishes the book.

The controls have:

- **Contents**, the chapters Shisho has for the file, such as a PDF's outline. [Editing them](./metadata.md#chapters) changes them in the app too.
- A bar across the bottom to move through the book, with [back and forward](./reading-and-playback.md#going-back-after-a-jump) at its ends.
- **Settings**: the **Paginated** or **Scrolled** flow, and **Follow Reading Direction**. The flow you pick is kept for the book in your account, so the Shisho reader and your other devices use it too. A file whose [Reading Direction](./metadata.md#reading-direction) is right to left, such as manga, turns the other way; turn off **Follow Reading Direction** to have every book turn left to right on that phone or tablet.

## Downloads

The **Download** button at the top of a book's page downloads all of the book's files, supplements included. Each file in a book's list of files also has its own download button, so you can keep a book's audiobook without its ebook, or the other way round. The download button at the top of a series or a list downloads every file of every book in it.

A book with a file on the phone has a small download mark on its cover. Press and hold a book's cover, or a file in a book's list of files, to download it or remove its download.

Downloads go on in the background, and one that's interrupted carries on from where it stopped. Downloads go on for the account you're using; another account's wait until you switch back to it.

A download on its way can be paused from the **Downloads** tab, the book's list of files, the file's page, or the menu you get by pressing and holding a book's cover or Home card. It stays paused until you resume it, even after the app closes or when **Download Currently Reading** or **Download the top of To Read** would start it. A running download keeps the [address](#sign-in) it started at while that address answers. To move it to the address the app uses now, such as your home address after you get home, pause and resume it. It carries on from where it was, except on an iPhone or iPad when the address changed, where it starts over.

Titles, authors, covers, and chapters come from the app's copy of your library, so an edit on the web shows in the app at its next sync without downloading anything again.

The **Downloads** tab lists what's downloaded and what's on its way, with the space they take and what's left on the phone. Books you've opened in the reader are listed too, since opening one downloads it.

These settings in **Download Settings**, the gear at the top of the **Downloads** tab, apply to every account on the phone, and each starts off:

- **Download on Wi-Fi only**: downloads wait while the phone is on cellular or a network the phone treats as limited or metered, such as a personal hotspot, and carry on once it's on Wi-Fi. Their covers, which are small, download on any network. A book you open in the reader still downloads on any network, since the reader needs the whole book to show a page, just as an audiobook streams on any network.
- **Remove when finished**: once you finish a book, on this phone, another device, or the web, all of its downloads are removed at the app's next sync, supplements included. If you finish it offline, they stay until the phone is back online, and a book you're reading or listening to keeps them until you close or pause it. Books you finished before turning this on, and ones you download again after finishing them, keep their downloads.
- **Download Currently Reading**: the file you're reading or listening to in each [Currently Reading](#your-reading-record) book downloads by itself, if it isn't on the phone already, so you can keep going offline. Only that file downloads, not the book's others. A file whose download you removed isn't downloaded again while you're still reading it.
- **Download the top of To Read**: the first books on your [To Read](#your-reading-record) list, from 1 to 20, download by themselves with all of their files, so the next ones are ready offline. **Download on Wi-Fi only** still applies. Nothing is removed when a book moves down the list, and a book whose download you removed isn't downloaded again while it stays near the top.

A downloaded file that's deleted from your library, or is in a library you lose access to, is removed from the phone at the next sync. One whose file in your library is replaced by a copy of a different size downloads again at the next sync, and the copy already on the phone plays or opens until the new one arrives.

### Sharing a File

**Share**, on a file's page, sends the file out of the app through the share sheet, such as to **Files** or another app. The copy carries the metadata Shisho has for the book now, as a download from the web does. Your server prepares that copy before sending it, which can take a while for a large audiobook the first time; sharing it again is quick. Sharing needs a connection to your server.

## Diagnostics

**Account > Export Diagnostics** shows the app's log of syncs, playback problems, books that wouldn't open, and downloads that failed, with the app, system, and server versions, and shares it as a text file. Server addresses and sign-in details are always removed. Books and files are named by id unless you turn on **Include titles**. Read it before you send it anywhere.

## Paths the App Uses

The app calls these paths on your server. A reverse proxy has to pass them, as [HTTPS and Reverse Proxies](./deployment-and-maintenance.md#https-and-reverse-proxies) describes. If an authentication proxy sits in front of Shisho, let them through without the proxy's login, as you would for [OPDS](./opds.md) or [Kobo Sync](./kobo-sync.md): Shisho authenticates them itself.

| Path | Used for |
|------|----------|
| `/mobile/*` | Signing in, syncing the library, your lists, and your reading and listening, covers, comic and PDF page thumbnails, downloads, sharing files, and playing audiobooks |

## Local Network and Certificates

The app connects over HTTPS. It also connects over plain HTTP to a server on your local network: a private IP address such as `192.168.1.20`, a Tailscale address, a `.local` or `.localhost` name, or a name without dots. Typing an address without `http://` or `https://` picks HTTP for those and HTTPS for anything else. The app refuses plain HTTP to any other address, since your password would cross the internet unencrypted. The first time it connects to the local network, iOS asks to allow it.

A server with a certificate from your own certificate authority works once the authority's profile is installed on the iPhone or iPad and turned on under **Settings > General > About > Certificate Trust Settings**. The app trusts what iOS trusts.

On Android, install the authority's certificate in the system settings, as a **CA certificate** under **Encryption & credentials** (where that is varies by phone).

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

**Likely cause:** The address is wrong, the phone isn't on the same network as a local server, or, on an iPhone or iPad, iOS was told not to allow the app on the local network.

**Verify:** Open the same address in the phone's browser.

**Fix:** Correct the address, or turn on Shisho under iOS's **Settings > Privacy & Security > Local Network**.

### Signing In Fails Behind an Authentication Proxy

**Symptom:** Signing in or syncing fails away from home, where an authentication proxy guards the server, while the web app works after the proxy's login. The app says something in front of the server turned it away, or that the server's Shisho is too old.

**Likely cause:** The proxy answers `/mobile/*` with its own login page or refusal.

**Verify:** While signed out of the proxy, open `https://your-server/mobile/server` in a browser. Shisho answers with a short JSON document; a login page means the proxy caught it.

**Fix:** Exempt `/mobile/*` from the proxy's login, as in [Paths the App Uses](#paths-the-app-uses).
