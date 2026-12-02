# KOReader

[KOReader](https://koreader.rocks/) can browse your library over OPDS and sync your reading with Shisho. Reading in KOReader then shows up in [your reading history](./reading-tracking.md): a book you start becomes **Currently Reading**, a paused one resumes, and reaching its last pages marks it **Read**.

The **KOReader plugin**, which every Shisho server serves, is the recommended way to connect. It signs KOReader in to Shisho with a pairing code, adds your library to KOReader's OPDS catalogs, keeps itself up to date from Shisho, and syncs your reading:

- **Reading time** comes from KOReader's own statistics, page by page, so it matches what KOReader's statistics screens show.
- **Offline reading** keeps its real dates, however long the e-reader stays offline, and nothing is lost in the meantime.
- **Your place** moves between KOReader, the Shisho reader, and your other devices.
- **Statuses and Ratings** go both ways: finishing a book in KOReader marks it **Read** in Shisho, marking it **Read** in Shisho shows it finished in KOReader, and your stars follow.
- **Older copies** that Shisho doesn't recognize, such as ones downloaded before v0.7.0, can be [linked to their book](#books-shisho-doesnt-recognize), bringing their history with them.
- **Several servers** sync from one e-reader, each getting the books it has.

Without the plugin, KOReader's built-in [progress sync](#turn-on-progress-sync) still syncs your place, but Shisho can only estimate your reading time from it, and reading done offline is dated when the e-reader next connects.

## Add a KOReader Device

Add one Device for each copy of KOReader, even when it runs on a Kobo: Kobo's own reader and KOReader are separate Devices.

1. Open the user menu, select **Devices**, and click **Connect Device**.
2. Choose **KOReader**, not **A Kobo**, even on a Kobo. Keep or change the name, and click **Continue**.

Shisho shows the plugin's setup steps, the same ones as under **Setup** on the Device's page, which also has everything to enter for [OPDS](#browse-over-opds) and [progress sync](#turn-on-progress-sync) without the plugin. A new KOReader Device follows your default [Delivery Rules](./users-and-permissions.md#delivery-rules-of-a-device) until you change its rules on its page. Deliver EPUBs as EPUB: KOReader renders a KePub the same as an EPUB, so converting gains nothing and costs a wait on each first download.

## Install the KOReader Plugin

KOReader can't install a plugin by itself, so the first install is by hand. Every later update comes from Shisho.

1. In the setup steps, or under **Setup** on the Device's page, click **Download Plugin**. The zip it downloads signs itself in to this server for the next 30 minutes, with no pairing code, and the page shows until when.
2. Connect the e-reader to your computer with USB, or on Android open a file manager.
3. Unzip the download into KOReader's plugins folder, so a `shisho.koplugin` folder sits inside it. The setup steps ask which device runs KOReader and show its folder:

   | Platform   | Plugins folder                                   |
   | ---------- | ------------------------------------------------ |
   | Kobo       | `.adds/koreader/plugins`                         |
   | Kindle     | `koreader/plugins`                               |
   | PocketBook | `applications/koreader/plugins`                  |
   | Android    | `koreader/plugins` in internal storage           |
   | Linux      | `~/.config/koreader/plugins`                     |
   | macOS      | `~/Library/Application Support/koreader/plugins` |

   Folders whose names start with a dot, such as Kobo's `.adds`, are hidden. To show them, press `Cmd+Shift+.` in Finder on a Mac, or choose **View > Show > Hidden items** in File Explorer on Windows.

4. Eject the e-reader and restart KOReader.

Click **Next** in Shisho to wait for KOReader. The screen switches to **Connected!** when the plugin first signs in, and lists what's left: turn off KOReader's own [progress sync](#turn-off-progress-sync) if you set it up before, link any [books Shisho doesn't recognize](#books-shisho-doesnt-recognize), and find your books in KOReader under **Search > OPDS catalog > Shisho**. If it never connects, **Not working?** opens [Troubleshooting](#troubleshooting).

Each Shisho release also attaches the plugin as `shisho.koplugin.zip` on its [GitHub release](https://github.com/shishobooks/shisho/releases). That zip knows no server, so after installing it, sign in with **Add a server** in the [plugin's menu](#sign-in-with-the-plugin).

## Sign In with the Plugin

With Wi-Fi on, a plugin downloaded from the Device's page signs itself in on its first launch, as long as that's within 30 minutes of the download. If Wi-Fi is off, it signs in the next time Wi-Fi comes on.

A pairing code is only for signing in later than that, for the plugin from the GitHub release, and for **Add a server**. When KOReader opens **Sign in to Shisho** with the server's URL filled in, click **KOReader asking for a pairing code?** on the Device's page, then **Pair**, and enter the code it shows as the **Pairing code**. A pairing code lasts 30 minutes, and clicking **Pair** or **Download Plugin** again replaces it, along with the sign-in of a download KOReader hasn't used yet. To sign in without the Device's page, choose **Use password** and enter your Shisho username and the Device's password. A server URL typed without `http://` or `https://` is tried with `https://` first.

The plugin's menu is **Shisho** in the top menu's tools tab, in the file browser and in an open book. Hold any item in it to see what it does. It lists each server you're signed in to; holding one shows when it last synced and whether it needs attention. **Add a server** signs in to another Shisho server, each as a Device of its own on that server; [Several Servers](#several-servers) covers how they sync. Under each server, **Enabled** turns syncing with it on or off, **Sign in again** signs in afresh, and **Remove server** removes the plugin's sign-in for it after you confirm.

Signing in adds the server's catalog to KOReader's OPDS catalogs as **Shisho** with the server's address, signed in with the Device's password, so you can browse and download without typing a password. If the catalog list already has an entry for the server's OPDS URL, such as one you added by hand, the plugin updates that entry instead of adding another, and keeps its name.

The Device's page shows when the Device last synced through the plugin, or, before its first sync, when it last connected, with the version of the plugin it reported. Its install steps fold away once the plugin has connected.

Regenerating the Device's password stops the plugin's sign-in working too. The server shows **Needs login** in the plugin's menu: choose **Sign in again** under it, and the OPDS catalog entry is updated with the new password.

## Update the Plugin

Each time Wi-Fi comes on, the plugin asks every server it's signed in to which version of the plugin it serves, and offers to install a newer one, then restarts KOReader into it. If you cancel, it doesn't offer that build again on its own; **Check for plugin update**, under **Settings** in the plugin's menu, offers it again. Before the plugin signs in to a server, it checks for nothing.

- **Several servers:** it offers an update only from a server with a strictly newer version that every server it's signed in to accepts. When a newer plugin wouldn't work with one of your servers, **Check for plugin update** names the server to upgrade first.
- **Builds of one version:** a different build of the version installed, such as one from a development server, is offered automatically only by the server the plugin was last installed from, so two development servers don't keep asking to swap it. **Check for plugin update** offers another server's build too, when the server it was installed from has nothing different.
- **On purpose:** **Reinstall plugin from this server** under a server installs the plugin that server serves, newer or older, and makes it the server the plugin was installed from. It's there when you're signed in to more than one server, or when the server serves a plugin an update would never install, such as an older version.
- **Signed out:** a server that shows **Needs login** offers no update until you sign in to it again.
- **Out of reach:** when a server doesn't answer, **Check for plugin update** names it and says it couldn't check it.

When a server no longer accepts the installed plugin, it shows **Update required** in the plugin's menu, and the plugin offers the update that server serves. If you'd rather not wait for Wi-Fi to come on again, choose **Check for plugin update**.

## Sync Reading with the Plugin

Once signed in, the plugin syncs on its own whenever Wi-Fi comes on, for any reason, so syncing never costs a Wi-Fi connection of its own. While Wi-Fi stays on, it also syncs every 20 pages, when you close a book, and when the device goes to sleep or wakes, as on Android. An e-reader such as a Kobo turns Wi-Fi off before it sleeps, so use **Turn Wi-Fi on to sync** there. A server that couldn't be reached is skipped for 15 minutes by the syncs as you read, and by the checks for a newer place on Wi-Fi that's already on (except with **When going to sleep and waking**), so a server that's down doesn't hold up your reading. It never turns Wi-Fi on by itself unless you ask it to:

- **Sync now** in the plugin's menu turns Wi-Fi on if needed and sends everything at once. Use it before you switch to another device. To sync without opening the menu, bind **Shisho: Sync now** to a gesture or tap in KOReader's **Settings > Taps and gestures > Gesture manager**. It works in a book and in the file browser.
- **Settings > Turn Wi-Fi on to sync** sets when the plugin turns Wi-Fi on by itself to sync:
  - **Never**, the default, uses only Wi-Fi that's already on.
  - **When going to sleep, at most hourly** turns Wi-Fi on briefly when the e-reader goes to sleep, syncs, and turns it off again, so Shisho stays current at the cost of some battery. It does this at most once an hour after the last sync or attempt, and not when no server can be synced, so putting the e-reader down often between short sittings doesn't turn Wi-Fi on each time.
  - **When going to sleep and waking** is the one to choose for reading on several devices, if you switch between this e-reader and another, such as the Shisho app. It syncs every time the e-reader goes to sleep, so the other device has your place, and every time it wakes or you open a book, checking for a newer place (see [Your Place](#your-place)). On an e-reader that keeps Wi-Fi off, turning Wi-Fi on at every wake and every sleep can noticeably shorten battery life.

  A sync as the e-reader goes to sleep runs while the sleep screen shows; waking the e-reader during it wakes it once the sync finishes, and a wake within half a minute of that sync doesn't sync again.
- **Settings > Daily sync**, off by default, syncs once a day at **Daily sync time**, 04:00 unless you change it, turning Wi-Fi on for it and off again. On a Kobo, and a Kindle that can wake on a timer, it wakes the e-reader from sleep to do it, and it goes back to sleep afterwards. On other devices, it syncs only if KOReader is open and awake then. An e-reader that's turned off doesn't sync.

On a Kobo, Kindle, or Cervantes, turning one of these on is all it takes: the plugin turns Wi-Fi on for them by itself, whatever KOReader's **Settings > Network > Action when Wi-Fi is off** says. With the e-reader awake, it reconnects in the background, as KOReader's **Restore Wi-Fi connection on resume** does, so nothing is shown and the screen keeps responding. Behind the sleep screen, it waits for the connection, syncs, and turns Wi-Fi off before the e-reader sleeps. It only ever turns off Wi-Fi it turned on. If KOReader's **Restore Wi-Fi connection on resume** is on, waking uses the connection KOReader brings back rather than starting another, and leaves Wi-Fi on. Wi-Fi a sync turns on and off again doesn't make **Restore Wi-Fi connection on resume** bring Wi-Fi back at the next wake, while Wi-Fi turned on for something you tapped stays on and comes back after sleep, as Wi-Fi you turn on yourself does. Anything you tap that needs the network, such as **Sync now**, **Check for plugin update**, **Send reading history**, or signing in, connects the same way with a short message, without asking first.

That background reconnect only knows the networks the e-reader itself saved, such as those in a Kobo's own Wi-Fi settings, not one you added only in KOReader. When it can't connect, the plugin connects the way KOReader usually does instead: a sync on its own shows KOReader's **Connecting to Wi-Fi…** message, and something you tapped may ask before turning Wi-Fi on, as it does elsewhere in KOReader. The check for a newer place as the e-reader wakes or opens a book does this only until the background reconnect has connected once on that e-reader; after that, a failed reconnect means you're out of range, and the check gives up rather than freeze the screen while KOReader searches for networks.

On other devices, these settings turn Wi-Fi on only where KOReader itself would turn it on without asking, so no question is left waiting on the sleep screen, and otherwise sync when Wi-Fi is already on. On a device where the plugin can't turn Wi-Fi on, turning one of them on in the plugin's menu says so. On Android and PocketBook, where turning Wi-Fi on needs you, they only ever use Wi-Fi that's already on.

A sync sends your reading time, your place in each book you read since the last one, and the [statuses and Ratings](#statuses-and-ratings) you changed, and brings back the ones changed in Shisho. Everything waits on the e-reader while it's offline, for days, weeks, or months, and a restart or a flat battery loses nothing that KOReader had already saved. A sync cut off halfway picks up where it stopped without sending anything twice. **Sync now** says when it finishes or fails, and how many [books Shisho doesn't recognize](#books-shisho-doesnt-recognize) are waiting to be linked on each server; a sync that runs on its own stays quiet.

### Several Servers

The plugin can sign in to several Shisho servers at once, such as your own and a friend's, each as a Device of its own on that server. At each sync, it first asks every server which of the books you've read since the last sync it recognizes:

- **Each server gets the books it recognizes.** A book on two servers counts on both. A book only one server recognizes goes only to that one, so your other servers never see it.
- **One server failing doesn't stop the others.** Each server the plugin can't reach still costs a short wait on every sync. For a server you can't always reach, such as one on your own computer, turn off **Enabled** under it in the plugin's menu: the plugin then doesn't contact it, offers no plugin updates from it, and keeps nothing waiting for it. Turned on again, it gets the reading time KOReader recorded in the meantime, but not your places from while it was off.
- **Your place comes from the newest.** When you open a book that two servers have, the plugin offers whichever has your latest place.
- **A book no server recognizes** waits until every enabled server has answered, so a server that's down never makes its own books look [unrecognized](#books-shisho-doesnt-recognize) on the others. A server marked [Needs login](#needs-login) hasn't answered either, so such books wait for you to sign in to it again.

**Remove server** under a server stops syncing with it, after you confirm. It deletes only the plugin's own sign-in for that server and what was waiting to go to it. KOReader's books, statistics, and OPDS catalogs stay as they are, and the server keeps the Device and everything it already received.

### Reading Time

The plugin sends the time KOReader's statistics recorded on each page, so your reading time in Shisho is measured, not estimated. [Reading Time From Devices](./reading-tracking.md#reading-time-from-devices) covers how it becomes reading sessions and which Read-through each belongs to. Reading a book you've never read, or one on To Read, starts its Read-through on the day you read it, even when its reading sessions reach Shisho days later.

Deleting a [reading session](./reading-stats.md#calendar) or a Read-through in Shisho stays deleted: the plugin's next sync doesn't bring back its reading sessions, even though KOReader's statistics still have them, and pages KOReader timed within ten minutes of a deleted session are left out too. Deleting or resetting statistics in KOReader changes nothing in Shisho.

Reading time needs KOReader's statistics, which are on by default: **Enabled** under **Tools > Reading statistics**. With statistics turned off, the plugin's menu and **Sync now** say that reading time won't sync, and your place still does.

### The E-Reader's Clock

Shisho dates your reading sessions and status changes by the e-reader's clock, corrected when it syncs: if the clock is more than 30 seconds off, Shisho shifts everything in that sync by the difference. Times before the Device was added to Shisho, or before 2000, as after a clock resets when the battery runs flat, are ignored and logged. [History you send](#send-your-existing-reading-history) is the exception: it predates the Device, so only times before 2000 are ignored in it, and it isn't shifted, since how far off the clock is now says nothing about how it was when you read. A time later than when the sync arrived is taken as the time it arrived. Days follow [your time zone](./reading-tracking.md#your-time-zone) in Shisho, not the e-reader's.

### Your Place

The plugin sends your place in each book with the time you were there, so a place from offline reading that's older than one Shisho already has keeps its reading time but doesn't move you back.

When you open a book or wake the e-reader with Wi-Fi already on, when Wi-Fi comes on, and after **Sync now**, the plugin asks Shisho for your latest place in the open book. The syncs that happen while you read, or as the e-reader sleeps, don't, so no question interrupts you. A place saved anywhere else is offered by name: **Shisho web reader** for the Shisho reader, or the name of the other Device. Under **Settings** in the plugin's menu, **Newer position from another reader** and **Older position from another reader** set what happens: **Ask** asks before going there, **Go there** goes without asking, and **Ignore** stays put. By default a newer place asks and an older one is ignored. A place on the page you're looking at is where you already are, so it isn't offered, even when the other reader counts it as a slightly different percentage. If you turn pages before a check's answer arrives, as you might right after waking the e-reader, the place is still offered, but asked about even under **Go there**, so you're never moved while you read. Going to another reader's place, with **Go there** or by choosing **Go** when asked, saves where you were first, so KOReader's **Back** returns you there. [Moving Between Readers](./reading-tracking.md#moving-between-readers) covers what carries for each format.

Opening a book doesn't turn Wi-Fi on, except with **Turn Wi-Fi on to sync** set to **When going to sleep and waking**. With that choice, waking and opening a book turn Wi-Fi on in the background to check for a newer place:

- **Waking with a book open** checks it, then turns Wi-Fi off again.
- **Waking into the file browser** leaves Wi-Fi on for up to 2 minutes, so a book you open soon after checks over the same connection. Wi-Fi goes off when the 2 minutes are up or when the e-reader sleeps, whichever comes first. If something else is using it then, such as a download from an OPDS catalog, it stays on.
- **Opening a book** checks it, turning Wi-Fi on if it's off, however recently the plugin synced. The book opens at once.
- **When no server can be reached**, a short message says the plugin couldn't reach Shisho to check for a newer place. Otherwise the check is silent unless it has a place to offer.
- **Out of range of your networks**, once Wi-Fi fails to connect it waits 15 minutes before turning it on again at a sleep, wake, or book open.
- **If KOReader keeps the sleep screen up after waking**, as its **Postpone screen update after wake-up** setting can, the check waits until it's gone, so its question isn't hidden behind it.

### Statuses and Ratings

A book's status in KOReader, which you set in **Book status**, at the end-of-book prompt, or from the file browser, syncs both ways with its [status](./reading-tracking.md) in Shisho, and so do its stars. This covers every book on the e-reader that [Shisho recognizes](#which-books-sync), including books KOReader has never opened.

From KOReader, at the next sync:

| In KOReader | In Shisho                                                                                            |
| ----------- | ---------------------------------------------------------------------------------------------------- |
| Finished    | Marks the book **Read**, ending the day you finished it                                              |
| On hold     | Pauses the Read-through underway, or starts one, paused                                              |
| Reading     | Resumes a paused Read-through, or starts one. A book you'd finished or stopped is then being reread |

Opening a book you've already marked never changes its status in KOReader, so opening a finished book to look something up leaves it **Read** in both, and the time you spend in it still counts as reading time. KOReader marks a book Reading the first time you open it, and Shisho follows as for any other change: the book becomes **Currently Reading**, and one you'd finished or stopped is being reread, from the day you opened it.

From Shisho, at the next sync:

| In Shisho                        | In KOReader |
| -------------------------------- | ----------- |
| Read                             | Finished    |
| Paused                           | On hold     |
| Did Not Finish                   | On hold     |
| Currently Reading                | Reading     |
| To Read, Reference, or no status | Left alone  |

KOReader has nothing closer to Did Not Finish than On hold. The plugin remembers that it wrote On hold, so the book stays **Did Not Finish** in Shisho and never comes back as **Paused**.

A [Reference](./reading-tracking.md#reference-books) book keeps whatever status it had in KOReader, such as Reading. Changing its status in KOReader, or sending your history, never changes it in Shisho, but your reading time and place in it still sync.

A status from Shisho reaches a book KOReader has never opened too, as when you finish a book on one e-reader and copy it onto another: the plugin keeps an index of the EPUB, KePub, PDF, CBZ, MOBI, and AZW3 files on the device, and marks the book as KOReader's file browser does. On an e-reader, such as a Kobo, Kindle, or PocketBook, the index covers every folder of its storage except hidden ones, wherever you copied or downloaded a book. On Android and computers, it covers the home folder and the OPDS download folder you've set in KOReader, if you've set them. Every **Sync now** brings the index up to date, as do the syncs when Wi-Fi comes on, as the e-reader goes to sleep (except on Wi-Fi already on under **Never** or **When going to sleep, at most hourly**), and **Daily sync**, at most every ten minutes. The syncs every 20 pages, when you close a book, and when you wake the e-reader or open a book leave it alone. A change made in the file browser to a book that isn't in KOReader's history goes at the next sync that brings the index up to date. A very large library is indexed over several syncs.

At its first sync with a server, the plugin writes Shisho's statuses and Ratings to the books it finds, except where KOReader already had a status or stars from before the day you first signed in to that server: those stay as they are on the e-reader until one side changes. They go to Shisho only if you [send your reading history](#send-your-existing-reading-history).

When a book's status changed in KOReader and in Shisho since the last sync, the later change wins, compared by day, since KOReader records only the day of a status change. On the same day, Shisho's change wins. KOReader's change is then replaced on the e-reader at that sync.

**Ratings:** a book's stars in KOReader set its Rating in Shisho to that many stars. A Rating set in Shisho shows in KOReader rounded to whole stars, halves rounding up, and at least one star, so 3.75 stars show as 4. The plugin sends a Rating only when you change it in KOReader, so the rounded copy never replaces a quarter-star Rating, and removing a Rating in either place removes it in the other. When the Rating changed in both places since the last sync, the later day wins, as for statuses. KOReader doesn't date a Rating, so a change made with a book open is dated when the plugin saw it, and one made in the file browser by the day KOReader saved it.

### Send Your Existing Reading History

The first time the plugin signs in to a server, it asks whether to send the history KOReader recorded before: your reading time, and your books' statuses and stars. Choose **Send history** to have [Reading Stats](./reading-stats.md) cover the years you've already read in KOReader, or **Don't send** to send only what you read from now on. Nothing goes to that server until you answer, and with Wi-Fi on, a sync starts as soon as you do. **Sign in again** never asks, and **Settings > Reading history on first sign-in** in the plugin's menu can answer for every later first sign-in: **Ask**, the default, **Send**, or **Don't send**. An answer from the setting syncs at once too.

If you chose **Don't send**, you can still send it later: choose **Send reading history** under the server in the plugin's menu, and confirm. It sends the same history, at once, turning Wi-Fi on if needed. Reading time that already synced since you signed in isn't added again. The item is gone once history has been sent.

Once history has been sent, **Send reading history again** under the server sends every reading session KOReader recorded once more, with the statuses and stars of the books the server lists as [unrecognized](#books-shisho-doesnt-recognize). Shisho takes in only what it doesn't already have, so nothing is counted twice, nothing you deleted in Shisho comes back, and books you linked stay linked. Use it to bring back the reading history of a book you [restored](#books-shisho-doesnt-recognize) after deleting it. It needs Shisho newer than v0.8.0 on that server: under a server on v0.8.0 or older, the item doesn't appear until you upgrade Shisho there.

For each book the server [recognizes](#which-books-sync), history sends:

- **Reading time:** every page KOReader's statistics timed, as reading sessions on the days they happened, however long ago, as [the e-reader's clock](#the-e-readers-clock) dated them.
- **Statuses:** for a book with no Read-through in Shisho, its status in KOReader makes one, beginning on the day of its first reading session in Shisho, or on the day KOReader recorded the status when that's earlier or the book has no sessions. A [Reference](./reading-tracking.md#reference-books) book gets none.
- **Ratings:** a book with no Rating in Shisho takes its stars from KOReader.

| In KOReader | Read-through made in Shisho                                      |
| ----------- | ---------------------------------------------------------------- |
| Finished    | Finished, ending on the day KOReader recorded it finished        |
| On hold     | Underway and paused                                              |
| Reading     | Underway                                                         |

A book that already has a Read-through or a Rating in Shisho keeps what it has: history fills in only what's missing, so sending it never changes a record you made in Shisho, and history that reaches Shisho twice adds nothing. A finished Read-through from history leaves a book on To Read, as a reread you queued. Once its history has gone, a book syncs like any other, so where Shisho's status or Rating differs from KOReader's, the e-reader takes Shisho's at that sync.

History can't know everything:

- **Rereads:** KOReader keeps only a book's current status, not the times you read it before, so history makes at most one Read-through per book. A book you read twice gets one Read-through, from your first session, and reading outside its dates still counts toward your reading time.
- **Books with no status:** reading in a book KOReader shows no status for counts toward your reading time but starts no Read-through.
- **Books Shisho doesn't recognize:** their reading time, statuses, and stars wait on the Device's page, and arrive when you [link the book](#books-shisho-doesnt-recognize), by the same rules as the rest of history.

A large history goes in batches, and the plugin shows how many pages have gone. If Wi-Fi drops partway, the next sync carries on where it stopped without sending anything twice, and holding the server in the plugin's menu shows how many pages are still to go. The syncs while you read and as the e-reader sleeps send only a little of it each time, so they don't hold you up. Statuses and stars go once every page has, so with KOReader's statistics turned off, they wait until you turn statistics on again.

If you used [progress sync](#turn-off-progress-sync) on this Device before the plugin, its estimated reading sessions for the same time are replaced, as below.

### Switching Between Two KOReader Devices

Sign in to Shisho with the plugin on both, each as its own KOReader Device. Before you put one down, choose **Sync now** on it. Then open the book on the other with Wi-Fi on, and it offers to jump to where you stopped. A book you finish on one shows finished on the other once both have synced.

Leave KOReader's own statistics cloud sync (**Cloud sync** under **Reading statistics**) unset on both. It copies one device's statistics into the other's, and the plugin would then send those reading sessions again as the other device's, counting them twice.

### Turn Off Progress Sync

Once a Device syncs through the plugin, Shisho ignores KOReader's progress sync from it, since the plugin reports the same reading sessions with their real time, and the Device's page says to turn progress sync off. In KOReader, open a book, open **Progress sync** from the tools menu, and turn off **Automatically keep documents in sync**.

Shisho estimated the reading time progress sync reported. Wherever the plugin's measured sessions cover the same time on the same Device in the same file, as when you [send your history](#send-your-existing-reading-history), the estimate is deleted, so the time isn't counted twice.

### Needs Login

Regenerating the Device's password, or deleting the Device, marks the server **Needs login** in the plugin's menu. Everything you read stays queued on the e-reader until you choose **Sign in again**, and then arrives with nothing lost.

## Books Shisho Doesn't Recognize

The plugin can bring in a copy Shisho doesn't [recognize](#which-books-sync), such as one downloaded before v0.7.0 or edited elsewhere. When no server you're signed in to recognizes a book you read, the plugin sends each of them its reading history anyway: its reading sessions, status, Rating, and place, with what KOReader knows of it, such as its title, authors, identifiers, and language. Each server holds that history, counting it toward nothing yet, and lists the book under **Unrecognized Books** on the KOReader Device's page, at the top of the page while any are waiting to be linked. The **Devices** page shows how many are waiting on each Device.

For each book, the page suggests books from your libraries: ones with a matching identifier, such as an ISBN, first, and then ones whose title and author match. Each book shows its best match, to link in one click, and **Dismiss**; **More**, beside its title, shows the other suggestions and a search. The books you've linked fold away under **Linked**, and the ones you've dismissed under **Dismissed**. Suggestions and search cover only the libraries you can access and the books the Device [reaches](./users-and-permissions.md#which-books), and never audiobooks. Only you see your Devices' unrecognized books, and a link is yours alone: another user with an identical copy links their own.

- **Link** links the copy to the file you choose, from a suggestion or a search. Everything held for it is added at once, without waiting for the e-reader to sync: its reading sessions, its status, its Rating, and its place. [History](#send-your-existing-reading-history) you sent for it follows history's rules, so it fills in only what Shisho has none of. From then on, the copy syncs like any other book.
- **Unlink**, on a book under **Linked**, undoes a link made to the wrong book, after you confirm. The copy stops syncing with that book on all your Devices and is listed to link again, and its reading sessions from then on are held until you do. What the link already added stays, so delete any wrong [reading sessions](./reading-stats.md#calendar) or Read-throughs, and change the book's status, Rating, or place, by hand.
- **Dismiss** sets the copy aside under **Dismissed**, such as a book you haven't added to your library yet. Its reading history stays held, and so do the reading sessions KOReader sends for it later, so nothing is lost. The message that follows offers **Undo**. **Dismiss all**, above the list, does the same for every book still to link, after you confirm. Linked books stay.
- **Restore**, on a book under **Dismissed**, lists it to link again, with suggestions, such as once you've added the book.
- **Delete history**, on a book under **Dismissed**, deletes the reading history held for the copy, and the reading sessions KOReader sends for it later are dropped. Use it for a book from another server's library that shouldn't be kept on this one. It asks first, unless you checked **Don't ask again**, which this browser remembers, so deleting several takes one click each. The book stays under **Dismissed**, marked **Reading history deleted**. KOReader keeps its own record on the e-reader: to bring the history back, **Restore** the book, then choose [Send reading history again](#send-your-existing-reading-history) in the plugin's menu.

A linked copy keeps the reading sessions, status, and Rating of any other book, but its place syncs as a percentage only: its file isn't the one in your library, so an exact spot in it may not line up. The Shisho reader, a Kobo, and KOReader with the plugin open the book at that percentage, and KOReader goes to the same percentage of the copy. KOReader's built-in progress sync gets no place for it. Under **Linked**, the Device's page suggests downloading the book again from Shisho to sync your exact place.

If the file a copy is linked to is later deleted, or falls outside your libraries or the books the Device reaches, the copy is listed to link again, and its reading sessions from then on are held for it.

With [several servers](#several-servers):

- A book is listed only when none of your servers recognizes it, and only once every enabled server has answered.
- Linking a book on one server removes it from the others' lists at the plugin's next sync, along with the reading history they held for it, so you link it once. To link the same copy on a second server, download the book from that server instead.
- Dismissing a book, or deleting its history, on one server leaves the others' lists alone.
- Unlinking a book lists it again on your other servers once you read more of it, with only the reading sessions after the unlink, because none of them recognizes it now.

## Browse Over OPDS

The KOReader plugin adds the catalog for you when it signs in. To add it by hand instead, open **OPDS catalog** from the top menu's search tab, add a catalog with the plus button, and enter the **OPDS URL**, **Username**, and **Password** from the Device's page. The [OPDS Catalog](./opds.md) page covers what the catalog offers.

## Turn On Progress Sync

Progress sync is KOReader's built-in way to sync your place, for when you don't use the plugin. Don't use both for one Device: once the Device syncs through the plugin, Shisho ignores progress sync from it.

KOReader shows its **Progress sync** menu only with a book open, so open any book, then open the tools menu and select **Progress sync**. You set this up once: the settings apply to every book in KOReader.

1. Choose **Custom sync server** and enter the **Custom sync server** URL from the Device's page.
2. Choose **Register / Login**, enter your Shisho username and the Device's password, and tap **Login**. **Register** does not work here: it shows a message pointing you to the Devices page, because the Device is your account.
3. Turn on **Automatically keep documents in sync**, which is off by default. [Automatic Sync and Battery](#automatic-sync-and-battery) covers its battery cost and what happens if you leave it off.
4. Keep **Document matching method** on **Binary**, KOReader's default. Shisho does not support **Filename** matching.

### Automatic Sync and Battery

With automatic sync on, KOReader pulls your position when a book opens and when the device wakes, and pushes it when a book closes and when the device sleeps. **Periodically sync every # pages**, below it in the menu, also pushes while you read. Each sync needs a network connection:

- On an e-reader where KOReader manages Wi-Fi, such as a Kobo, KOReader turns Wi-Fi on to pull when a book opens or the device wakes, and to push before the device sleeps, then turns it off again. Turning Wi-Fi on that often uses more battery than leaving sync off. KOReader enables automatic sync only when **Settings > Network > Action when Wi-Fi is off** is set to **Turn on**.
- A push KOReader can't send, because Wi-Fi is off or out of range, waits in a queue and goes out the next time KOReader connects with a book open. Several queued pushes sent together update your place in the order KOReader sends them, and add no [reading time](./reading-tracking.md#reading-time-from-devices).

KOReader doesn't tell Shisho when you read, so Shisho dates each position when the push arrives. The longer a push waits, the less accurate your reading dates are. A book you start or finish offline is dated the day KOReader next pushes it, and its [last read](./reading-tracking.md#last-read) is the time of that push. Until then, the Shisho reader and your other devices still have your old place.

You can leave automatic sync off to save battery. KOReader then pushes only when you choose **Push progress from this device now** in the **Progress sync** menu, and it sends only the open book's position. Every book you read in the meantime keeps its place in KOReader and syncs the next time you open it and push. You give up accurate dates for the battery you save, so a Read-through can start or end on the day you pushed rather than the day you read. To correct those dates, use **Edit dates** in [Reading History](./reading-tracking.md#reading-history).

Regenerating the Device's password stops the old one working for sync as well as OPDS. Log in again in KOReader with the new one.

## Which Books Sync

This applies to the plugin and to progress sync alike. KOReader identifies a book by a hash of the file's bytes, so a book syncs when its file is one Shisho produced or holds:

- **Downloaded from Shisho**, over OPDS or from the web interface, individually or in a bulk download. A copy keeps syncing after you edit the book's metadata, without downloading it again.
- **Copied over by hand**, as long as it is an unmodified copy of the file in your library.

A book in a library you can't access, or one the Device doesn't [reach](./users-and-permissions.md#which-books), syncs as if Shisho didn't have it.

A copy that differs from those by even one byte does not sync, such as one edited elsewhere, unless you [link it](#books-shisho-doesnt-recognize) with the plugin. KOReader also remembers a book's hash, so a file replaced in place on the device keeps reporting the hash of the copy it replaced. Delete the book and its metadata from KOReader, then download it again.

A copy downloaded from an older version of Shisho that didn't record these hashes shows as no progress too. Download it again, or, with the plugin, [link it](#books-shisho-doesnt-recognize) on the Device's page.

## Moving Between Readers with Progress Sync

With the plugin, see [Your Place](#your-place) instead. A KOReader Device never moves itself. KOReader ignores a position it pushed, so pulling on the same device leaves you where you are, and KOReader says the latest progress is coming from this device.

KOReader offers to jump to a position saved anywhere else, and names where it came from: **Shisho web reader** for the Shisho reader, or the name of the other KOReader or Kobo Device. Under **Sync behavior** in the **Progress sync** menu, **Sync to a newer state** and **Sync to an older state** set whether it asks first: on **Prompt** KOReader asks before jumping, and on **Auto** it jumps. [Moving Between Readers](./reading-tracking.md#moving-between-readers) covers what carries for each format.

## Finishing a Book

With the plugin, marking a book finished in KOReader marks it **Read**; see [Statuses and Ratings](#statuses-and-ratings). With either, pushing a position 99% or more through a book marks it **Read**, as a streaming service counts an episode watched once the credits start. A [Reference](./reading-tracking.md#reference-books) book is never marked read either way. The last pages are usually back matter, and KOReader's continuous view never reports exactly 100%. In continuous view KOReader reports the top of the screen, so the last screen of a very short book can stay below 99%; use **Mark as read** in Shisho for those. Going back before that point in KOReader within 15 minutes undoes the finish, as it does in the [Shisho reader](./reading-tracking.md#starting-and-finishing-automatically). A push from KOReader can't undo a finish made in another reader, since it may be one KOReader queued from before.

## Troubleshooting

### Login Fails

KOReader shows the message from Shisho. Check that the username is your Shisho username and the password is the **Device password** of a KOReader Device, not your account password or the password of another type of Device. If you regenerated the Device password, log in with the new one. A deactivated user, or a role without Books Read, cannot log in.

### The Plugin Says the Pairing Code Is Wrong or Has Expired

The code was mistyped, has expired, or was replaced. A code lasts 30 minutes, and clicking **Pair** or **Download Plugin** on the Device's page replaces the code before it. Check that the code you entered is the one the Device's page shows now, without the countdown having run out. If it isn't, click **KOReader asking for a pairing code?** on the Device's page, then **Pair**, and enter the new code. Only a KOReader Device's code signs the plugin in.

### Reading Time Doesn't Sync

The plugin reads your reading time from KOReader's statistics, so check that **Enabled** under **Tools > Reading statistics** is on. Your place syncs either way. A server marked **Needs login** in the plugin's menu gets nothing until you sign in to it again; what you read in the meantime stays queued.

### KOReader Says "No Progress Found"

Either Shisho has no position yet for that file, or it doesn't recognize the file; see [Which Books Sync](#which-books-sync). Shisho logs each hash it doesn't recognize, under **koreader document not recognized**, at the info level. To see which book it was, turn on **Send document metadata** under **Progress sync** in KOReader: a push then logs the title too.
