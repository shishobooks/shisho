# CrossPoint and CrossInk

[CrossPoint](https://github.com/crosspoint-reader/crosspoint-reader) and [CrossInk](https://github.com/uxjulia/CrossInk) are reading firmware for pocket e-readers such as the Xteink X4 and EEGOREAD A4. Both download books from Shisho over OPDS and sync your place with the Shisho reader, the Shisho app, KOReader, and each other. This page covers CrossPoint 2.1.0 and CrossInk 2.1.0.

## Add a Device

Choose **Connect Device** under **Devices** in the user menu, then **CrossPoint** or **CrossInk**, whichever the reader runs. One Device covers both downloading and syncing, but the firmware keeps them in separate settings, so you enter the same username and Device password twice: once for the OPDS server and once for the sync server. The Device's page shows both, with the steps for its firmware.

Add one Device for each reader. Each one's place then shows under its own name when another reader picks it up. If you switch a reader to the other firmware, click **Change Type** on its Device's page and choose the new one. It keeps its password and Delivery Rules.

A CrossPoint or CrossInk Device receives EPUB only, the one format these readers open. KePub, AZW3, and MOBI books are converted to EPUB. Comics aren't sent, because converted to EPUB they are far larger than these readers handle well, but you can add a CBZ rule under the Device's **Delivery Rules** to send them anyway. PDFs and audiobooks can't be sent.

Regenerating the Device password stops the old one working in both places. Enter the new one in the OPDS server and the sync server settings.

## Download Books

Each firmware keeps its OPDS servers in a different menu. Enter the fields in the order the reader shows them; each one saves when you confirm it. The Device's page shows when the OPDS Browser last connected.

### On CrossPoint

1. Go to **Settings > Connectivity > OPDS Servers** and choose **Add Server**.
2. Enter a **Server Name**, such as Shisho, then the **OPDS Server URL** from the Device's page, your Shisho username, and the Device's password.
3. On the Home screen, open **OPDS Browser**, choose the server if it asks, and download a book.

### On CrossInk

1. Go to **Settings > System > OPDS Servers** and choose **Add Server**.
2. Enter a **Server Name**, such as Shisho, then the **OPDS Server URL** from the Device's page, your Shisho username, and the Device's password. The other fields can stay as they are.
3. From the Home screen, go to **File Transfer > OPDS Browser**, choose the server if it asks, and download a book.

A book syncs only when its copy came from Shisho, over OPDS or from the web interface, or is an unmodified copy of the file in your library.

## Sync Your Place

The Device's page shows when the sync server last signed in, so you can see that **Authenticate** worked.

### On CrossPoint

1. Go to **Settings > Connectivity > CrossPoint Sync**.
2. Enter your Shisho username, the Device's password, and the **Sync Server URL** from the Device's page.
3. Leave **Server Type** on **CrossPoint**.
4. Set **Document Matching** to **Binary**. **Filename**, the default, doesn't match books to Shisho.
5. Leave **Sync Clippings** off. Shisho doesn't sync clippings, and with it on, your place doesn't sync at all.
6. Choose **Authenticate**. **Sign Up** doesn't work here, because the Device is your account.

### On CrossInk

1. Go to **Settings > System > Sync Server**.
2. Enter your Shisho username, the Device's password, and the **Sync Server URL** from the Device's page. Enter these before the settings below, since changing them later turns **Sync on Sleep** off.
3. Leave **Server Type** on **CrossPoint**.
4. Skip **Authenticate** for now: it comes last, once the settings below are set.
5. Under **What to Sync**, turn on **Reading Stats** to send the reading time the reader measures and the books you mark finished, as [Reading Stats on CrossInk](#reading-stats-on-crossink) explains. It also needs **Track Reading Stats** on, under **Settings > System > Reading Stats**. Leave **Bookmarks** and **Clippings** off: Shisho doesn't sync them, and with **Clippings** on, the reader stops sending reading stats.
6. Under **Sync Options**, set **Document Matching** to **Binary** and confirm. **Filename**, the default, doesn't match books to Shisho.
7. Go back to **Authenticate** and choose it. **Sign Up** doesn't work here, because the Device is your account.

**Server Type** works with Shisho set to either **CrossPoint** or **KOSync**.

### When It Syncs

To sync by hand, open a book's menu and choose **Sync Progress** on CrossPoint or **Sync Book** on CrossInk. On CrossInk, **File Transfer > Sync Books** syncs every book on the reader with a saved place, including books read offline.

**Sync Behavior** decides which place wins. **Smart Sync**, the default, takes whichever is further along, the reader's or Shisho's, without asking. **Ask Every Time** on CrossPoint, or **Ask on Conflicts** on CrossInk, offers **Apply remote progress** or **Upload local progress** when they differ.

**Sync On Sleep** sends your place when the reader sleeps, but only when it is further along than Shisho's, and on CrossInk only when a book page is showing. It never moves the reader to a place saved elsewhere: sync by hand for that.

So to keep a place you went back to, set **Sync Behavior** to **Ask Every Time** or **Ask on Conflicts**, sync by hand, and choose **Upload local progress**. Otherwise the next sync moves the reader forward again. Under **Smart Sync**, CrossInk's **Sync Books** can also send a further-along place from a book you haven't opened in a while, undoing a move back you made on another device.

A sync that can't reach Shisho changes nothing. Sync again once the reader is back online.

### What Syncs

| | CrossPoint 2.1.0, and CrossInk 2.1.0 with Reading Stats off | CrossInk 2.1.0 with Reading Stats on |
|---|---|---|
| **Your place in an EPUB** | Moves between readers. Each reader lays out pages its own way, so it opens at or near the same passage. | The same |
| **Reading time** | Estimated from the time between two syncs of a book at most an hour apart, as [Reading Time From Devices](./reading-tracking.md#reading-time-from-devices) explains | Measured by the reader, session by session |
| **When you read** | Dated when the sync reaches Shisho, not when you read | Dated when you read, offline too |
| **Finishing a book** | Syncing a place 99% or more through a book marks it **Read**, as [KOReader's](./koreader.md#finishing-a-book) does | The same, and **Mark as Finished** on the reader marks it **Read** on the day the reader gives |
| **Marking a book not finished** | Not synced | **Mark as Unfinished** makes a book marked **Read** a reread, as choosing **Reading** in [KOReader](./koreader.md#statuses-and-ratings) does |
| **Statuses, ratings, bookmarks, clippings, and highlights** | Not synced | Not synced |

Each reader counts its own pages, so its percentage can differ from Shisho's at the same spot.

Shisho keeps the place that reached it last, whatever its percentage. A reader that syncs a place from earlier in the day after you've read further elsewhere moves every reader back to it. Sync when you stop reading, before picking up another device.

### Reading Stats on CrossInk

With **Reading Stats** on, CrossInk sends the sessions it measured, as [Reading Time From Devices](./reading-tracking.md#reading-time-from-devices) describes, and Shisho records them in place of its estimates for that book. Sessions reach Shisho with **Sync Book**, with **Sync Reading Stats** under **File Transfer > Sync Server**, or a few at a time with **Sync on Sleep**. Shisho counts only the sessions the reader sends, so time it doesn't record as a session, such as a visit too short to count, is missing rather than estimated, and a book's total in Shisho can be lower than on the reader. The first sync also sends sessions the reader measured before you added the Device and hasn't sent to another server. Shisho records those too, but only ones measured while **Document Matching** was **Binary**, since it can't tell which book the others are of.

**Mark as Finished** in the reader's settings for a book marks it **Read** in Shisho at the next sync, ending on the day the reader dated the finish, without moving your place. It finishes only a book Shisho has seen not finished on this reader, so a book already marked finished before its first sync with Reading Stats on stays as it is in Shisho: mark it **Read** there instead. **Mark as Unfinished** on a book Shisho has marked **Read** starts a reread from the day of the next sync, as choosing **Reading** in KOReader does, and your finished Read-through stays in your history. On a book with any other status in Shisho, it changes nothing.

## Troubleshooting

### Authentication Fails

**Symptom:** **Authenticate**, or a download from the OPDS server, says the username or password is wrong.

**Likely cause:** The password isn't this Device's password, the Device password was regenerated, or **Sign Up** was used instead of **Authenticate**.

**Verify:** Compare the password in both settings with the one on the Device's page. OPDS also takes your account password and other Devices' passwords, with their Delivery Rules, so a catalog that works doesn't prove the password is this Device's.

**Fix:** Enter this Device's current password in both places and choose **Authenticate**.

### The Reader Says "No Remote Progress Found"

**Symptom:** Syncing a book finds nothing, even after another reader synced it.

**Likely cause:** **Document Matching** is on **Filename**, the copy didn't come from Shisho or was changed, or no reader has synced that book yet.

**Verify:** Check **Document Matching** in the sync server settings. Shisho logs each book it doesn't recognize under **koreader document not recognized**, at the info level, and includes the title once the reader uploads its place.

**Fix:** Set **Document Matching** to **Binary**. For a copy from elsewhere, download the book again from Shisho. The new copy starts from Shisho's place, not the old copy's, so note where you are before you delete the old one.

### Reading Stats Say "Not Supported"

**Symptom:** On CrossInk, the sync server settings say **Requires CrossPoint Sync**, or **Reading Stats** shows **Not Supported** after a sync.

**Likely cause:** The reader signs in as a CrossPoint or KOReader Device, which syncs your place only, or it last checked the server before you changed the Device's type. With **Clippings** on, a sync that sends a clipping also makes the reader stop sending reading stats.

**Verify:** Check the Device's type on its page under **Devices**, and that **Clippings** is off under **What to Sync**.

**Fix:** Click **Change Type** on the Device's page and choose **CrossInk**, turn **Clippings** off, then choose **Authenticate** on the reader again.

### Reading Time From CrossInk Is Missing

**Symptom:** With **Reading Stats** on, a book's sessions don't show in Shisho.

**Likely cause:** The sessions haven't been sent yet, **Track Reading Stats** is off, the reader's clock was wrong when you read, or **Advanced > Which books** on the Device's page leaves the book out.

**Verify:** Check **Track Reading Stats** under **Settings > System > Reading Stats**, the reader's clock, and **Advanced > Which books** on the Device's page.

**Fix:** Choose **Sync Reading Stats** under **File Transfer > Sync Server** to send every waiting session. Sessions for a book **Which books** leaves out aren't kept, even once you change it, so change it before you read the book on the reader. Sessions dated by a clock a day or more ahead aren't recorded.

### The Reader Says "Could Not Sync Clippings"

**Symptom:** On CrossPoint, every sync fails with **Could Not Sync Clippings**, and your place doesn't sync.

**Likely cause:** **Sync Clippings** is on, which Shisho doesn't support.

**Verify:** Check **Sync Clippings** under **Settings > Connectivity > CrossPoint Sync**.

**Fix:** Turn **Sync Clippings** off under **Settings > Connectivity > CrossPoint Sync**.

### The Reader Offers to Jump to the Start

**Symptom:** With no place saved yet, CrossPoint offers remote progress at 0% instead of saying **No remote progress found**.

**Likely cause:** The reader signs in as a KOReader Device, not a CrossPoint or CrossInk Device.

**Verify:** Check the Device's type on its page under **Devices**.

**Fix:** Click **Change Type** on the Device's page and choose **CrossPoint** or **CrossInk**. Its password stays the same, but its **Delivery Rules** switch to the new type's preset, discarding any custom rules, so note them first if you want them back.

### A Book Isn't in the OPDS Browser

**Symptom:** A book in your library doesn't appear on the reader.

**Likely cause:** It has no EPUB, KePub, AZW3, or MOBI file, or the Device's **Which books** setting leaves it out.

**Verify:** Check the book's files in Shisho, and **Advanced > Which books** and **Advanced > Delivery Rules** on the Device's page.

**Fix:** Change **Which books**. For a comic, add a CBZ rule under **Delivery Rules**. PDFs and audiobooks can't be sent. See [Delivery Rules](./supported-formats.md#delivery-rules).
