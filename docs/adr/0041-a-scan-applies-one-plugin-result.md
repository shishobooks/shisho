# A Scan applies one plugin result

Status: accepted

## Context and decision

A **Scan** used to fill each field from the first enricher in the plugin order that had it. One Book could end up with one edition's publisher and another's description, and **Identify**, which proposes one result, then showed every field a second plugin had filled as a change. The two also ranked differently: the Scan preferred the plugin order, Identify the highest confidence. And Identify replaced a File's whole identifier set with the result's, so accepting a result without an ISBN dropped the File's own.

A Scan now picks one winning result, uses its fields, and stops:

- **Every automatic enricher that handles the File Type is still searched**, since the best score can't be known otherwise. Each one's highest-scoring result is its candidate. A scored candidate below that plugin's effective threshold is dropped; an unscored one never is. A plugin that fails is logged and skipped.
- **The winner is the candidate Identify would list first**: the highest score, ties going to the plugin order the library uses, and an unscored candidate only when no scored one passes. Both rank with the same code (`mediafile.SortByConfidence`).
- **Only the winner's fields and cover are used**, through its field settings. The file's own metadata fills what the winner lacks, and the File's identifiers of types the winner lacks are kept. Page-based covers and the rule for replacing a smaller cover don't change.
- **This applies wherever a Scan runs enrichers**: new Files, changed Files, Scan for new metadata, and Refresh all metadata. A scan limited to one plugin uses that plugin's best result if it passes.
- **The job log names the winner and its score**, and warns when results came back but none passed.

**Identify keeps the File's identifiers.** The proposed set is the result's identifiers plus the File's own of every other type, the set a Scan stores from that result. Where both have a type, the result's value is proposed. The user can remove any entry before accepting.

What a Scan may overwrite doesn't change (ADR 0027): it fills blanks and replaces values from the file, and never replaces a value a plugin or a person set. No record is kept of which result a File was matched to, because a File may rightly hold values from several plugins applied through Identify.

## Considered options

- **Keep merging and only make Identify agree with it.** Rejected: Identify would have to propose a mix of results it can't show as one match, and a mixed Book can describe two editions.
- **Pick the winner by plugin order alone.** Rejected: the user would have to keep a specialized plugin above a general one even when the general one found a better match, and Identify, which ranks by score, would still disagree.
- **Remember the result a File was matched to**, so later Scans and Identify could compare against it. Rejected: a File filled from two plugins through Identify has no single match, and the overwrite rules of ADR 0027 already protect what was applied.
- **Keep replacing the whole identifier set in Identify.** Rejected: accepting a match from a plugin that doesn't know a File's ISBN would drop it, and a Scan, which keeps it, would then disagree with Identify.

## Consequences

- Opening Identify on a File a Scan just added shows nothing to change, as long as the services still return the same result. It can still show changes when a plugin set to run only when identifying scores higher, a service's data changed, the user edited the File, or a value the Scan kept differs from the result's.
- **What is lost**: details only a losing plugin had, such as its own identifier or a field the winner left blank. Among the official plugins little is lost. Third-party enrichers that supply only a field or two lose most: they add nothing during a Scan unless they score highest, and then the other plugins' details aren't used. They still work through Identify and through Enrich books after installing them.
- Books already mixed by earlier versions keep their metadata; Refresh all metadata or Identify cleans one up.
- Accepting a proposal untouched records the identifier collection as the plugin's even when its kept entries were typed by hand. Each entry keeps its own source, but the collection's source decides what replaces it, so a Sidecar that differs or Refresh all metadata can now replace those entries. Keeping them protected means editing the set by hand, which records it as manual.
- Fixing a wrong match in Identify now keeps the wrong Book's identifiers of types the new result lacks, unless the user removes them in the review.
- Plugin scoring doesn't change. The official plugins give an equal title the same score as an exact ISBN or ASIN, so those tie and the plugin order decides.
- This amends ADR 0006: an identifier collection equal to the proposed set, the result's identifiers plus the File's kept ones, is a Proposal Acceptance. It amends ADR 0027, whose rules now apply to the one winning result rather than to a merge of every plugin's.
