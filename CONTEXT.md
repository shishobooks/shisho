# Shisho

Shisho is a self-hosted media library server for ebooks and audiobooks. It scans local files, enriches metadata via plugins, and provides a web UI for browsing and managing collections.

## Language

### Resources & Metadata

**Book**:
A logical work in the library, composed of one or more files.
_Avoid_: title, item

**File**:
A single media file (EPUB, KePub, MOBI, AZW3, M4B, MP3, CBZ, PDF, etc.) belonging to a book, or, for an audiobook, one or more **Tracks** played in order as one. MOBI is the older Kindle File Type and AZW3 the newer KF8 one.
_Avoid_: asset, media

**Track**:
One audio file on disk that is a piece of an audiobook **File**, such as one chapter or one CD track. A File's Tracks play in order as one audiobook, so a time in it counts from the start of its first Track. A single-file audiobook is a File of one Track. A Scan puts a Book's audio files of one File Type and the same narrators into one File, unless the user split that File into one per Track, combined Files, or reordered a File's Tracks themselves, which later Scans keep.
_Avoid_: part, segment, chapter (a chapter is a place to navigate to, and need not line up with a Track)

**File Type**:
The kind of a **File** (EPUB, KePub, MOBI, AZW3, CBZ, PDF, M4B, MP3, and so on), and equally the kind delivered after any **Conversion**. A KePub is a File named `.kepub.epub`, or `.kepub` as Calibre stores one; one converted from an EPUB or CBZ exists only as a delivery. An M4B is an audiobook File named `.m4b` or `.m4a` (ADR 0018); an MP3 is an audiobook File of `.mp3` **Tracks**. An audiobook split across several files is one File of several Tracks, not a File Type of its own (ADR 0035).
_Avoid_: format, file format, M4A (as a separate File Type)

**Reflowable**:
An ebook **File** whose text re-wraps to fit the screen (EPUB, KePub, MOBI, AZW3). Classified by **File Type**, so a fixed-layout EPUB is still reflowable. Positions within it are locations in the text, not page numbers.
_Avoid_: text book, ebook (ebook also includes page-based files)

**Page-based**:
An ebook **File** made of fixed pages (CBZ, PDF). Positions within it are page numbers.
_Avoid_: fixed-layout (that is an EPUB rendering mode, not this distinction)

**Printed page**:
The page number printed on a page of a **Page-based** File, which is what a **Table of contents page** refers to. It often differs from that page's number in the File, because covers, front matter, and unnumbered inserts take up pages too.
_Avoid_: book page, logical page

**Table of contents page**:
A page of a **Page-based** File that lists the book's chapters with their **Printed pages**, as printed in the book. "Table of contents" on its own means the reader's list of the File's chapters, never this page.
_Avoid_: contents page, table of contents (for the printed page)

**Page offset**:
How many pages a **Printed page** sits from the File's page that carries it: printed page + offset is that page's number counting from 1, where a two-page spread stored as one CBZ page counts as two numbers.
_Avoid_: shift, page delta

**Original File**:
A **File** exactly as it sits in the library on disk. The web app calls it the "unmodified file" (**Download unmodified file**), because "original" names the file an **Input Conversion** came from, as in "Delete originals after converting".
_Avoid_: source file, raw file

**Generated File**:
A **File** rebuilt at delivery time to carry Shisho's current metadata, possibly after a **Conversion**. It is the default download; the **Original File** is the alternative.
_Avoid_: converted file, processed file

**Library**:
A top-level organizational unit that scopes all resources. Each resource belongs to exactly one library.
_Avoid_: collection, shelf

**Series**:
A named sequence of books (e.g., "Harry Potter"). A book belongs to a given series at most once, at a **series number** that is either a single position or a contiguous range (when the book is an **omnibus**).
_Avoid_: sequence, collection

**Series Number**:
A book's position within a series. Usually a single number; for an **omnibus** it is a contiguous range with a start and an end (e.g., 1-3), where the start is also the value used to order the book within the series. For comic (CBZ) books it additionally carries a unit of volume or chapter.
_Avoid_: series index, position (as a separate term)

**Omnibus**:
A single book that collects a contiguous run of a series' entries, recorded as one series membership whose **series number** spans a range (e.g., 1-3), not one membership per entry. Omnibuses are ordered after the individually-numbered books of the series. Non-contiguous bundles (e.g. books 1, 2, 10) are a distinct, out-of-scope concept.
_Avoid_: bind-up, boxed set

