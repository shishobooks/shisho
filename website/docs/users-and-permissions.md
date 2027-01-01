# Users and Permissions

Shisho combines role permissions with a per-user library access list. Both checks must allow an action.

Open **Administration > Users** to manage accounts on its **Users** tab and roles on its **Roles** tab. Access to this page and its actions depends on the current user's Users permissions.

## Built-In Roles

Shisho creates four system roles with these default permissions:

| Role | Default Permissions |
|------|---------------------|
| **admin** | Read and Write for Libraries, Books, Series, People, Users, Jobs, Config, and Shares, and Write for Uploads |
| **librarian** | Everything an editor can do, plus Write for Uploads |
| **editor** | Read and Write for Libraries, Books, Series, and People |
| **viewer** | Read for Books, Series, and People |

System roles cannot be renamed or deleted, but an administrator can edit their descriptions and permission selections.

:::caution[Role Changes Affect Every Assigned User]
Changing a role can grant or remove access for every user assigned to it. Review the role's user assignments and the complete permission matrix before saving, especially when changing a built-in role.
:::

Permissions are available as Read and Write operations for these resources:

- Libraries
- Books
- Series
- People
- Users
- Jobs
- Config
- Shares
- Uploads, which has only Write

Write permissions permit the create, edit, or delete operations associated with that resource. Read access does not imply Write access.

Some library data is edited under a broader resource than its name suggests:

- Genres, tags, and publishers are edited with Books Write, along with book and file metadata, covers, chapters, review status, Identify, rescans, merges, file moves, and deletion.
- Series are edited with Series Write.
- People (authors and narrators) are edited with People Write.
- Library rescans create jobs, so they require Jobs Read and Jobs Write. A job that covers every library (**Trigger Scan** on **Administration > Jobs**, **Enrich books** after installing a metadata plugin, and **Recompute now** on **Administration > Review Criteria**) also requires access to every library. Viewing jobs and their logs requires Jobs Read.
- Bulk downloads also create jobs, but they need Books Read and access to the files' libraries instead of Jobs permissions. See [Bulk Download Permissions](./browsing-search-bulk-actions.md#bulk-download-permissions).

Some reads follow the data they return rather than the page that shows it:

