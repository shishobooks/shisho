# Shisho keeps reading history offline on Pocket readers

Status: accepted

## Context and decision

Someone can read on a Pocket reader on the train, put it away before getting home, and expect to pick up at the same passage on a Kobo at bedtime. As with the KOReader plugin and Shisho app (ADRs 0016 and 0024), Shisho's own reader records Reading Positions, time spent reading, and explicit finishes as they happen and keeps them until they sync. Even a timestamped final Reading Position cannot tell Shisho which days someone read or how long they spent reading each day.

## Two ways to connect

A user can keep CrossPoint or CrossInk and connect it to Shisho, as they can keep KOReader's built-in sync without installing the KOReader plugin. Shisho can only record what that firmware reports. For example, CrossPoint can omit an entire visit when someone reads one page and goes straight to sleep. The server cannot reconstruct that time from a later position.

The rest of this decision describes Shisho's own reader. It pairs once per account for both downloads and sync (ADR 0011). It keeps pending activity separate by server and user and verifies the destination before replaying it. Users can read local copies offline. The software that renders a page also records its visits, so changing type size or accepting a place from another Device can redraw a page without reporting a new place. Until the user navigates, it keeps the passage they came to, even if the page starts earlier.

## When Shisho updates a downloaded Book

The Pocket reader can keep reading and syncing an older Generated File. As with KOReader (ADR 0014), Shisho remembers which File a delivered copy belongs to. As in the Shisho app (ADR 0022), a title or cover correction can appear with the next catalog sync without downloading the book again. The app normally downloads Original Files. The Pocket reader can use a Generated File and still display current catalog metadata.

Shisho keeps earlier copies' text maps available to the shared translator by File and exact copy fingerprint. This lets it resolve both ends of a Highlight against the copy where it was made, even after a replacement. In a different copy, the text and its context must match exactly once before a reader draws the Highlight (ADR 0042). The fallback for resuming a Book can be too imprecise for that.

Shisho can offer an updated copy at sync. The user can keep the current copy or accept the update. The old copy stays usable while the update downloads.

Knowing that two copies belong to the same File does not prove that a passage still exists in both. A change to the text can invalidate a locator even when the byte count stays the same. Distinguish a change to the reading content from a metadata-only rebuild.

Before replacing a copy with a saved Reading Position, look for the same passage in the new copy. If that fails, look for the nearest reliable place in the corresponding chapter, even if the chapter has moved. Then try the reader's relative position within that chapter and finally the percentage through the whole File. When two estimates are equally close, prefer the earlier one to avoid skipping text.

If the match is uncertain, warn the user before replacing the download and let them keep the current copy or accept the estimate. Either choice preserves the Read-through, including finished status, and all reading history. Unsent history stays associated with the copy on which it happened. Replacing the download records no page turn or new Reading Session.

## Getting home with the reader asleep

The Pocket reader syncs when going to sleep and checks for a newer place on waking and opening a Book. A failed upload on the train needs another chance after the user gets home, even if they leave the Pocket reader in their bag. On hardware that can wake itself, the user can let it wake quietly to retry, with increasing delays to conserve battery. Scheduled attempts stop when the battery is low or there is nothing left to send.

## When the Kobo gets there first

If the user reads on the Kobo before the Pocket reader gets online, the latest Reading Position by corrected time of reading wins, even if it is earlier in the File. By default, the reader asks before moving to a newer position and ignores older ones. The user can change each choice separately. Even with automatic jumps enabled, the reader asks first if the times tie, the match is uncertain, a local move is pending or the user navigated while waiting.

The Pocket reader records individual page visits so Shisho can group them into Reading Sessions as it does for KOReader. By default, visits under three seconds contribute nothing and longer visits count for up to 90 active seconds each. The reader lets the user adjust both limits. Reading backward or reading a single page before sleep counts too.

Shisho counts each visit once and splits its active time across the local days when it happened, even if the Pocket reader retries the upload or the Kobo's Reading Position wins.

## Sideloaded copies

The first account syncs ongoing activity for sideloaded copies by default. Ask before including each additional account and separately before sending history from before pairing.

Send history to participating accounts that recognize the copy or have it linked. Wait for all participating accounts to answer before reporting an Unrecognized book. Shisho can then hold its history until the user links it. Across unverified editions, carry only the percentage (ADR 0017).

## Finishing

Advancing past the last page of a main File infers a finish. Opening that page or passing a percentage threshold alone does nothing. Going back on the same reader within 15 minutes can undo an inferred finish (ADR 0013). It cannot undo an explicit **Mark as read**. A supplement cannot finish the main Book, and a Reference Book keeps time and place without an automatic Read-through.

A finish syncs both ways and keeps the day it happened. A delayed finish belongs to the Read-through active at that time, even if another Reading Position wins. Preserve later explicit choices and rereads. Opening a finished Book to look something up leaves it finished.
