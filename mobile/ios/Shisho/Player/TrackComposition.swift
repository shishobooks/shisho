import AVFoundation

/// One player asset for an audiobook File of several Tracks (ADR 0035):
/// each Track laid on one timeline where the server says it starts, so the
/// player's clock is the File's. Places, Reading Sessions, chapters,
/// Bookmarks, the sleep timer, and now playing all count in File time, and
/// the move from one Track to the next has no gap.
enum TrackComposition {
    /// One Track to lay down: where its audio is, and where it starts and
    /// how long it lasts in the File (`TrackTimeline`).
    struct Part: Equatable, Sendable {
        let url: URL
        let start: Double
        let duration: Double
    }

    /// The parts of a File streamed Track by Track, or played from a
    /// Download's folder of them.
    static func parts(_ timeline: TrackTimeline, url: (AudioTrack) -> URL) -> [Part] {
        zip(timeline.tracks, timeline.starts).map { track, start in
            Part(url: url(track), start: start, duration: max(0, track.duration))
        }
    }

    /// Where each part's audio goes on the File's timeline, given how long
    /// its audio really is: a Track's audio is cut to its server length,
    /// and one shorter than that is followed by silence, so the next Track
    /// starts where the server says and a time means the same place as on
    /// the web.
    static func placements(_ parts: [Part], audio: [Double]) -> [(start: Double, take: Double, pad: Double)] {
        zip(parts, audio).map { part, length in
            let take = min(max(0, length), part.duration)
            return (part.start, take, part.duration - take)
        }
    }

    /// Loads each Track's audio and lays it on one timeline. cookies go
    /// with each streamed Track's requests, as with the File's own stream.
    @MainActor
    static func asset(_ parts: [Part], cookies: [HTTPCookie]?) async throws -> AVAsset {
        let options: [String: Any] = cookies.map { [AVURLAssetHTTPCookiesKey: $0] } ?? [:]
        let assets = parts.map { AVURLAsset(url: $0.url, options: options) }
        var tracks: [AVAssetTrack] = []
        var ranges: [CMTimeRange] = []
        for asset in assets {
            guard let track = try await asset.loadTracks(withMediaType: .audio).first else {
                throw CocoaError(.fileReadCorruptFile)
            }
            tracks.append(track)
            ranges.append(try await track.load(.timeRange))
        }
        let composition = AVMutableComposition()
        guard let audio = composition.addMutableTrack(withMediaType: .audio, preferredTrackID: kCMPersistentTrackID_Invalid) else {
            throw CocoaError(.featureUnsupported)
        }
        let scale: CMTimeScale = 44_100
        for (index, place) in placements(parts, audio: ranges.map(\.duration.seconds)).enumerated() {
            let at = CMTime(seconds: place.start, preferredTimescale: scale)
            let end = CMTime(seconds: place.start + place.take + place.pad, preferredTimescale: scale)
            // The timeline so far ends where this Track starts, give or take
            // rounding, which the silence below takes up.
            let from = max(audio.timeRange.end, .zero)
            if from < at {
                audio.insertEmptyTimeRange(CMTimeRange(start: from, end: at))
            }
            let take = CMTime(seconds: place.take, preferredTimescale: scale)
            if take > .zero {
                try audio.insertTimeRange(CMTimeRange(start: ranges[index].start, duration: take), of: tracks[index],
                                          at: audio.timeRange.end)
            }
            let reached = audio.timeRange.end
            if reached < end {
                audio.insertEmptyTimeRange(CMTimeRange(start: reached, end: end))
            }
        }
        return composition
    }
}
