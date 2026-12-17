# An audiobook File is made of Tracks, and players play them in sequence

MP3 audiobooks are mostly published as many files, one per chapter or per CD track, and M4B audiobooks are sometimes split into parts. Until now each such file became its own File of the Book (ADR 0018). An audiobook File is now one or more **Tracks** played in order, and every time in it (Reading Positions, Bookmarks, Reading Sessions, chapters) counts from the start of its first Track. A Scan puts a Book's audio files of one File Type and the same narrators, read from tags or from `{Narrator}` in the name, into one File. Subfolders named for a disc (`CD 1`, `Disc 2`, `Disk03`) belong to their parent's Book, and so does one with a title before the disc number (`Title (Disc 01)`) when the parent's name holds that title. Each player plays a File's Tracks one after another on one timeline; the server streams each Track on its own and never stitches them into one stream.

## Considered options

- **Keep one File per audio file and group them with a new entity above Files.** Reading Positions, Bookmarks, chapters, narrators, covers, and delivery all hang off a File, and each would have had to decide whether it belongs to the File or the group. Making the File the audiobook kept all of them as they were.
- **Group every audio file of one File Type in a Book.** Organize names audiobooks `Title {Narrator}.m4b`, so two narrations of one book already share a directory and would have merged.
- **Group only files that look like Tracks** (track numbers in tags, or names that differ only by a number). Folders of `01 - The Boy Who Lived.mp3` files without track tags, the most common MP3 layout, would not have grouped.
- **Stitch Tracks on the server into one continuous stream.** MP3 frames concatenate, but seeking in VBR MP3 becomes approximate and the reported duration is wrong, and M4B parts can't be joined without remuxing, which fails when Tracks differ in sample rate or channels. Every client would still need one URL per File, but the stream would be worse than playing the Tracks.

## Consequences

- **The grouping is recomputed on every Scan** from what is on disk, so Books from before this change whose split M4B parts were separate Files are merged by an ordinary Scan, with no upgrade step. A merge keeps the earlier File's id, shifts the later Files' Bookmarks, Reading Sessions, and edited chapters by where their Track now starts, and keeps the most recently updated Reading Position. Narrator edits made in Shisho never regroup Files.
- **The user can override the grouping.** Split makes one File per Track and Combine joins audiobook Files of one File Type. Later Scans keep either choice, and a Resync reset doesn't undo it, since it is structure and not metadata. A file the user made a supplement never joins a File's Tracks.
- **A Track added, removed, or replaced on disk** rebuilds the File's Track list, duration, and unedited chapters, and leaves stored times alone. Remapping them would be a guess.
- **Track order** comes from disc and track number tags when every Track has them and none repeat, and otherwise from a natural sort of the path. Default chapters are each Track's own embedded chapters, or else one chapter per Track named by its title tag or file name. Chapters and Tracks are edited independently after that.
- **Organize renames Tracks** to `Title {Narrator} - 01.ext` and flattens disc folders into the Book folder, so the names carry the order. The File's cover and per-file Sidecar are named after its first Track. This changes files on disk in existing libraries, so the release that ships it is marked breaking.
- **Delivery** hands out a multi-Track MP3 File as a zip of its Tracks and a multi-Track M4B as one joined M4B. **Download unmodified file** gives a zip of the Tracks as they are on disk. ADR 0036 keeps the zip away from Devices.
- **Plugins** see the first Track as `filePath` and every Track in `trackPaths`, with `duration` covering the whole File. Plugin file parsers still produce one-file Files; only built-in audio File Types have Tracks.
- **Clients must understand Tracks**, which released Shisho apps don't. ADR 0037 covers how they are kept away from multi-Track Files.
- This supersedes ADR 0018's consequence that Shisho has no notion of one audiobook split across several files.
