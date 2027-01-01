# eReader Browser

The eReader Browser is a lightweight, server-rendered interface for downloading books from simple e-ink web browsers, such as the ones on Kobo and Kindle devices. It uses minimal HTML and no JavaScript.

## Setup

### 1. Add a Device

Open the user menu and select **Devices**. Click **Connect Device**, choose **A Kindle's browser** or, for any other e-reader, **Another e-reader's browser**, keep or change the name, and click **Continue**. Shisho shows the setup steps, the same ones as under **Setup** on the Device's page. A Kobo that already syncs with [Kobo Sync](./kobo-sync.md) can use its existing Kobo Device. The type decides what the browser delivers, so pick the one that matches the hardware. See [Devices](./users-and-permissions.md#devices) for types, Device passwords, which books a Device reaches, and Delivery Rules.

### 2. Generate the Setup URL

In the setup steps, or under **Setup > eReader browser** on the Device's page, click **Get Setup URL**. Shisho displays a short URL such as:

```text
https://your-server/e/abc123
```

The short URL is reusable for 30 minutes, until you get another one for the same Device. Opening it redirects to a full URL under `/ereader/key/...` that contains the Device's password. Expiration of the short URL does not expire the full URL. The Device's page also shows the full URL, for an e-reader where typing it is easier than following a redirect.

### 3. Bookmark the Full URL

:::warning
The redirected full URL contains the Device's password. Treat it like your account password. Do not share it, publish it, include it in screenshots, or bookmark it on a device you do not control. Deleting the Device revokes the URL and cannot be undone. If access may be needed later, keep the Device and protect its URL instead.
:::

Open the short URL in the eReader's browser. After the redirect, bookmark the resulting full `/ereader/key/...` URL.

### How Long the URL Works

The full URL keeps working only while all of these hold. The same rules apply to a [Kobo Sync](./kobo-sync.md) URL.

- The Device still appears under **Devices**, and its password has not been regenerated. Deleting the Device, an administrator revoking it, or regenerating its password revokes the URL permanently.
- The Device owner's account is active. A [deactivated](./users-and-permissions.md#deactivate-users) owner's URL returns an unauthorized response.
- The owner's role has Books Read. Without it, the URL returns a forbidden response, and it works again once Books Read is restored.

The short setup URL refuses to redirect in the same cases.

## Features

The browser provides:

- A list of the libraries the Device [reaches](./users-and-permissions.md#which-books) that have something the Device's rules deliver.
- Per-library **All Books**, **Series**, **Authors**, and **Search** pages.
- Books the Device's [Delivery Rules](./users-and-permissions.md#delivery-rules-of-a-device) deliver something from. Books, series, and authors with nothing to deliver are left out of the lists.
- A filter by the file type each book is sent as, when a page's books are sent as more than one.
- Book details and a download for each file the rules deliver, in the file type they deliver it as.
- The user's saved per-library [sort](./browsing-search-bulk-actions.md#gallery-sort) on **All Books**, author, and search results. Series books follow series-number order.
- An optional cover toggle.

Supplement files are not offered as book downloads. See [Supplement Files](./supplement-files.md).

## Downloads

What a book's page offers comes from the Device's [Delivery Rules](./users-and-permissions.md#delivery-rules-of-a-device), never from the browser. A new Kobo or Kindle Device follows its type's [preset](./users-and-permissions.md#device-types), and a Browser Device follows your default rules. The first download of some formats shows no progress or size on the device; see [First Downloads](./supported-formats.md#first-downloads).

When the browser looks like a Kindle or a Kobo but the Device has another type, every page shows a banner saying so. Change the Device's type on its page to match; the banner never changes what is offered.

Covers are off by default. Leave them off on slow devices or networks to reduce page size and image requests.

### On a Kindle

A Kindle's browser downloads only MOBI and AZW3, and refuses EPUB, PDF, and everything else, so use a **Kindle** Device. Its [preset](./users-and-permissions.md#device-types) offers each book's AZW3 or MOBI files, or converts its EPUB, KePub, or CBZ to AZW3. Books with none of these, such as a book with only a PDF, are left out of the lists. Some Kindles refuse AZW3 downloads; if yours does, customize the Device's rules to put MOBI first. A book that has no MOBI file still arrives as AZW3. A Kindle saves each download under a name made from the file's ID, so downloading a book again after editing it replaces the copy on the Kindle and keeps your reading position.

Fire tablets browse with Silk and have apps for other formats, so give one a **Browser** Device.

To use it, follow [Setup](#setup) in the Kindle's web browser and bookmark the full URL there. A downloaded book appears in the Kindle's library.

## Troubleshooting

### The Short URL Expired

**Symptom:** Opening `/e/...` no longer redirects to the eReader Browser.

**Likely cause:** The 30-minute setup window expired.

**Verify:** Try the bookmarked full `/ereader/key/...` URL, if one was saved.

**Fix:** Keep using a valid full bookmark, or click **Get Setup URL** on the Device's page for another short URL.

### The Bookmark Stops Working

**Symptom:** A previously working bookmark returns an unauthorized or forbidden response.

**Likely cause:** The bookmark is incomplete, the Device was deleted or revoked, its password was regenerated, the owner was deactivated, or the owner's role lost Books Read. See [How Long the URL Works](#how-long-the-url-works).

**Verify:** Confirm that the bookmark contains the complete `/ereader/key/...` path and that the password in it matches the **Device password** on the Device's page. Ask an administrator to check the owner's account status and role under **Administration > Users**.

**Fix:** If the password changed, replace the bookmark with the new URL. If the Device was deleted, add it again and replace the bookmark. A deleted Device's password cannot be restored. If the role lost Books Read, an administrator can add it back under **Administration > Users** by selecting the role on the **Roles** tab. See [Custom Roles](./users-and-permissions.md#custom-roles). A deactivated owner cannot be reactivated from the web interface, so add a device under an active account instead, or see [Deactivate Users](./users-and-permissions.md#deactivate-users).

### The Page Does Not Load Through a Proxy

**Symptom:** The main web interface works, but the setup URL, eReader pages, covers, or downloads do not.

**Likely cause:** The proxy does not forward both eReader route families or the device cannot trust the external hostname.

**Verify:** Confirm that `/e/` and `/ereader/` both reach Shisho with their complete paths, and that the eReader can resolve the hostname and trust its certificate.

**Fix:** Forward `/e/` for setup URLs and `/ereader/` for the full browser, covers, and downloads. See [Deployment and Maintenance](./deployment-and-maintenance.md) and [Troubleshooting](./troubleshooting.md).

### Books or Libraries Are Missing

**Symptom:** The browser opens, but an expected library or book is absent, or a saved book, cover, or download link returns **not found**.

**Likely cause:** The Device's **Which books** setting leaves it out, its Delivery Rules have no rule for the book's file types, the owning user lacks library access, a file-type filter is active, the expected file is a supplement, or the book is an [audiobook of several files](./supported-formats.md#audiobooks-of-several-files) that would download as a zip, which the browser is never offered. A book or file the Device doesn't reach, or in a library the user cannot access, returns **not found**.

**Verify:** Check **Which books** and **Delivery Rules** under **Advanced**, and the type on the Device's page and the user's library access, clear the filter, and confirm the book has a main file.

**Fix:** Change [which books the Device reaches](./users-and-permissions.md#which-books) or [Delivery Rules](./users-and-permissions.md#delivery-rules-of-a-device), grant the intended [library access](./users-and-permissions.md#library-access), or select a matching main-file type. Supplements are not offered.
