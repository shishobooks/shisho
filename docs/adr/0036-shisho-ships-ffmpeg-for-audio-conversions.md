# Shisho's image ships ffmpeg, and the server runs it for audio Conversions

Shisho reads and writes every format in pure Go. Converting between MP3 and M4B, and joining an M4B's Tracks into one file, needs AAC and MP3 encoders, so the server now runs ffmpeg for these Conversions. The Docker image installs Alpine's `ffmpeg` package, and the server finds `ffmpeg` on PATH; where it is missing, as on a bare-binary install, these Conversions are not offered and everything else works. MP3 to M4B gives one AAC M4B with chapters, M4B to MP3 gives one MP3 with chapters, and a multi-Track M4B delivered as M4B is joined into one file, copying the audio without re-encoding when its Tracks share codec settings.

## Considered options

- **Write the codecs in Go.** Decoders are bounded work, but encoder quality comes from psychoacoustic models and rate control that took LAME and ffmpeg years. A simple encoder sounds worse on speech at audiobook bitrates, a good one is a project of months that Shisho would then maintain, and without SIMD it would run several times slower than C on the NAS hardware many operators use.
- **Remux MP3 frames into an M4B in pure Go**, without transcoding. AVFoundation, which Apple Books and most iOS audiobook apps play through, refuses MP3 audio in a standard MP4 sample entry and plays it only in a QuickTime layout whose support elsewhere is unproven. Tracks with different sample rates can't be joined that way, and it does nothing for M4B to MP3.
- **A minimal static ffmpeg built in the Dockerfile.** About 5 MB instead of about 100 MiB, but Shisho would compile and patch it for every architecture, and plugins would get only MP3 and AAC. Alpine's package is kept patched for us.

## Consequences

- **The image grows by about 100 MiB.** Alpine's ffmpeg is GPL-2.0-or-later and LGPL-2.1-or-later and LAME is LGPL. Shisho runs ffmpeg as a separate process and never links it, so Shisho stays MIT; the image carries ffmpeg's licenses and points to Alpine's published sources, as it already does for BusyBox.
- **Plugins with `ffmpegAccess` get a working ffmpeg in the Docker image**, which until now had none on PATH.
- **At most two transcodes run at once across the server**, so several downloads at once can't overwhelm a small machine. With one at a time, a download waiting behind a long transcode got no bytes for longer than KOReader waits before it gives up. A transcode written straight to a client that stops reading gives up its slot until the client reads again; one written to the download cache keeps it until it finishes. Joins that copy the audio aren't limited. Output keeps the source's channels and sample rate and matches its bitrate within fixed bounds, with no setting for it.
- **A Conversion builds in the background into the download cache and streams while it builds** (ADR 0010). Its size isn't known in advance, so its first download has no `Content-Length` or Range support.
- **No Device is sent a zip of Tracks.** OPDS apps and e-reader browsers can't open one, so Delivery Rules pass over a File that would go as one, a multi-Track MP3 or a multi-Track M4B without ffmpeg, and the book offers its next File or nothing. A book with nothing else is left out of Device listings, and a join that fails is an error to the Device rather than the zip the web app falls back to. The web app still downloads the zip.
- **M4B to MP3 is one MP3 with its chapters in its tag, not a zip of one MP3 per chapter.** A zip is harder to use than one file with one listening position, and a Device can't be sent one; a player that ignores MP3 chapters still plays the whole book.
- **The Shisho app doesn't use these Conversions.** It downloads and streams Original Files (ADR 0022), and both platforms' players open MP3 and M4B.
