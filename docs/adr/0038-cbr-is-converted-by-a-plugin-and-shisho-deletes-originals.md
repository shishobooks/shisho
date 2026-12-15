# CBR files are converted to CBZ by a plugin, and only Shisho deletes the originals

A CBR is a comic in a RAR archive, and a library can hold a few of them among its CBZs. Shisho doesn't make CBR a File Type. An official input converter plugin turns each one into a CBZ during a Scan, and the CBZ then works everywhere a CBZ does: the web reader, the Shisho apps already released, Conversions, and Generated Files. A converter can declare that its output replaces its source, but whether the source is deleted is an admin's setting in Shisho, off by default, and Shisho does the deleting.

## Considered options

- **CBR as a built-in File Type.** It would need no install, write nothing to the library, and take no extra disk space, which is why MOBI and AZW3 are built in (ADR 0009). Rejected because of what RAR is. Nothing open can write it, so a CBR could have no Generated File. A solid RAR can only be read from its start, while the reader asks for pages in any order. The Shisho app downloads Original Files (ADR 0022), so both apps would need a RAR decoder or a repacked copy from the server, and released versions would show every CBR as not supported. Customized Delivery Rules would have no rule for it, so those CBRs would silently never be delivered. MOBI had no such way out: turning it into another File Type loses something, while a CBR's pages and `ComicInfo.xml` move into a CBZ unchanged.
- **CBR as a kind of CBZ**, as M4A is an M4B (ADR 0018). Rejected because the two are different containers. Released apps would download a RAR labeled CBZ and fail to open it.
- **Conversion built into core.** Rejected because it writes to the library, so it would need its own opt-in, per-library switch, memory of what it converted, and list of failures. Input converters already have all of these, and installing the plugin is the opt-in.
- **The plugin deletes the source, or has its own setting for it.** Rejected because a plugin can't know whether its output was imported. A converter also isn't called again for a file it has converted, so turning its setting on later would do nothing for those files.

## Consequences

- **The plugin API reads RAR.** `extract`, `listEntries`, and `readEntry` work out an archive's format from its contents, so another format needs no new functions. The ZIP functions that read are deprecated but keep working. `createZip` stays, since writing has to name a format.
- **Shisho deletes a source only when it's sure of the copy:** it put the output there itself rather than finding a file of that name, the source hasn't changed since, and the output is still on disk and imported as a main File. Turning the setting on also applies to earlier conversions that meet these rules, after the admin confirms how many files that is. Conversions recorded before Shisho tracked who made the output are left alone.
- **With the setting off, converted comics take about twice the space**, and the CBR stays with the Book as a supplement.
- **Mislabeled archives are handled by content, not extension.** A `.cbr` that is really a ZIP is converted too. A `.cbz` that is really a RAR, which a Scan rejects, is offered to converters that read RAR.
- **A converter can say a file needs no converting.** Shisho remembers that without listing the file as skipped, or every ordinary CBZ would be listed.
- **CBR can still become a File Type later** (ADR 0019). Converters keep running after that, so that release has to keep a CBR and the CBZ made from it from both becoming main Files. Going the other way, from a File Type to a plugin, would take Books away from users.