**Person**:
An individual who participates in creating a book or narrating a file. A person can be an author (book-level) or narrator (file-level).
_Avoid_: creator, contributor

**Genre**:
A category classification for a book (e.g., "Science Fiction").

**Tag**:
A user-defined label for a book, more granular than genre.

**Publisher**:
A publishing entity associated with a file. Publishers form a hierarchy via an optional parent relationship — a publisher can have one parent and many children. An imprint, a division, and a conglomerate are all represented as publishers at different levels of the tree. A file references exactly one publisher (at any level of the hierarchy); ancestor publishers are derived by walking up the tree.
_Avoid_: imprint (as a separate concept — imprints are just publishers with a parent)

**Alias**:
An alternative name for a resource (series, person, genre, tag, or publisher) that resolves to the canonical resource during name-based lookups. Aliases are library-scoped and case-insensitive. A resource can have many aliases; each alias belongs to exactly one resource.
_Avoid_: synonym, alternate name, variant

**Primary Name**:
The canonical display name of a resource, shown in the UI and used as the authoritative label.
_Avoid_: canonical name, display name

**Preferred Cover**:
A per-file designation that prioritizes one file's cover over others in the same category (ebook or audiobook) when representing the book. At most one file per category per book can be preferred.
_Avoid_: primary cover, default cover, canonical cover

### Delivery

**Device**:
One reading app on one piece of hardware, however it connects to Shisho. A Kobo running both Kobo's own reader and KOReader is two Devices, while Kobo's reader syncing and also using the eReader browser is one Device with two connections. A Device belongs to one user, and its Device type (such as Kobo or Kindle) limits the File Types it can receive and supplies preset **Delivery Rules**. A **Shisho app** Device is the exception: its Device type sets no limit on File Types, it has no Delivery Rules, and it always covers every Library its user can access.
_Avoid_: client, connection, API key (the credential is part of the Device, not the Device itself)

**Pocket reader**:
A dedicated e-reader small enough to carry in a pocket, such as an EEGOREAD A4. For each account, a reading app such as Shisho, CrossPoint or CrossInk counts as one **Device** even when it connects separately to download Books and sync reading history.

**KOReader plugin**:
Shisho's add-on for KOReader. It signs into a Shisho server as a KOReader **Device**, and into several servers at once as a separate Device on each. It keeps that server's reading record: **Reading Positions**, **Reading Sessions** as KOReader timed them, Read-through outcomes, and **Ratings**. It holds them on the device while offline and sends them when it next connects. It replaces KOReader's built-in progress sync, which Shisho still accepts from a KOReader Device without the plugin.
_Avoid_: Shisho plugin, sync plugin (a plugin in Shisho runs on the server)

**Shisho app**:
Shisho's own app for phones and tablets. A user signs in with the same username and password as on the web, and an installation's first sign-in creates a **Device** of that user on that server. Signing in again takes that Device back once it signed out, or, after the app was deleted and installed again, when the app kept its credential, so the installation's reading history stays together. A sign-in while the Device is still signed in, as for a second account of the same user, creates another. One installation can be signed into several servers and accounts at once and switches between them, but never shows them as one combined library.
_Avoid_: mobile app, client, companion app

**Server Address**:
One of the addresses a **Shisho app** account reaches its server at, such as a home network address and one for away from home. An account has one or more, in order of preference, and uses the most preferred one that answers as the same server. Whichever is in use, it's the same account, with the same **Downloads** and unsent changes.
_Avoid_: URL, server URL, internal/external URL, connection

**Download**:
A copy of a **File** kept on a **Shisho app** installation so it can be read or listened to offline, kept until the user removes it, a rule they turned on removes it, or the File leaves the Libraries the user can access. Opening an ebook that isn't downloaded downloads it, since the reader needs the whole File, and that copy is a Download like any other; an audiobook streamed without downloading isn't one.
_Avoid_: offline copy

**Unrecognized book**:
A copy that no participating account recognizes or has linked, once all have answered. The **KOReader plugin** checks every signed-in server. Shisho’s **Pocket reader** checks only accounts that sync sideloaded copies. Each participating server holds the account’s reading history against the copy and lists it on the Device's page until the user links it to a **File**, which applies what was held. Dismissing it sets it aside, to restore or link later, and its **Read-throughs** appear as **Unlinked Read-throughs**, which take what arrives for it later and stay even if another server later links the copy; only its place stays held, for a link. Dismissing it also pairs its Read-throughs with the user's other Unlinked Read-throughs of the same book, such as a **History Import**'s, by the same rule that linking one to a **Book** does. Deleting a dismissed copy's reading history drops what was held, its Unlinked Read-throughs, and what comes later, except a Read-through that also holds a pass from elsewhere, which stays, no longer the copy's (ADRs 0017 and 0034).
_Avoid_: unknown book, orphan, unmatched copy

