# Annotations are shared per Book, to view only

Status: accepted

## Context and decision

Annotations are private to the user who made them. People sharing a household want to point each other at passages ("read these parts yourself"), so a user can share them, but nothing should leave their account without a deliberate choice.

An **Annotation Share** grants one user's Annotations in one **Book**, those made before it and after, to one named user. The recipient sees them in the reader of the File they were made in and on the Book's page, marked with who made them, and can jump to them and hide one person's Annotations in a Book, but can't change, reply to, or copy them. It covers every File of the Book, audiobook Bookmarks included. Like a List Share, it never grants library access: a recipient sees shared Annotations only while they can reach the Book's library, and a Share Link to the Book doesn't count. Unlinked Annotations are never shared.

## Considered options

- **Share each Annotation on its own.** Rejected: choosing an audience for every Highlight is tedious and easy to forget halfway through a book.
- **Share everything with a person**, with a per-Book opt-out. Rejected: one setting would quietly share the notes in every book, including the ones the user never meant to show.
- **Permission levels like a List Share's.** Rejected: an Annotation is one person's take on a passage, so there is nothing for an editor to do, and comments are a feature of their own.

## Consequences

- Only readers that can show who made an Annotation receive other people's: the web, the Shisho app, and later the Pocket reader. KOReader and a Kobo would show them as the user's own, so they send and receive only the user's.
- A recipient isn't notified. The Book appears under **Shared with me** on their Annotations page, and the reader mentions new shared Annotations the first time they open the Book after.
- The sharer's shared Annotations pause while the sharer is deactivated, as Share Links do, and are hidden while the recipient can't reach the Book's library; both come back with the access. Deleting the sharer deletes their Annotations and Annotation Shares, and deleting the recipient deletes the Annotation Shares made to them.
- Readers that keep copies, such as the Shisho app offline, are told to drop shared Annotations once they stop being visible: on revoking, deactivation, lost library access, a File moving to another Book, or an Annotation becoming unlinked. An install that is offline drops them when it next syncs.
- When a File moves to another Book, its Annotations follow it and are shared as that Book is. The old Book's Annotation Shares don't travel. A user who shares a Book shares whatever of theirs is in it, so a File someone else moves into that Book is shared too.
