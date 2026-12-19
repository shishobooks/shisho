# App protocol 2 keeps multi-Track Files from older apps, and Files say what an app needs to open them

Released Shisho apps treat an M4B File as one file: they download it and stream it from one URL. A File with several Tracks (ADR 0035) can't be served that way, and the server can't tell old apps from new ones within a protocol, so this is the first bump of the app protocol (ADR 0020). The server accepts protocols 1 and 2. Protocol-1 requests never see a multi-Track File: the feed leaves it out of its Book, and the download and stream routes refuse it. Protocol 2 adds Tracks to the feed and a download and stream for each Track. From protocol 2 on, each File in the feed also carries a `requires` list naming what an app must understand to open it, so the next change of this kind needs neither a bump nor hiding.

## Considered options

- **Send multi-Track Files to protocol 1 under a File Type the app doesn't know**, so it shows "Not supported in this version of the app". Released apps re-check a Download only when its size changes, so an old app would keep a Download of the single-Track M4B the File used to be, keep playing it, and on iOS still label it M4B. A File that leaves the feed has a tested path in both apps: the Download is removed and the player closes.
- **Let the app list what it supports in a request header.** A second capability mechanism, in the opposite direction from ADR 0020's, for the same job the protocol already does.

## Consequences

- **Old apps keep working** with a newer server, for at least 12 months after protocol 2 ships (ADR 0020), without multi-Track Files. The server refuses what a protocol-1 app sends about one, as it would for a File it can't reach, except its Reading Sessions: listening done before a Scan made the File one of several Tracks still counts, and how far it went, which is of the file the app had, is placed from the start of the first Track, as a merge places that file's own Reading Sessions (ADR 0035). A single-Track MP3 File needs no hiding: its File Type is already unknown to them, so they show it as not supported.
- **New apps speak both protocols.** Each account keeps the protocol range its server accepts, read from the server info that apps used to discard, and uses the highest one both sides accept. On a protocol-1 server every audiobook File is one Track at the File's own URLs, so nothing is lost against an older server. When an account moves from 1 to 2, the app fetches the catalog feed again from the start, because protocol-1 entries left multi-Track Files out.
- **An app that finds an unknown entry in `requires`** shows the File as not supported in this version, never downloads or plays it, and removes any Download of it. `requires` is empty today: protocol 2's baseline covers Tracks.
- **ADR 0020's rules gain one:** a change to what a File is adds a requirement rather than changing the File under apps that can't handle it.
- **The bump folds every protocol-1 capability into protocol 2's baseline**, as ADR 0020 requires.