**Delivery Rules**:
An ordered list of rules, at most one per source **File Type**, each naming the File Type to deliver it as (itself, or another reachable through **Conversion**). A source File Type with no rule is not delivered. Among a book's **Files** in one category (ebook or audiobook), the File matching the earliest rule is delivered, along with any File tied with it on that rule.
_Avoid_: format preference, download preference, conversion settings

**Conversion**:
Delivering a **File** as a File Type other than its own, done at delivery time and never stored in the library. Conversions chain: a File Type reachable only through an intermediate one still counts as reachable.
_Avoid_: transcoding, export

**Input Conversion**:
A plugin turning a file into a new **File** during a **Scan**, or before the user reviews an **Upload**, of another File Type or the same one. Unlike a **Conversion**, its result is stored in the library once imported, beside the file it came from. That file stays unless an admin has Shisho delete originals once their new File is imported; the plugin itself never deletes one.
_Avoid_: conversion (alone)

**DRM-protected file**:
A file whose content a store or lender encrypted so that only apps it authorizes can open it. Shisho never imports one as a **File**, whatever its File Type, and never removes its DRM.
_Avoid_: locked file, encrypted file (a PDF protected only by a standard password is not DRM-protected)

### Workflows

**Scan**:
The process of discovering and importing files from the filesystem into a library, extracting embedded metadata and resolving resources by name.

**Upload**:
One user's batch of files sent from their browser, rather than placed on the server's disk for a **Scan** to find. Shisho proposes the **Books**, **Files**, and **Tracks** they would make, the user corrects that, and nothing joins a **Library** until the user adds it. A user who can edit Books also chooses for each one whether plugins fill in its metadata on their own or the user goes through **Identify**. A user has at most one Upload open at a time, and one that added something is kept as a record of who added what (ADR 0040).
_Avoid_: import (a Scan imports files, and a **History Import** brings in reading history), draft

**Identify**:
An interactive workflow where a user matches a book against an external source (via plugins) to enrich metadata.

The following terms describe how Identify assigns provenance (ADR 0006).

**Plugin Proposal**:
A metadata value or relationship collection suggested by a plugin during Identify. For identifiers it is the plugin's identifiers plus the File's own of every type the plugin didn't suggest (ADR 0041).

**Proposal Acceptance**:
When the user has not made an Explicit Clear, their final metadata result differs semantically from the current metadata and matches the Plugin Proposal. This remains a Proposal Acceptance if the user temporarily edited the proposal before restoring it, unless the final result is also a no-op against the current metadata.

**Metadata Provenance**:
The source responsible for establishing the current meaning of a metadata value or relationship. Under the Identify rules, a no-op preserves existing provenance, an Explicit Clear has manual provenance on the empty value, a Proposal Acceptance has plugin provenance, and any other changed nonempty result has manual provenance.

**Relationship Provenance**:
The provenance of a relationship collection as a whole. The Identify rules use Relationship Provenance for Authors, Genres, Tags, Narrators, and Series memberships. Identifiers additionally retain provenance for each entry.

**Explicit Clear**:
A user's deliberate removal of a metadata value or all entries in a relationship. The resulting absence is protected like a manual edit, so a later Scan leaves it empty; Refresh all metadata and Reset to file metadata can fill it (ADR 0027).

**Merge**:
Combining two resources of the same type into one, transferring all associations from the source to the target and deleting the source.

**Resync**:
Re-running the scan pipeline for an existing book or file, in one of three modes: scan (pick up new metadata without overwriting manual edits), refresh (re-scan as if new, re-enriching via plugins), or reset (clear all metadata including manual edits and re-scan from file metadata only, without plugins).
_Avoid_: rescan (in new code; some existing identifiers, comments, and docs/UI copy still say "Rescan")

**Sidecar**:
A `.metadata.json` file placed alongside a book or file that provides metadata overrides. Shisho rewrites it after every Scan and edit, so a Sidecar field that matches what is stored is only Shisho's copy; only a field that differs, such as one carried over from another library or edited on disk, outranks plugins (ADR 0027).

### Sharing

