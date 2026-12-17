# OPDS Catalog

Shisho provides an OPDS 1.2 catalog for browsing and downloading books from compatible reading apps.

## Catalog URL

Use this root catalog URL:

```text
https://your-server/opds/v1/catalog
```

Feeds list the books the [Delivery Rules](./supported-formats.md#delivery-rules) deliver something from, and each book offers one download link per file the rules pick, in the file type they send it as. Signed in with your account password, the catalog follows your own default rules; signed in as a [Device](#sign-in-as-a-device), it follows that Device's rules. To get CBZs as EPUB or EPUBs as KePub in a reading app, change your default under **Preferences > Delivery Rules**, which also decides the web app's download button, or give the reading app its own Device. The first download of some formats shows no progress or size in the reading app; see [First Downloads](./supported-formats.md#first-downloads).

## Authentication and Access

OPDS uses HTTP Basic Authentication with your Shisho username and one of two passwords:

- **Your account password**, the one used for the web interface. The catalog follows your default Delivery Rules and shows every library you can access.
- **A Device password**, from an **OPDS app** Device. The catalog follows that Device's Delivery Rules and [which books it reaches](./users-and-permissions.md#which-books). See [Sign In as a Device](#sign-in-as-a-device).

Use HTTPS whenever the catalog is reachable outside a trusted local network.

The user's role needs Books Read. Without it, every catalog feed, cover, and download returns `403 Forbidden`.

OPDS remembers a successful sign-in with the account password for up to a minute, so a change to the user's role or library access, or deactivating the user, can take that long to reach a connected client. A Device sign-in is checked on every request.

### Sign In as a Device

Give each reading app its own Device so it gets its own Delivery Rules and books, for example comics only in Panels and every EPUB in Thorium. For KOReader, add a [KOReader Device](./koreader.md) instead, which also syncs its reading position.

1. Open the user menu, select **Devices**, and click **Connect Device**. Choose **A reading app on a phone or tablet**, keep or change the name, and click **Continue**.
2. Copy the **OPDS URL**, **Username**, and **Password** from the setup steps. They are also under **Setup > OPDS** on the Device's page.
3. In the reading app, add an OPDS catalog with that URL, your username, and the Device's password.

Click **Next** in Shisho to wait for the app. The screen switches to **Connected!** on the app's first request. If it never does, **Not working?** opens [Troubleshooting](#troubleshooting).

A new OPDS app Device follows your default Delivery Rules until you change its rules on its page; see [Devices](./users-and-permissions.md#delivery-rules-of-a-device). A Device set to one library or list shows only the books it reaches, in every feed.

## Catalog Structure

The root catalog leads to:

- Each library you can access, with **All Books**, **Series**, **Authors**, and search.
- **Currently Reading**: the books you're [reading](./reading-tracking.md#reading-status), most recently started first, paused ones last.
- **To Read**: your [To Read](./reading-tracking.md#to-read) queue, in order.
- **Lists**: the [lists](./lists.md) you own or that are shared with you, each with its own search.

An entry with nothing to download is left out. There are no genre, tag, or recently added feeds.

## Search and Sort

Search inside a library covers that library's books, and search inside a list covers only that list's books. Either search matches book titles, subtitles, book and file paths, authors, narrators, and series. Author, narrator, and series aliases are searchable. It does not search genres, tags, or descriptions.

The **All Books**, author, and search book feeds use the authenticated user's [saved sort](./browsing-search-bulk-actions.md#gallery-sort) for that library. Books within a series follow series-number order. Books in a list follow the list's default sort.

## Client Compatibility

Shisho includes tested compatibility behavior for KOReader. Other OPDS 1.2 clients may work, but client support for authentication, search, multiple acquisition links, and file types varies. Consult the client's documentation when adding the catalog.

### KOReader

Add a **KOReader** Device and follow the [KOReader](./koreader.md) page, which covers the catalog and syncing your reading position.

KOReader can't play audiobooks, so a [KOReader Device](./users-and-permissions.md#device-types) never receives them. Signed in with your account password or an OPDS app Device's password instead, KOReader lists audiobooks with nothing to download.

## Troubleshooting

### Repeated Login Prompts or 401 Responses

**Symptom:** The root catalog opens, but a sub-feed or download prompts again or returns `401 Unauthorized`.

**Likely cause:** The reverse proxy dropped the `Authorization` header or generated an incorrect scheme. An HTTP-to-HTTPS redirect can make an OPDS client drop Basic Auth.

**Verify:** Confirm that `/opds/` reaches Shisho without a redirect and that generated links use the external HTTPS scheme.

**Fix:** Forward `/opds/`, preserve `Authorization` and the public `Host`, and pass the original scheme with `X-Forwarded-Proto: https`. Shisho trusts forwarded headers only from private-network direct peers, so the proxy's connection to Shisho must meet the [forwarded-header trust rules](./deployment-and-maintenance.md#https-and-reverse-proxies). OPDS also honors `X-Forwarded-Prefix` from a trusted peer when a proxy strips a catalog URL prefix; this does not make a path-prefixed deployment of the web interface supported. See [Troubleshooting](./troubleshooting.md) for other proxy symptoms.

### Missing Libraries or Books

**Symptom:** A library or expected book is absent from the catalog.

**Likely cause:** The account lacks library access, the [Delivery Rules](./supported-formats.md#delivery-rules) the catalog follows have no rule for the book's main file types, a Device's **Which books** setting leaves the book out, the file is a supplement, or the book is an audiobook and the reading app signs in as a [KOReader Device](#koreader). A file can also be absent while its book is listed, when the rules deliver another of the book's file types, or when it is an [audiobook of several files](./supported-formats.md#audiobooks-of-several-files) that would download as a zip, which OPDS apps are never offered.

**Verify:** Check the user's library access. Signed in with the account password, compare the book's main-file types with the rules under **Preferences > Delivery Rules**; signed in as a Device, check **Delivery Rules** and **Which books** under **Advanced** on the Device's page.

**Fix:** Grant the intended [library access](./users-and-permissions.md), add or reorder a rule for the required file type, or change which books the Device reaches. The web app's **Download as** menu offers every file type regardless of the rules. Supplements do not appear as acquisitions. See [Libraries, Scanning, and File Organization](./libraries.md) and [Supplement Files](./supplement-files.md).
