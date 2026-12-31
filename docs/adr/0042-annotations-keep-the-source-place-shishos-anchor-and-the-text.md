# Annotations keep the source's place, Shisho's anchor, and the text they mark

Status: accepted

## Context and decision

**Annotations** reach Shisho from readers that each name a place their own way. The web reader and the Shisho app send EPUB CFIs, KOReader sends XPointers, and a Kobo sends a span with a character offset at each end. The Pocket reader firmware planned in #1194 will send its own source anchor, and the third-party firmware it bridges to (CrossPoint and CrossInk) sends XPointers. Some of them also identify the record by its place: CrossPoint derives a bookmark's id from its exact XPointer. Reading Positions keep one form and are translated for each reader (ADR 0026), because a position that lands a sentence early does no harm. A Highlight on the wrong sentence is misleading, and a Highlight whose source can no longer address it can't be edited or deleted from that reader.

So every Annotation keeps what applies to its File Type of these four things:

1. **Exactly what its source sent**, in the source's own form, with the copy it pointed into (a KePub's spans are not in the EPUB) and a fingerprint of that copy's content. A later edit or delete from that source matches this, never a translation of it. For a Page-based File this is the page, and for an audiobook the moment.
2. **Shisho's anchor**, in a Reflowable File: the start and, for a Highlight, the end as places in the File's text (`reflowable.Place`: spine item, code-point offset, and the ordinal of an element drawn without text, such as an image), worked out on the server when it arrives. It doesn't depend on page, font, or device. In a File Type the translator can't read yet, such as MOBI or AZW3 today, the anchor waits, and the Annotation goes back only to its source until it has one.
3. **The text it marks and some text on each side**, to find the passage again when the File's content changes. A range edit replaces the text and context along with the range.
4. **The chapter title and how far through the File it is**, for lists and as the last fallback.

Each reader receives the Annotation translated into its own form, with a confidence: exact, or estimated. Both ends of a Highlight must resolve, and translation handles ranges, not only points. A place is exact only against the same copy it was made in, as that copy's fingerprint of its exact content shows. In anything else, even a File with identical text whose chapters are split differently, a Highlight is placed by its text and context even when both ends resolve, since other words can sit at the same offsets. A Highlight is drawn only when it is placed exactly, or found again by its text and the text around it exactly once. Otherwise readers list it as a passage that can't be found, showing its text and note, and it is stored unchanged, so it draws again if the content comes back or a better match appears. Nothing is ever rewritten to a guessed place. A Bookmark may land on an estimated place, marked as approximate, since a point a little early does no harm.

Edits from readers that may be offline for days converge field by field:

- **The latest edit wins**, by when the edit was made, not when it arrived, for the note, the color, and a Highlight's range. A stale device replaying an old edit loses. An edit time later than its arrival is taken as its arrival, so a clock running ahead can't win every conflict, and readers whose clock offset Shisho measures are corrected by it (ADR 0016). Ties break the same way everywhere.
- **Leaving a field out keeps it, and an empty value clears it.** Readers differ here (CrossInk omits a name it doesn't track; CrossPoint can clear a label), so the difference is kept on the wire. A reader that always sends whole records, as a Kobo does, is compared with what it last sent or was sent, and only the fields that differ count as edits.
- **A delete wins over any edit and is remembered for good**, unlike the deletion entries the app's change feed drops after 90 days (ADR 0023), so a reader offline for months can't bring an Annotation back. An edit to a deleted Annotation is acknowledged and ignored.
- **Two Annotations are never merged**, even at the same place. Each source's ids are kept per user, per Device or install, and per File, and only the same source sending the same record again is treated as a replay. A source that reuses an id after a delete, as CrossPoint does when the same place is bookmarked again, makes a new Annotation when the create is newer than the delete, and a delete applies only to what was created before it, so a late delete can't take the new one.
- **A write is acknowledged only once it is stored**, and repeating it changes nothing.

## Considered options

- **Store only Shisho's anchor.** Rejected: a KOReader or CrossPoint edit addresses the record by the place it sent, and a translated place can differ from it, so a later edit or delete from that reader would miss.
- **Store only the source's form**, as Reading Positions do. Rejected: every reader would need to understand every other reader's form, and nothing would say whether a translated Highlight is still on the right words.
- **Place Highlights by their text alone.** Rejected: the same sentence can appear more than once, and a match on the quote alone picks the first one silently. Text with its context is the recovery path, not the anchor.

## Consequences

- An Annotation belongs to the File it was made in, and every copy delivered of that File shares it: a KePub made from an EPUB, or a Generated File rebuilt with new metadata, holds the same text. Another File of the same Book, such as a different edition, doesn't show it in the reader.
- `pkg/reflowable` has to translate ranges in both directions. Today it reads a range CFI as its start, and its kobo spans carry no character offsets.
- MOBI and AZW3 get Bookmarks at once and Highlights once the translator reads those File Types, since without Shisho's anchor a Highlight there could only be placed by text.
- Placing an Annotation exactly in an older copy, such as a KOReader still holding the previous edition, needs the text of that older content. That waits for the Pocket reader's location work to keep it; until then the reader looks for the passage by its text.
- Making, receiving, moving, or opening an Annotation in Shisho's readers, and syncing one with any reader, never moves a Reading Position, finishes a Read-through, or counts as reading time. A KOReader or a Kobo still reports its own page turns, including ones that jump to an Annotation.
