# Annotations outlive their File and relink on their own only to identical text

Status: accepted

## Context and decision

A Highlight and its note are often the only record of what someone thought of a passage, and they can't be made again the way a deleted File can be scanned again. Files get deleted for ordinary reasons: a library reorganized on disk, a better copy replacing a worse one, a Book removed by mistake. An audiobook Bookmark is deleted with its File today.

When a File is deleted, its Highlights, and its Bookmarks that have a note, become **Unlinked Annotations**. Each keeps its text or its page or moment, note, color, chapter, and the Book's title and authors, and stays until the user links it to a File or deletes it. A Bookmark with no note goes with its File, since a bare place in a File that's gone means nothing. Losing a File is not deleting its Annotations, though: such a Bookmark is kept out of sight rather than deleted, and an edit or a new Annotation that a reader made offline and sends after its File is gone becomes an Unlinked Annotation, if it has text or a note. Unlinked Annotations are listed on the Annotations page with Files suggested for them; linking places each by its text (ADR 0042), or by its page or moment, and lists any whose passage can't be found.

Shisho links them on its own only to a new File whose content is identical to the one they were made in, and only when exactly one such File is in a library the user can reach:

- **For a Reflowable File, identical means the same text in the same order**, not the same bytes, so a copy whose metadata was rewritten still counts. Parts Shisho rewrites, such as the table of contents in a Generated File, are left out.
- **For a File without text**, such as a comic, a PDF, or an audiobook, it means the same content in full, every page or Track in order.
- **A fingerprint that came out empty, or that couldn't be worked out, never matches.**

This decides which File they belong to, not where in it: matching text can still be split into parts differently, so relinked Annotations are placed by their text and context (ADR 0042). The fingerprint is worked out when a File is scanned, since by the time a Scan deletes a File it may already be gone from disk. The check runs both when Annotations unlink and when a File is added. Anything less is a suggestion the user accepts or rejects.

## Considered options

- **Delete them with the File**, as audiobook Bookmarks were. Rejected: a reorganized library would silently lose years of notes.
- **Link to a matching Book on its own**, by title and authors. Rejected for the reason ADR 0034 takes from ADR 0017: titles and authors are ambiguous across editions and works.
- **Compare a Reflowable File's bytes rather than its text.** Rejected: a copy that only had its metadata rewritten, which is what most reorganizations produce, would never relink.

## Consequences

- A library reorganized on disk, where a Scan deletes a File and imports the same book as a new one, gets its Annotations back with no action from the user.
- Existing Files get their fingerprints in the background after the upgrade.
- Unlinked Annotations are never shared (ADR 0044).
- The same identical-content test can relink Unlinked Read-throughs left by a deleted Book; that change amends ADR 0034 and the glossary when it is made.
- Deleting a File no longer deletes an audiobook Bookmark that has a note.