- A list's books need Books Read, like other book data. See [Lists](./lists.md#permissions) for what lists allow without role permissions.
- Global search results follow the permission for each result type. See [Search](./browsing-search-bulk-actions.md#search).
- The review criteria can be read with Books Read, for the **Needs review** badge on book pages, or with Config Read, for **Administration > Review Criteria**. Changing them requires Config Write.
- The plugin order can be read with Books Read, for manual identification, or with Config Read, for **Administration > Plugins**. Changing it requires Config Write. See [Plugins](./plugins/overview.md#open-the-plugin-manager) for the plugin manager's other permissions.

Share Links are managed with Shares permissions. Granting Shares Write lets a user expose books to people outside your server, so review [Sharing](./sharing.md) before adding it to a role. The server checks only Shares permissions and library access, not Books Read, so removing Books Read from a role does not stop it from creating links. The **Share** button itself is on the book page, which needs Books Read.

Uploads Write lets a user [upload books](./uploading-books.md) from the browser into the libraries they can access. It doesn't let them see anyone else's uploads.

The server log under **Administration > Logs** requires Config Read.

## What a Read-Only Role Sees

A user whose role has Read but not Write for a resource does not see the controls that would change it, and the server rejects those requests anyway. Each control follows the resource its request needs, not the page it appears on: a role with Books Write but not Series Write sees the edit controls on book, genre, tag, and publisher pages and not on series pages.

Reading, listening, downloading, and **Add to list** stay available. Lists use their own sharing roles; see [Lists](./lists.md#permissions). Downloading several books at once also needs the [bulk download permissions](./browsing-search-bulk-actions.md#bulk-download-permissions).

## What a Role Sees Without Read Permissions

Shisho hides pages and links that a role cannot read, rather than showing an error. Opening such a page by its address shows **Access Denied**.

- **Books Read.** Library pages, book and file pages, and search are unavailable. The [OPDS Catalog](./opds.md), [Kobo Sync](./kobo-sync.md), and [eReader Browser](./ereader-browser.md) refuse the user too. The home page opens **Lists**, where a list's books are hidden. See [Lists](./lists.md#permissions).
- **Series Read** or **People Read.** Series, or authors and narrators, have no pages, links, or search results. The edit dialogs suggest no existing ones, but you can still type a name.
- **Libraries Read.** Library settings and **Administration > Libraries** are unavailable. Users still see the names of the libraries in their [library access](#library-access) list, never their folders. A role with Users Write can list libraries without Libraries Read, so it can assign library access when creating or editing a user.
- **Users Read.** **Administration > Users** is unavailable. [List sharing](./lists.md#sharing) still works.
- **Jobs Read.** **Administration > Jobs** is unavailable, and so are the library rescan button and **Recompute now** on **Administration > Review Criteria**, which also need Jobs Write.
- **Config Read.** The server settings, Server Stats, review criteria, sharing, plugin, cache, and log pages are unavailable, and the sidebar never says when a newer Shisho release is out.

With Books Read, the home page opens the user's default library, which each user can choose under **Library** in **Preferences** once they can access two or more libraries. A user with no library they can open goes to **Administration > Libraries** when they have Libraries Read and access to every library, and otherwise sees a page asking them to request access from their server admin; give them [library access](#library-access) and the home page opens that library on their next visit.

## Custom Roles

On the **Roles** tab of **Administration > Users**, select **Add Role** to create a named role with a custom permission matrix. Give it an optional **Description** that says what it allows, so whoever adds a user or creates an Invite Link knows which role to pick. Select an existing role there to edit it. Non-system roles can also be renamed or deleted, but you must reassign every user before deleting an assigned role.

A user has one role. Assign the narrowest permissions needed for that person's work.

## Library Access

Role permissions and library access intersect:

1. The assigned role must grant the required resource operation.
2. The user must also have access to the library containing the requested data.

For example, a user with Books Write but access to only one library can edit books only in that library. Library access does not add permissions that the role lacks.

Removing a user's access to a library also stops every [Share Link](./sharing.md#when-a-link-stops-working) they created for a book in it. The links work again if the access is restored.

When creating or editing a user, choose one of these options under **Library Access**:

- **Access to all libraries** grants access to every current library and automatically includes libraries created in the future.
- Clear **Access to all libraries**, then use **Select Libraries** to grant only the selected current libraries. Future libraries are not added automatically.

## Account Requirements

User accounts follow these requirements:

- Username is required and must contain 3 to 50 characters. It can hold letters and numbers in any language, plus `.`, `_`, `-`, and `@`, but no spaces or other symbols.
- Password is required and must contain at least 8 characters, and at most 72 bytes. Most letters take one byte, but accented letters and emoji take two to four each.
- Email is optional.
- Usernames and email addresses must be unique without regard to letter case.

The initial setup screen creates the first user with the built-in admin role, then continues into [Setup](./getting-started.md#set-up-shisho). That admin starts with the [Getting Started](#getting-started) pill in the top nav.

## Add Users

Open **Administration > Users** and select **Add User**. It offers two ways to add someone:

- **Invite link**, the default: you choose the role and library access, and Shisho gives you a link. The person opens it and chooses their own username, password, and optional email. See [Invite Links](#invite-links).
- **Set a password**: you create the account yourself, including its password, and pass the details on.

Both forms warn when **Access to all libraries** is cleared and no library is selected. Such a user can sign in but sees no books until you give them access to a library.

### Invite Links

An Invite Link adds one user. To create one:

1. Under **Add User**, keep **Invite link** selected.
2. Select a role and configure **Library Access**.
3. Choose how long the link works under **Link expires after**: 1, 7, or 30 days. The default is 7 days.

:::warning[Anyone With the Link Can Create the Account]
Until it's used, an invite link works like a password: whoever opens it first gets an account with the role and library access you chose. Send it only to the person it's for.
:::

4. Select **Create invite link**, then copy the link.

Shisho never sends the link. Pass it on however you like, such as by text or chat. The link uses the address you have Shisho open at, so create it from an address the other person can reach, not `localhost`.

Pending invites are listed at the top of the **Users** tab, where you can copy a link again or revoke it. An invite works once. It also stops working when it expires, or when the user who created it is deleted, deactivated, or loses Users Write.

### Set a Password

1. Under **Add User**, select **Set a password**.
2. Enter the account information. **Require password reset on first login** is selected by default, so the password you choose is temporary. Clear it to let them keep that password.
3. Select a role and configure **Library Access**.
4. Select **Create User**.

Shisho then shows the address you're using Shisho at and the new username. Give them those and the password you set. They can sign in on the web or in the [Shisho app](./shisho-app.md), and if you required a reset, choose their new password in either. If you reach Shisho at an address other devices can't use, such as `localhost`, send the address they should use instead.

## Edit Users

Select a username on the **Users** list to edit its username, optional email, role, and library access.

## Password Changes and Forced Resets

Any signed-in user can open the user menu, select **Preferences**, and use **Change Password** under **Password**. A normal self-service change requires the current password.

A user with Users Write permission can open another account under **Administration > Users**, select **Reset Password**, and optionally select **Require user to reset password on next login**. A user marked for forced reset must choose a new password before continuing in Shisho, whether they sign in on the web or in the [Shisho app](./shisho-app.md#sign-in).

## Getting Started

Getting Started is each user's short list of first steps, behind the **Getting Started** pill in the top nav. Each step ticks itself off once what it asks for exists, however it was done. A user sees only the steps their role allows:

| Step | Shown to roles with | Done when |
|------|---------------------|-----------|
| **Set up your first library** | Libraries Write | Any library exists |
| **Add metadata plugins** | Config Write, once a library exists | An installed plugin provides a metadata enricher |
| **Invite someone** | Users Write | Another active user exists or an [Invite Link](#invite-links) is pending |
| **Connect a reading device** | Books Read | The user has a [Device](#devices) |
| **Add a book to To Read** | Books Read, once they have access to a library | The user's To Read holds a book, or held one they then started |
| **Start reading something** | Books Read, once they have access to a library | The user has a place saved in any book, or any [reading history](./reading-tracking.md) |
| **Import your reading history** | Books Read | The user has applied an [import from Goodreads, StoryGraph, or Audible](./importing-reading-history.md) |

The panel opens on its own the first time a user added with **Add User** signs in. **Dismiss this list** hides the pill, and **Getting Started** in the user menu brings it back.

### Show Getting Started

A user with Users Write can open an account under **Administration > Users** and select **Show Getting Started**. It brings the list back for that user, clears their **Not for me** choices, and opens the panel on their next visit. The admin never sees which of the user's steps are done.

## Devices

A Device is one reading app on one piece of hardware, such as Kobo's own reader on a Kobo Libra, KOReader on that same Kobo, or the web browser on a Kindle. [Kobo Sync](./kobo-sync.md), [KOReader](./koreader.md), [CrossPoint and CrossInk](./crosspoint.md), the [eReader Browser](./ereader-browser.md), the [OPDS Catalog](./opds.md#sign-in-as-a-device), and the [Shisho app](./shisho-app.md) sign in as a Device. Any signed-in user can manage their own Devices from the user menu under **Devices**, with no role permission.

**Connect Device** on that page asks what you read on and shows the setup steps for that way of connecting. A Device's password, which books it reaches, and its Delivery Rules are under **Advanced** on its page.

Set a device up from Shisho opened at the address your devices use, not `localhost` or another address only the server's own machine reaches. The setup steps warn when the page is open at such an address, because the URLs they give would not work on the device.

### Device Types

**Connect Device** picks the type from what you read on: **A Kobo** adds a Kobo Device, **KOReader** a KOReader Device (on any hardware, a Kobo included), **CrossPoint** a CrossPoint Device, **CrossInk** a CrossInk Device, **A Kindle's browser** a Kindle Device, **A reading app on a phone or tablet** an OPDS app Device, and **Another e-reader's browser** a Browser Device. The type decides how the Device connects, which file types it can receive, and the [Delivery Rules](#delivery-rules-of-a-device) it starts with:

| Type | Connects through | Can receive | Starts with |
|------|------------------|-------------|-------------|
| **Kobo** | Kobo sync and the eReader browser | KePub, EPUB | Its preset: KePub as KePub, then EPUB as KePub, then CBZ as KePub, then AZW3 as KePub, then MOBI as KePub |
| **Kindle** | eReader browser | AZW3, MOBI | Its preset: AZW3 as AZW3, then MOBI as MOBI, then EPUB as AZW3, then KePub as AZW3, then CBZ as AZW3 |
| **KOReader** | The [KOReader plugin](./koreader.md#install-the-koreader-plugin), OPDS, and KOReader's progress sync | Any file type except audiobooks (M4B and MP3), since KOReader can't play them | Your default Delivery Rules |
| **CrossPoint** and **CrossInk** | OPDS and the firmware's sync server, for [CrossPoint and CrossInk](./crosspoint.md) | EPUB | Its preset: EPUB as EPUB, then KePub as EPUB, then AZW3 as EPUB, then MOBI as EPUB |
| **OPDS app** | OPDS, for other reading apps such as Thorium, Panels, etc. | Any file type | Your default Delivery Rules |
| **Browser** | eReader browser, for any other e-reader's web browser | Any file type | Your default Delivery Rules |

A **Shisho app** Device isn't added here: the [Shisho app](./shisho-app.md#sign-in) adds one the first time it signs in. It reaches every library you can access, receives each file as it is with no Delivery Rules, and has no password to show or regenerate.

A Device's password works only in the ways its type connects; a Browser Device's password in a Kobo sync URL, for example, is refused. The Device's page shows setup steps for each way it connects under **Setup**.

**Change Type** on a Device's page switches its type and keeps its password and which books it reaches. The ways it connects change to the new type's, and its Delivery Rules go back to what the new type starts with, so a custom list is discarded. Switching between CrossPoint and CrossInk, which open the same files, keeps the Delivery Rules.

### Device Password

Each Device has one password, which it signs in with however it connects and which is also part of its URLs. It is 16 lowercase letters with no `l`, `i`, or `o`, so it can be typed on an e-ink keyboard. Shisho accepts it only exactly as shown: no spaces, hyphens, or capital letters. The Device's page shows it as **Device password** under **Advanced**.

:::warning[Regenerating a Device Password]
**Regenerate** on a Device's page replaces its password immediately, and cannot be undone. Every Kobo sync URL and eReader browser bookmark with the old password stops working, KOReader's progress sync, OPDS, and the KOReader plugin stop signing in with it, and any unexpired setup URL stops redirecting. Set the Device up again with the new password, everywhere it connects. Regenerate when a password may have leaked; delete the Device when the hardware is lost for good.
:::

Treat the Device password, and every URL that contains it, like your account password.

### Which Books

**Advanced > Which books** on a Device's page decides which books it reaches, however it connects:

| Choice | Books |
|--------|-------|
| **All Books** | Books in every library the Device's owner can access |
| **Library** | Books in one library the owner can access |
| **List** | Books on one list the owner owns or that is shared with them, in libraries the owner can access |

A list shared with you can hold books from libraries you cannot access; the Device does not reach those books. If the chosen library or list is deleted, or the list stops being shared with you, the Device reaches no books until you choose another. A change here applies on the Device's next request, without changing anything on the device itself.

### Delivery Rules of a Device

Each Device has its own [Delivery Rules](./supported-formats.md#delivery-rules), which decide what its eReader browser and OPDS catalog offer and what [Kobo Sync](./kobo-sync.md#what-syncs) sends. Under **Advanced > Delivery Rules** on its page, choose one:

- **My default**: your default rules from **Preferences > Delivery Rules**, without any rule that delivers a file type the Device can't receive. A later edit to your default reaches the Device too. A Kindle following a default that has no rule delivering AZW3 or MOBI receives nothing, and its page says so.
- **Kobo preset**, **Kindle preset**, **CrossPoint preset**, or **CrossInk preset**: the type's preset from the table above, for the types that have one. A Shisho release that changes a preset changes it for every Device following it.
- **Custom**: the Device's own list, which starts as a copy of what it followed. It needs at least one rule, and a rule can only deliver a file type the Device can receive, so a Kindle can't have a rule that sends EPUB, though one can send EPUB as AZW3. Choosing **My default** or the preset again discards the list.

Under the rules, the Device's page previews how many of the books it reaches the Device receives, and how many it receives nothing of. For a Kobo, Shisho asks before saving a change that switches books on it between KePub and EPUB; see [Kobo Sync](./kobo-sync.md#moving-to-a-different-edition).

To check one book, open the **Devices** tab on its page, which shows what each of your Devices receives of it, or why it receives nothing. A Shisho app Device that's signed out isn't listed.

### Delete a Device

Deleting a Device under **Devices** cannot be undone. The Device stops working immediately, however it connects, and Shisho forgets what it has synced to the Device. To use the hardware again, add a new Device and set it up again. For a Shisho app Device, sign in from the app again instead: it gets a new Device, which takes over the old one's reading history.

### Manage Every User's Devices

A user with Users Read can open **Administration > Devices** to see every user's Devices and when each was last used. The list never shows Device passwords, so an administrator cannot sign in as another user's Device. A user with Users Write can **Revoke** a Device, which deletes it as above, for example to cut off a lost device for someone.

## Deactivate Users

:::warning[Verify the Account Before Deactivation]
Deactivation immediately prevents that user from logging in. An [OPDS](./opds.md) client that signed in during the last minute may keep working for up to a minute, because OPDS remembers a successful sign-in for that long. It does not delete the account, but the web interface has no control to reactivate it. You cannot deactivate your own account.
:::

A user with Users Write permission can select another active account and choose **Deactivate User**. The account and its historical records remain stored.

Deactivation also stops every [Share Link](./sharing.md#when-a-link-stops-working) the user created. The links stay listed in each book's Share dialog, where anyone with Shares Write can revoke or delete them. It disables the user's [Devices](#devices) too, so their [Kobo Sync](./kobo-sync.md#how-long-the-url-works) and [eReader Browser](./ereader-browser.md#how-long-the-url-works) URLs stop working.

## Sessions

Shisho uses one server-wide session duration with a fixed default of 30 days. There is no per-user duration or remember-me setting. Administrators can change the global `SESSION_DURATION_DAYS` setting; existing tokens remain governed by how they were issued. See [Configuration](./configuration.md#authentication).

The [OPDS Catalog](./opds.md) also supports HTTP Basic Auth for clients that do not use Shisho's browser session. OPDS requires Books Read, and catalog contents follow the user's library access.
