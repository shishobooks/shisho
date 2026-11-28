# Public Demo

The Public Demo at [demo.shishobooks.com](https://demo.shishobooks.com) is a read-only Shisho instance with a small library of freely redistributable ebooks, audiobooks, and comics. Use it to see what a deployed Shisho looks like before you install anything. When you are ready to run your own, continue to [Getting Started](./getting-started.md).

## Sign In

Every visitor shares one account:

| Field | Value |
|-------|-------|
| Username | `demo` |
| Password | `shishodemo` |

The sign-in page pre-fills both fields; select **Sign in**. The demo runs on a small server that suspends when nobody is using it, so the first page load after a quiet period can take a few seconds.

## What Works

- Browse the library by series, author, genre, tag, and publisher, and search books, series, people, genres, tags, and publishers from the header.
- Read EPUB, KePub, MOBI, AZW3, CBZ, and PDF files in the in-app readers and listen to M4B audiobooks with the player. See [Reading and Playback](./reading-and-playback.md).
- See [Reading Stats](./reading-stats.md) and [Reading History](./reading-tracking.md#reading-history-page) for the `demo` account's sample reading, including a few books still underway. Its dates move forward every day, so the history always runs up to the last day or two.
- Change the gallery size, default sort, and reader preferences. The demo keeps them in your browser, so they do not affect other visitors.

## What Is Disabled

The demo runs with [Demo Mode](./configuration.md#demo-mode) on, which rejects every change on the server, so nothing you do can affect the library or the next visitor. The sign-in page and a banner across the app and readers identify it. The shared `demo` account has the Viewer role, so most editing controls are hidden, as they are for any [read-only role](./users-and-permissions.md#what-a-read-only-role-sees). The demo also hides download buttons, administration, and security settings, and the list **Share** dialog shows a notice instead of its user picker. Most remaining controls that would make a change show **This action is unavailable in the demo.**

- Editing books, files, metadata, series, and lists, including cover uploads, rescans, and deletion.
- Sharing a list with other users.
- Tracking reading: the reading status, rating, and history controls on a book's page, on Reading History, and in a day's sessions on Reading Stats, the **To Read** checkbox in **Add to list**, **Copy to To Read** on a list, and reordering To Read are visible but disabled. The readers don't remember your place or [track your reading](./reading-tracking.md#reading-in-shisho), so a book always opens at the start, or where the sample reading left off.
- Downloading files: the download controls for files, supplements, and whole books are hidden, and direct links to an unmodified file, a conversion such as KePub, or a bulk download are also blocked.
- Administration: libraries, users, roles, plugins, and security settings.
- Integrations: [OPDS](./opds.md), [Kobo Sync](./kobo-sync.md), the [eReader Browser](./ereader-browser.md), and [Share Links](./sharing.md) are not available.
- Account changes such as the password and server-side preferences.

## About the Library

The demo library contains only works that may be freely redistributed: openly licensed books and public-domain texts, recordings, and comics. Each book's description ends with its credit and license, and the full credits, sources, and modifications are listed in [`CORPUS.md`](https://github.com/shishobooks/demo-corpus/blob/master/CORPUS.md) in the `shishobooks/demo-corpus` repository. The reading history on the `demo` account is sample data, not anyone's real reading.

## Next Steps

- [Getting Started](./getting-started.md) walks through the first deployment with Docker Compose.
- [Supported Formats](./supported-formats.md) lists what Shisho can import, read, and generate.
