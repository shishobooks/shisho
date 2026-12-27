# KOReader

[KOReader](https://koreader.rocks/) can browse your library over OPDS and sync your reading with Shisho. Reading in KOReader then shows up in [your reading history](./reading-tracking.md): a book you start becomes **Currently Reading**, a paused one resumes, and reaching its last pages marks it **Read**.

The **KOReader plugin**, which every Shisho server serves, is the recommended way to connect. It signs KOReader in to Shisho with a pairing code, adds your library to KOReader's OPDS catalogs, keeps itself up to date from Shisho, and syncs your reading:

- **Reading time** comes from KOReader's own statistics, page by page, so it matches what KOReader's statistics screens show.
- **Offline reading** keeps its real dates, however long the e-reader stays offline, and nothing is lost in the meantime.
- **Your place** moves between KOReader, the Shisho reader, and your other devices.
- **Statuses and Ratings** go both ways: finishing a book in KOReader marks it **Read** in Shisho, marking it **Read** in Shisho shows it finished in KOReader, and your stars follow.
- **Copies Shisho doesn't recognize**, such as ones edited elsewhere, can be [linked to their book](#books-shisho-doesnt-recognize), bringing their history with them.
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

The plugin's menu is **Shisho** in the top menu's tools tab, in the file browser and in an open book. Hold any item in it to see what it does. It lists each server you're signed in to. **Add a server** signs in to another Shisho server, each as a Device of its own on that server; [Several Servers](#several-servers) covers how they sync.

Signing in adds the server's catalog to KOReader's OPDS catalogs as **Shisho**, signed in with the Device's password, so you can browse and download without typing a password. If the catalog list already has an entry for the server's OPDS URL, such as one you added by hand, the plugin updates that entry instead of adding another. If the entry goes missing, **Add to OPDS catalog** under the server adds it again, with no pairing code or password to enter.

## Update the Plugin

Each time Wi-Fi comes on, the plugin asks every server it's signed in to which version of the plugin it serves, and offers to install a newer one, then restarts KOReader into it. If you cancel, **Check for plugin update**, under **Settings** in the plugin's menu, offers it again.

With several servers, the plugin offers only an update every server it's signed in to accepts; **Check for plugin update** names a server to upgrade first. **Reinstall plugin from this server** installs the plugin a server serves, newer or older. It's under the server when you're signed in to more than one, or when the server serves a plugin an update would never install, such as an older version.

When a server no longer accepts the installed plugin, it shows **Update required** in the plugin's menu, and the plugin offers the update that server serves.

## Sync Reading with the Plugin

Once signed in, the plugin syncs on its own whenever Wi-Fi comes on, for any reason. While Wi-Fi stays on, it also syncs as you read, when you close a book, and when the device goes to sleep or wakes. An e-reader such as a Kobo turns Wi-Fi off before it sleeps, so use **Turn Wi-Fi on to sync** there. The plugin never turns Wi-Fi on by itself unless you ask it to:

- **Sync now** in the plugin's menu turns Wi-Fi on if needed and sends everything at once. Use it before you switch to another device. To sync without opening the menu, bind **Shisho: Sync now** to a gesture or tap in KOReader's **Settings > Taps and gestures > Gesture manager**.
- **Settings > Turn Wi-Fi on to sync** sets when the plugin turns Wi-Fi on by itself to sync:
  - **Never**, the default, uses only Wi-Fi that's already on.
  - **When going to sleep, at most hourly** turns Wi-Fi on briefly when the e-reader goes to sleep, syncs, and turns it off again, so Shisho stays current at the cost of some battery.
  - **When going to sleep and waking** is the one to choose if you switch between this e-reader and another device, such as the Shisho app. It syncs every time the e-reader goes to sleep, so the other device has your place, and checks for a newer place every time it wakes or you open a book (see [Your Place](#your-place)). On an e-reader that keeps Wi-Fi off, turning Wi-Fi on at every wake and every sleep can noticeably shorten battery life.
- **Settings > Daily sync**, off by default, syncs once a day at **Daily sync time**, turning Wi-Fi on for it and off again. On a Kobo, and a Kindle that can wake on a timer, it wakes the e-reader from sleep to do it. On other devices, it syncs only if KOReader is open and awake then. An e-reader that's turned off doesn't sync.

On a Kobo, Kindle, or Cervantes, the plugin turns Wi-Fi on for these settings by itself, whatever KOReader's **Settings > Network > Action when Wi-Fi is off** says, and only ever turns off Wi-Fi it turned on. It connects in the background only to networks the e-reader itself saved, such as those in a Kobo's own Wi-Fi settings, not one you added only in KOReader; otherwise it connects the way KOReader usually does, which can show **Connecting to Wi-Fi…** or ask before turning Wi-Fi on. When you move to a network you added only in KOReader, turn Wi-Fi off and tap **Sync now** there once, or syncs at sleep and wake may not connect. On Android and PocketBook, where turning Wi-Fi on needs you, these settings only use Wi-Fi that's already on. On other devices, they turn Wi-Fi on only where KOReader itself would without asking.

A sync sends your reading time, your place in each book you read since the last one, and the [statuses and Ratings](#statuses-and-ratings) you changed, and brings back the ones changed in Shisho. Everything waits on the e-reader while it's offline, for days, weeks, or months, and a restart or a flat battery loses nothing that KOReader had already saved. **Sync now** says when it finishes or fails, and how many [books Shisho doesn't recognize](#books-shisho-doesnt-recognize) are waiting to be linked on each server; a sync that runs on its own stays quiet.

### Several Servers

The plugin can sign in to several Shisho servers at once, such as your own and a friend's, each as a Device of its own on that server. Each server gets only the books it recognizes: a book on two servers counts on both, and a book only one server recognizes goes only to that one. When you open a book that two servers have, the plugin offers whichever has your latest place.

One server failing doesn't stop the others, but each server the plugin can't reach costs a short wait on every sync. For a server you can't always reach, such as one on your own computer, turn off **Enabled** under it in the plugin's menu: the plugin then doesn't contact it, offers no plugin updates from it, and keeps nothing waiting for it. Turned on again, it gets the reading time KOReader recorded in the meantime, but not your places from while it was off.

**Remove server** under a server stops syncing with it, after you confirm. It deletes only the plugin's own sign-in for that server and what was waiting to go to it. KOReader's books, statistics, and OPDS catalogs stay as they are, and the server keeps the Device and everything it already received.

### Reading Time

The plugin sends the time KOReader's statistics recorded on each page, so your reading time in Shisho is measured, not estimated. [Reading Time From Devices](./reading-tracking.md#reading-time-from-devices) covers how it becomes reading sessions. Reading a book you've never read, or one on To Read, starts its Read-through on the day you read it, even when its reading sessions reach Shisho days later.

Deleting a [reading session](./reading-stats.md#calendar) or a Read-through in Shisho stays deleted: the plugin's next sync doesn't bring back its reading sessions, even though KOReader's statistics still have them. Deleting or resetting statistics in KOReader changes nothing in Shisho.

Reading time needs KOReader's statistics, which are on by default: **Enabled** under **Tools > Reading statistics**. With statistics turned off, your place still syncs.

### The E-Reader's Clock

Shisho dates your reading sessions and status changes by the e-reader's clock. If the clock is off when the plugin syncs, Shisho shifts everything in that sync by the difference. [History you send](#send-your-existing-reading-history) is not shifted. Times before 2000, as after a clock resets when the battery runs flat, are ignored. Days follow [your time zone](./reading-tracking.md#your-time-zone) in Shisho, not the e-reader's.

### Your Place

The plugin sends your place in each book with the time you were there, so a place from offline reading that's older than one Shisho already has keeps its reading time but doesn't move you back.

When you open a book or wake the e-reader with Wi-Fi already on, when Wi-Fi comes on, and after **Sync now**, the plugin asks Shisho for your latest place in the open book. A place saved anywhere else is offered by name: **Shisho web reader** for the Shisho reader, or the name of the other Device. Under **Settings** in the plugin's menu, **Newer position from another reader** and **Older position from another reader** set what happens: **Ask** asks before going there, **Go there** goes without asking, and **Ignore** stays put. By default a newer place asks and an older one is ignored. A place on the page you're looking at isn't offered, even when the other reader counts it as a slightly different percentage. Going to another reader's place saves where you were first, so KOReader's **Back** returns you there. [Moving Between Readers](./reading-tracking.md#moving-between-readers) covers what carries for each format.

Opening a book doesn't turn Wi-Fi on, except with **Turn Wi-Fi on to sync** set to **When going to sleep and waking**. With that choice, waking and opening a book turn Wi-Fi on in the background to check for a newer place, and the book opens at once. When no server can be reached, a short message says the plugin couldn't reach Shisho to check; otherwise the check is silent unless it has a place to offer.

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

A status from Shisho reaches a book KOReader has never opened too, as when you finish a book on one e-reader and copy it onto another. On an e-reader, such as a Kobo, Kindle, or PocketBook, the plugin finds books in every folder of its storage except hidden ones. On Android and computers, it looks in the home folder and the OPDS download folder you've set in KOReader, if you've set them. **Sync now** picks up books added since the last sync, and a very large library is covered over several syncs.

At its first sync with a server, the plugin writes Shisho's statuses and Ratings to the books it finds, except where KOReader already had a status or stars from before the day you first signed in to that server: those stay as they are on the e-reader until one side changes. They go to Shisho only if you [send your reading history](#send-your-existing-reading-history).

When a book's status changed in KOReader and in Shisho since the last sync, the later change wins, compared by day, since KOReader records only the day of a status change. On the same day, Shisho's change wins.

**Ratings:** a book's stars in KOReader set its Rating in Shisho to that many stars. A Rating set in Shisho shows in KOReader rounded to whole stars, halves rounding up, and at least one star, so 3.75 stars show as 4. The plugin sends a Rating only when you change it in KOReader, so the rounded copy never replaces a quarter-star Rating, and removing a Rating in either place removes it in the other. When the Rating changed in both places since the last sync, the later day wins, as for statuses.

### Send Your Existing Reading History

The first time the plugin signs in to a server, it asks whether to send the history KOReader recorded before: your reading time, and your books' statuses and stars. Choose **Send history** to have [Reading Stats](./reading-stats.md) cover the years you've already read in KOReader, or **Don't send** to send only what you read from now on. Nothing goes to that server until you answer. **Settings > Reading history on first sign-in** in the plugin's menu can answer for every later first sign-in: **Ask**, the default, **Send**, or **Don't send**.

If you chose **Don't send**, you can still send it later: choose **Send reading history** under the server in the plugin's menu, and confirm. Reading time that already synced since you signed in isn't added again.

Once history has been sent, **Send reading history again** under the server sends every reading session KOReader recorded once more, with the statuses and stars of the books the server lists as [unrecognized](#books-shisho-doesnt-recognize). Shisho takes in only what it doesn't already have, so nothing is counted twice, nothing you deleted in Shisho comes back, and books you linked stay linked. Use it to bring back the reading history of a book you [restored](#books-shisho-doesnt-recognize) after deleting it.

For each book the server [recognizes](#which-books-sync), history sends:

- **Reading time:** every page KOReader's statistics timed, as reading sessions on the days they happened, however long ago.
- **Statuses:** for a book with no Read-through in Shisho, its status in KOReader makes one, starting no later than its first reading session. A [Reference](./reading-tracking.md#reference-books) book gets none.
- **Ratings:** a book with no Rating in Shisho takes its stars from KOReader.

| In KOReader | Read-through made in Shisho                                      |
| ----------- | ---------------------------------------------------------------- |
| Finished    | Finished, ending on the day KOReader recorded it finished        |
| On hold     | Underway and paused                                              |
| Reading     | Underway                                                         |

A book that already has a Read-through or a Rating in Shisho keeps what it has: history fills in only what's missing, so sending it never changes a record you made in Shisho. Once its history has gone, a book syncs like any other, so where Shisho's status or Rating differs from KOReader's, the e-reader takes Shisho's at that sync.

History can't know everything:

- **Rereads:** KOReader keeps only a book's current status, so history makes at most one Read-through per book. A book you read twice gets one Read-through, from your first session, and reading outside its dates still counts toward your reading time.
- **Books with no status:** reading in a book KOReader shows no status for counts toward your reading time but starts no Read-through.
- **Books Shisho doesn't recognize:** their reading time, statuses, and stars wait on the Device's page, and arrive when you [link the book](#books-shisho-doesnt-recognize).

A large history goes in batches, and the plugin shows its progress. If Wi-Fi drops partway, the next sync carries on where it stopped. Statuses and stars go once all of the reading time has, so with KOReader's statistics turned off, they wait until you turn statistics on again.

### Switching Between Two KOReader Devices

Sign in to Shisho with the plugin on both, each as its own KOReader Device. Before you put one down, choose **Sync now** on it. Then open the book on the other with Wi-Fi on, and it offers to jump to where you stopped. A book you finish on one shows finished on the other once both have synced.

Leave KOReader's own statistics cloud sync (**Cloud sync** under **Reading statistics**) unset on both. It copies one device's statistics into the other's, and the plugin would then send those reading sessions again as the other device's, counting them twice.

### Turn Off Progress Sync

Once a Device syncs through the plugin, Shisho ignores KOReader's progress sync from it, and the Device's page says to turn progress sync off. In KOReader, open a book, open **Progress sync** from the tools menu, and turn off **Automatically keep documents in sync**.

Reading time Shisho estimated from progress sync on this Device is replaced by the plugin's measured reading sessions wherever they cover the same time in the same file, including sessions from [history you send](#send-your-existing-reading-history), so the time isn't counted twice.

### Needs Login

Regenerating the Device's password, or deleting the Device, marks the server **Needs login** in the plugin's menu. Everything you read stays queued on the e-reader until you choose **Sign in again** under the server, and then arrives with nothing lost. Signing in again also updates the OPDS catalog entry with the new password.

## Books Shisho Doesn't Recognize

The plugin can bring in a copy Shisho doesn't [recognize](#which-books-sync), such as one edited elsewhere. When no server you're signed in to recognizes a book you read, the plugin sends each of them its reading history anyway: its reading sessions, status, Rating, and place, with what KOReader knows of it, such as its title, authors, and identifiers. Each server holds that history, counting it toward nothing yet, and lists the book under **Unrecognized Books** on the KOReader Device's page.

For each book, the page suggests books from your libraries, those with a matching identifier, such as an ISBN, first, then those whose title and author match. Suggestions and search cover only the books the Device [reaches](./users-and-permissions.md#which-books), and never audiobooks. A link is yours alone: another user with an identical copy links their own.

- **Link** links the copy to the file you choose, from a suggestion or a search. Everything held for it is added at once: its reading sessions, its status, its Rating, and its place. [History](#send-your-existing-reading-history) you sent for it fills in only what Shisho has none of. A dismissed copy's Read-throughs move to the book, combined with any the book already has for the same pass through it. From then on, the copy syncs like any other book.
- **Unlink**, on a linked book, undoes a link made to the wrong book, after you confirm. The copy stops syncing with that book on all your Devices and is listed to link again. What the link already added stays, so delete any wrong [reading sessions](./reading-stats.md#calendar) or Read-throughs, and change the book's status, Rating, or place, by hand.
- **Dismiss** sets the copy aside under **Dismissed**, such as a book you haven't added to your library yet. Its reading history shows on [Reading History](./reading-tracking.md#reading-history-page) as **Unlinked** Read-throughs, which count in [Reading Stats](./reading-stats.md), combined with any you [imported](./importing-reading-history.md) for the same pass through the book. History with pages but no status makes no Read-through, so its reading sessions show only in Reading Stats. The reading sessions and status KOReader sends for it later land on its Read-throughs. Its place waits for a link. To link it later, **Restore** it first. **Dismiss all**, above the list, does the same for every book still to link, after you confirm.
- **Restore**, on a dismissed book, lists it to link again, such as once you've added the book. Its Read-throughs stay on Reading History, and what KOReader sends for it from then on is held until you link or dismiss it.
- **Delete history**, on a dismissed book, deletes the reading history held for the copy, its Read-throughs on Reading History included (except one you also imported, which stays), and the reading sessions KOReader sends for it later are dropped. Use it for a book from another server's library that shouldn't be kept on this one. KOReader keeps its own record on the e-reader: to bring the history back, **Restore** the book, then choose [Send reading history again](#send-your-existing-reading-history) in the plugin's menu.

A linked copy keeps the reading sessions, status, and Rating of any other book, but its place syncs as a percentage only, since its file isn't the one in your library. KOReader's built-in progress sync gets no place for it. To sync your exact place, download the book again from Shisho.

If the file a copy is linked to is later deleted, or falls outside your libraries or the books the Device reaches, the copy is listed to link again, and its reading sessions from then on are held for it.

With [several servers](#several-servers):

- A book is listed only when none of your servers recognizes it, and only once every enabled server has answered. A server marked [Needs login](#needs-login) hasn't answered, so such books wait for you to sign in to it again.
- Linking a book on one server removes it from the others' lists at the plugin's next sync, along with the reading history they held for it, so you link it once. A server where you dismissed it keeps its Read-throughs on Reading History. To link the same copy on a second server, download the book from that server instead.

## Browse Over OPDS

The KOReader plugin adds the catalog for you when it signs in, and **Add to OPDS catalog** under the server adds it again. To add it by hand instead, open **OPDS catalog** from the top menu's search tab, add a catalog with the plus button, and enter the **OPDS URL**, **Username**, and **Password** from the Device's page. The [OPDS Catalog](./opds.md) page covers what the catalog offers.

## Turn On Progress Sync

Progress sync is KOReader's built-in way to sync your place, for when you don't use the plugin. Don't use both for one Device: once the Device syncs through the plugin, Shisho ignores progress sync from it.

KOReader shows its **Progress sync** menu only with a book open, so open any book, then open the tools menu and select **Progress sync**. You set this up once: the settings apply to every book in KOReader.

1. Choose **Custom sync server** and enter the **Custom sync server** URL from the Device's page.
2. Choose **Register / Login**, enter your Shisho username and the Device's password, and tap **Login**. **Register** does not work here, because the Device is your account.
3. Turn on **Automatically keep documents in sync**, which is off by default. [Automatic Sync and Battery](#automatic-sync-and-battery) covers its battery cost and what happens if you leave it off.
4. Keep **Document matching method** on **Binary**, KOReader's default. Shisho does not support **Filename** matching.

### Automatic Sync and Battery

With automatic sync on, KOReader pulls your position when a book opens and when the device wakes, and pushes it when a book closes and when the device sleeps. **Periodically sync every # pages**, below it in the menu, also pushes while you read. On an e-reader where KOReader manages Wi-Fi, such as a Kobo, KOReader turns Wi-Fi on to pull when a book opens or the device wakes, and to push before the device sleeps, which uses more battery than leaving sync off. KOReader enables automatic sync only when **Settings > Network > Action when Wi-Fi is off** is set to **Turn on**. A push KOReader can't send, because Wi-Fi is off or out of range, waits until KOReader next connects with a book open.

KOReader doesn't tell Shisho when you read, so Shisho dates each position when the push arrives. A book you start or finish offline is dated the day KOReader next pushes it. Until then, the Shisho reader and your other devices still have your old place.

You can leave automatic sync off to save battery. KOReader then pushes only when you choose **Push progress from this device now** in the **Progress sync** menu, and it sends only the open book's position. A Read-through can then start or end on the day you pushed rather than the day you read. To correct those dates, use **Edit dates** in [Reading History](./reading-tracking.md#reading-history).

Regenerating the Device's password stops the old one working for sync as well as OPDS. Log in again in KOReader with the new one.

## Which Books Sync

This applies to the plugin and to progress sync alike. KOReader identifies a book by a hash of the file's bytes, so a book syncs when its file is one Shisho produced or holds:

- **Downloaded from Shisho**, over OPDS or from the web interface, individually or in a bulk download. A copy keeps syncing after you edit the book's metadata, without downloading it again.
- **Copied over by hand**, as long as it is an unmodified copy of the file in your library.

A book in a library you can't access, or one the Device doesn't [reach](./users-and-permissions.md#which-books), syncs as if Shisho didn't have it.

A copy that differs from those by even one byte does not sync, such as one edited elsewhere, unless you [link it](#books-shisho-doesnt-recognize) with the plugin. KOReader also remembers a book's hash, so a file replaced in place on the device keeps reporting the hash of the copy it replaced. Delete the book and its metadata from KOReader, then download it again.

## Moving Between Readers with Progress Sync

With the plugin, see [Your Place](#your-place) instead. KOReader ignores a position it pushed itself, so pulling on the same device leaves you where you are, and KOReader says the latest progress is coming from this device.

KOReader offers to jump to a position saved anywhere else, and names where it came from: **Shisho web reader** for the Shisho reader, or the name of the other KOReader or Kobo Device. Under **Sync behavior** in the **Progress sync** menu, **Sync to a newer state** and **Sync to an older state** set whether it asks first: on **Prompt** KOReader asks before jumping, and on **Auto** it jumps. [Moving Between Readers](./reading-tracking.md#moving-between-readers) covers what carries for each format.

## Finishing a Book

With the plugin, marking a book finished in KOReader marks it **Read**; see [Statuses and Ratings](#statuses-and-ratings). With either, pushing a position 99% or more through a book marks it **Read**, since the last pages are usually back matter. In continuous view KOReader reports the top of the screen, so the last screen of a very short book can stay below 99%; use **Mark as read** in Shisho for those. A [Reference](./reading-tracking.md#reference-books) book is never marked read either way. Going back before that point in KOReader soon after undoes the finish, as it does in the [Shisho reader](./reading-tracking.md#starting-and-finishing-automatically).

## Troubleshooting

### Login Fails

KOReader shows the message from Shisho. Check that the username is your Shisho username and the password is the **Device password** of a KOReader Device, not your account password or the password of another type of Device. If you regenerated the Device password, log in with the new one. A deactivated user, or a role without Books Read, cannot log in.

### The Plugin Says the Pairing Code Is Wrong or Has Expired

The code was mistyped, has expired, or was replaced. A code lasts 30 minutes, and clicking **Pair** or **Download Plugin** on the Device's page replaces the code before it. Check that the code you entered is the one the Device's page shows now, without the countdown having run out. If it isn't, click **KOReader asking for a pairing code?** on the Device's page, then **Pair**, and enter the new code. Only a KOReader Device's code signs the plugin in.

### Reading Time Doesn't Sync

The plugin reads your reading time from KOReader's statistics, so check that **Enabled** under **Tools > Reading statistics** is on. Your place syncs either way. A server marked **Needs login** in the plugin's menu gets nothing until you sign in to it again; what you read in the meantime stays queued.

### KOReader Says "No Progress Found"

Either Shisho has no position yet for that file, or it doesn't recognize the file; see [Which Books Sync](#which-books-sync). Shisho logs each hash it doesn't recognize, under **koreader document not recognized**, at the info level. To see which book it was, turn on **Send document metadata** under **Progress sync** in KOReader: a push then logs the title too.
