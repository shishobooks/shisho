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
4. Choose **Authenticate**. **Sign Up** doesn't work here, because the Device is your account. The reader says the server syncs progress only, which is expected: Shisho syncs your place, not reading stats or clippings.
5. Under **What to Sync**, leave **Bookmarks** off. **Reading Stats** and **Clippings** stay off on their own.
6. Under **Sync Options**, set **Document Matching** to **Binary** and confirm. **Filename**, the default, doesn't match books to Shisho.

**Server Type** changes nothing you'd notice with Shisho today: **KOSync** syncs the same way. **CrossPoint** also asks Shisho about extras it doesn't offer yet, such as bookmarks, and carries on without them.

### When It Syncs

To sync by hand, open a book's menu and choose **Sync Progress** on CrossPoint or **Sync Book** on CrossInk. On CrossInk, **File Transfer > Sync Books** syncs every book on the reader with a saved place, including books read offline.

**Sync Behavior** decides which place wins. **Smart Sync**, the default, takes whichever is further along, the reader's or Shisho's, without asking. **Ask Every Time** on CrossPoint, or **Ask on Conflicts** on CrossInk, offers **Apply remote progress** or **Upload local progress** when they differ.

**Sync On Sleep** sends your place when the reader sleeps, but only when it is further along than Shisho's, and on CrossInk only when a book page is showing. It never moves the reader to a place saved elsewhere: sync by hand for that.

So to keep a place you went back to, set **Sync Behavior** to **Ask Every Time** or **Ask on Conflicts**, sync by hand, and choose **Upload local progress**. Otherwise the next sync moves the reader forward again. Under **Smart Sync**, CrossInk's **Sync Books** can also send a further-along place from a book you haven't opened in a while, undoing a move back you made on another device.

A sync that can't reach Shisho changes nothing. Sync again once the reader is back online.

### What Syncs

| | CrossPoint 2.1.0 | CrossInk 2.1.0 |
|---|---|---|
| **Your place in an EPUB** | Moves between readers. Each reader lays out pages its own way, so it opens at or near the same passage. | The same |
| **When you read** | Dated when the sync reaches Shisho, not when you read | The same |
| **Reading time** | Estimated from the time between two syncs of a book, as [Reading Time From Devices](./reading-tracking.md#reading-time-from-devices) explains | The same |
| **Finishing a book** | Syncing a place 99% or more through a book marks it **Read**, as [KOReader's](./koreader.md#finishing-a-book) does | The same |
| **Statuses, ratings, bookmarks, and highlights** | Not synced | Not synced |

Each reader counts its own pages, so its percentage can differ from Shisho's at the same spot.

Shisho keeps the place that reached it last, whatever its percentage. A reader that syncs a place from earlier in the day after you've read further elsewhere moves every reader back to it. Sync when you stop reading, before picking up another device.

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

**Verify:** Check the book's files in Shisho, and the Device's **Which books** and **Delivery Rules** on its page.

**Fix:** Change **Which books**. For a comic, add a CBZ rule under **Delivery Rules**. PDFs and audiobooks can't be sent. See [Delivery Rules](./supported-formats.md#delivery-rules).