**List**:
A user-owned virtual collection of **Books** that may span libraries, either ordered (manual sequence) or unordered (automatic sort). A list never changes the filesystem and never grants library access; a viewer sees only the books in libraries they can already access.
_Avoid_: collection, shelf, playlist

**Share Link**:
An anonymous link that grants whoever holds it access to one **Book** and its **Files** without a Shisho account or library access. A share link is active, expired, or revoked. Only an active link resolves, and only while sharing is on and the link is not paused. An active link is paused while its creator is deactivated or cannot reach the book's library, and resolves again when that access returns. It may expire at a set time, and a book may have many share links at once. It is distinct from a **List Share**, which is a grant to a named user and requires login.
_Avoid_: public link, guest link, share (alone, which is ambiguous with list share)

**List Share**:
A grant of a **List** to a named user at a permission level (viewer, editor, manager). It never grants library access and requires the recipient to log in.
_Avoid_: share (alone)

**Annotation Share**:
A grant of one user's **Annotations** in one **Book**, those made before it and after, to one named user, who sees them, marked with who made them, but can't change them. The recipient sees them only while they can reach the Book's library, since it never grants library access, and can hide one person's Annotations in a Book. **Unlinked Annotations** are never shared. Revoking it hides them again.
_Avoid_: share (alone), shared highlights (an Annotation Share also covers Bookmarks)

### Accounts

**Invite Link**:
A single-use link an admin creates to add one user to the server. The admin fixes the new user's role and library access; whoever opens it chooses their own username, password, and email. It is pending until used, expires after a set time, and can be revoked while pending. It stops working if its creator is deleted, deactivated, or can no longer add users. Shisho never sends it; the admin passes it on however they like. It is distinct from a **Share Link**, which grants access to one Book without an account.
_Avoid_: invitation, signup link, registration link

**Getting Started**:
One user's short list of first steps in Shisho, shown until each is done or the user dismisses it. Which steps appear depends on what the user is allowed to do: an admin also sees setting up the server. A step counts as done when the thing it asks for exists, not when the user ticks it. A dismissed list can be brought back by the user, or by an admin for that user, though an admin never sees which steps are done.
_Avoid_: onboarding (as a term), checklist (alone), tour

### Reading

**Reading Status**:
Where one user stands with a **Book**: To Read, Currently Reading, Paused, Read, Did Not Finish, **Reference**, or none. It belongs to the Book, not a **File**, and is private to the user. Currently Reading, Paused, Read, and Did Not Finish describe the user's latest **Read-through**; Reference describes how the user uses the Book now, whatever its Read-throughs say.
_Avoid_: shelf, reading state

**Reference**:
A **Reading Status** a user chooses for a **Book** they dip into rather than read through, such as a cookbook, a textbook, or an anthology. A Reference Book never has a **Read-through** underway: time spent in it counts as **Reading Sessions** and its **Reading Positions** are kept, but it adds nothing finished or abandoned. The user sets and clears it by choosing a status; nothing inferred from reading or reported by Kobo or KOReader changes it. Its earlier Read-throughs stay as history.
_Avoid_: dip-in, lookup book, reference as a Book's metadata (it's each user's choice, not a property of the Book)

**Read-through**:
One pass a user makes through a **Book**, with the day it began if known and, once it ends, the day it ended and whether it was finished or abandoned. Rereading starts a new one; earlier ones stay as history. A Read-through still underway may be paused. It outlives its Book: when the Book is deleted, the Read-through becomes **unlinked**.
_Avoid_: read (as a noun), session, reading (alone)

**Unlinked Read-through**:
A **Read-through** that belongs to no **Book**, either because its Book was deleted or because the Book was never in Shisho, such as one recorded in another service before the user came to Shisho. It keeps a title, authors, and any identifiers it came with, still counts in **Reading Stats**, and stays until the user links it to a Book or deletes it. Shisho suggests Books to link it to but never links one on its own. Linking it to a Book that already has a Read-through for the same pass combines the two.
_Avoid_: detached, removed, orphaned

**To Read**:
One user's ordered queue of **Books** they intend to read. A book joins at the end, and the user can reorder it so the next books sit at the top. Being on it is not a **Read-through**.
_Avoid_: TBR, want to read, wishlist, Up Next

**Rating**:
One user's score for a **Book**, from a quarter star to five stars in quarter-star steps. It does not depend on **Reading Status**, so an abandoned book can be rated. Private to the user.
_Avoid_: review, score, favorite

**Page flow**:
How the reader lays out a **Page-based** File's pages: paginated, one page at a time, or scrolled, every page in one continuous column for comics made for vertical scrolling. One user chooses it per **Book**; until they do, the reader picks it from the shape of the pages.
_Avoid_: scroll mode, webtoon mode, layout

**Reading Direction**:
The order a **Page-based** File's pages run in: left to right, or right to left as most manga do. It belongs to the File. A reader may be set to ignore it, in which case every File's pages run left to right.
_Avoid_: manga mode, RTL mode

**Reading Position**:
Where one user is within one **File**: a location in the text for a **Reflowable** File, a page for a **Page-based** one, a time for an audiobook, along with how far through the File that is. It belongs to the File, so a Book's ebook and audiobook each keep their own. One from a linked **Unrecognized book** is only how far through, with no location (ADR 0017).
_Avoid_: progress (alone), bookmark, location

**Annotation**:
A **Bookmark** or a **Highlight**: something one user marked in one **File** to come back to. It belongs to the File it was made in, and every copy delivered of that File, such as a KePub made from an EPUB, shares it; another File of the same **Book**, such as a different edition, doesn't show it in the reader. It is private to the user unless they share the Book's Annotations through an **Annotation Share**. When its File is deleted, a Highlight, or a Bookmark with a note, becomes an **Unlinked Annotation**; a Bookmark with no note goes with the File, unless a note for it arrives later. Making, moving, or opening one in Shisho's readers, and syncing one, never moves the user's **Reading Position**, finishes a **Read-through**, or counts as reading time.
_Avoid_: mark, clipping (a clipping is what an export or another app's file holds, not what Shisho keeps), note (alone, which in the reader also means a footnote)

**Bookmark**:
An **Annotation** at one point in a **File**: a moment in an audiobook, a place in the text of a **Reflowable** File, or a page of a **Page-based** one, with an optional note. A File can have many, unlike its single **Reading Position**. A note with no text marked is a Bookmark.
_Avoid_: clip, marker, highlight (a highlight marks a passage, not a point)

**Highlight**:
An **Annotation** on a passage of text in a **Reflowable** File, from where it starts to where it ends, with a color and an optional note. It keeps the text it marks, so it still reads sensibly where the passage can no longer be found.
_Avoid_: quote, clipping, underline (a style some readers draw it in)

**Unlinked Annotation**:
An **Annotation** whose **File** was deleted. It keeps its text, or its page or moment, its note and color, its chapter, and its Book's title and authors, and stays until the user links it to a File or deletes it. Linking places it by its text, page, or moment, and one whose passage can't be found stays listed in that File without being drawn. Shisho links it on its own only to a File whose content is identical to the one it was made in (for a **Reflowable** File, the same text); otherwise it only suggests.
_Avoid_: orphaned highlight, detached annotation

**Reading Session**:
One stretch of time a user spent reading or listening to a **File**, from when it started to when it ended, and how far through the File it began and finished. Its time is how long the user actually spent, which can be less than the span when they paused within it or when the reader caps the time counted on one page. One from a **History Import** may know only the day it happened, not the time of day, and one whose book has no File in Shisho has no File. It belongs to at most one **Read-through**, normally the one underway at the time; time spent in a Book with none underway, such as looking something up in a finished one or a **Reference** one, still counts toward reading time.
_Avoid_: reading time, sitting, activity

**Pace**:
How fast one user got through a **File**: words per minute in an ebook, pages per hour in a comic or a PDF, or times real time in an audiobook. One rule decides which timed **Reading Sessions** count: once the user has five of a kind that moved forward, each of those counts unless it's far off their usual Pace, as a skip ahead or a File left open is. Every Session that counts shows its Pace, however short, and one that doesn't shows none. A **Read-through** and **Reading Stats** have the Pace of the Sessions in them that count.
_Avoid_: speed (alone, which is the player's setting), rate

**History Import**:
One user bringing their reading history from another service's export (Goodreads, StoryGraph, or Audible) into Shisho: **Read-throughs**, **Ratings**, **To Read**, and shelves as **Lists**, or from Audible, Read-throughs and the **Reading Sessions** spent listening. The user reviews every row and the **Book** it matched before anything is applied, and Shisho keeps a record of each applied import. Rows that match no Book become **Unlinked Read-throughs**. Importing the same history again adds only what isn't already there, including anything the user deleted since.
_Avoid_: sync, migration, onboarding import

### Stats

**Reading Stats**:
One user's summary of their own reading over a year or all time: **Read-throughs** finished and abandoned, time spent reading and listening, and how that time and those books break down. Private to the user; no one else, admins included, sees it.
_Avoid_: stats (alone), insights, dashboard

**Server Stats**:
An admin's summary of the server: what the libraries hold, how much disk it takes, and reading totals across all users that can't be traced to any one of them.
_Avoid_: stats (alone), admin dashboard, system info

### Deployment Modes

**Demo Mode**:
A server configuration that presents a prepared, immutable library for evaluation. Visitors sign in with a shared credential and can browse, search, read, and listen. Any request that would persist a change is rejected up front; nothing is accepted and later reset. Preferences kept only in the visitor's browser are allowed.
_Avoid_: read-only mode, sandbox, demo instance (that is the Public Demo)

**Public Demo**:
The publicly hosted Shisho instance at `demo.shishobooks.com`. It runs in Demo Mode, serves the Demo Corpus, and is signed into with one shared credential published alongside every link to it.

**Demo Corpus**:
The prepared set of legally redistributable Books, Files, covers, and the database that the Public Demo serves. It is authored deliberately, replaced only by redeployment, and never changed by visitors. Every work in it carries a recorded source, license basis, credit, and note of any modification.
_Avoid_: sample library, fixtures (those are test data)

## Relationships

- A **Library** contains many **Books**, **Series**, **Persons**, **Genres**, **Tags**, and **Publishers**
- A **Book** has one or more **Files**
- A **Book** has many **Genres**, **Tags**, **Authors** (persons), and **Series**
- A **Book** belongs to a given **Series** at most once, at a **series number** that is a single position or a contiguous range (an **omnibus**)
- A **File** has at most one **Publisher** and many **Narrators** (persons)
- An audiobook **File** has one or more **Tracks**, in order; a **Track** belongs to exactly one File
- A **Publisher** has at most one parent **Publisher** and many child **Publishers** (self-referential hierarchy)
- A user has many **Devices**; a **Device** belongs to exactly one user and may connect several ways
- A user has one set of default **Delivery Rules**, which follow Shisho's built-in rules until edited; a **Device** follows them, follows its Device type's preset, or has its own, except a **Shisho app** Device, which has none
- An admin creates many **Invite Links**; an **Invite Link** adds at most one user
- A **Book** has many **Share Links**; a **Share Link** belongs to exactly one **Book** and is created by one user
- A user has at most one **Annotation Share** per **Book** and recipient; an **Annotation Share** covers one user's **Annotations** in one Book
- An **Upload** belongs to one user, and its **Books** may go to several **Libraries**
- A user has at most one **Reading Status** and one **Rating** per **Book**, many **Read-throughs** per Book (at most one underway, and none underway while the Book is **Reference**), and one **To Read** queue
- A user has at most one **Reading Position** per **File**, and many **Annotations** per File (**Highlights** only in a **Reflowable** one)
- A **Read-through** belongs to at most one **Book**; one that belongs to none is an **Unlinked Read-through**
- A **Read-through** has many **Reading Sessions**, each on at most one **File**; a **Reading Session** belongs to at most one Read-through
- A **Resource** (series, person, genre, tag, publisher) has many **Aliases**
- An **Alias** belongs to exactly one resource and is unique within its resource type and library

## Example dialogue

> **Dev:** "A plugin returns genre 'Non-fiction' but the library already has 'Nonfiction'. What happens?"
> **Domain expert:** "If 'Non-fiction' is an **alias** of the 'Nonfiction' **genre**, the **scan** resolves it to the existing genre using the **alias**. The **primary name** 'Nonfiction' is what appears in the UI. If there's no alias match, a new genre is created."

> **Dev:** "What happens when I **merge** 'Sci-Fi' into 'Science Fiction'?"
> **Domain expert:** "All books move to 'Science Fiction', 'Sci-Fi' becomes an **alias** of 'Science Fiction', and the old genre is deleted. Any aliases 'Sci-Fi' had also transfer."

## Flagged ambiguities

- Older UI copy and the "Supported Formats" docs page say "format" where the domain term is **File Type**.
- The database table for persons is `persons`, but the URL path uses `people` and the Go package is `pkg/people`. The domain term is **Person**.
- "To Read" names both the queue and the **Reading Status** a Book has while on it (when no Read-through is underway). Say "on To Read" for the queue membership.
- **Publisher** is file-level metadata, not book-level. This differs from series/genre/tag/author which are book-level.
