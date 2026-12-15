import AVFoundation

/// One player asset for an audiobook File of several Tracks (ADR 0035):
/// each Track laid on one timeline where the server says it starts, so the
/// player's clock is the File's. Places, Reading Sessions, chapters,
/// Bookmarks, the sleep timer, and now playing all count in File time, and
/// the move from one Track to the next has no gap.
enum TrackComposition {
    /// One Track to lay down: where its audio is, and where it starts and
    /// how long it lasts in the File.
    struct Part: Equatable, Sendable {
        let url: URL
        let start: Double
        let duration: Double
    }

    /// The parts of a File streamed Track by Track, or played from a
    /// Download's folder of them, in play order. Each Track starts where the
    /// ones before it end, by the lengths the server gave, so a time means
    /// the same place here as on the web and in the server's Reading
    /// Positions, Bookmarks, and chapters.
    static func parts(_ tracks: [(track: AudioTrack, url: URL)]) -> [Part] {
        var start = 0.0
        return tracks.sorted { $0.track.sortOrder < $1.track.sortOrder }.map { track, url in
            defer { start += max(0, track.duration) }
            return Part(url: url, start: start, duration: max(0, track.duration))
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

    /// Loads every Track's audio at once and lays it on one timeline.
    /// cookies go with each streamed Track's requests, as with the File's
    /// own stream. A Track on the device is timed exactly, which an MP3's
    /// estimate can be seconds off; a streamed one would have to be read to
    /// its end for that, so its own estimate stands.
    @MainActor
    static func asset(_ parts: [Part], cookies: [HTTPCookie]?) async throws -> AVAsset {
        let assets = parts.map { part -> AVURLAsset in
            var options: [String: Any] = [:]
            if part.url.isFileURL {
                options[AVURLAssetPreferPreciseDurationAndTimingKey] = true
            } else if let cookies {
                options[AVURLAssetHTTPCookiesKey] = cookies
            }
            return AVURLAsset(url: part.url, options: options)
        }
        // Every Track loads at once; the tracks loaded are kept by their
        // assets, so asking for them again below is quick.
        let ranges = try await withThrowingTaskGroup(of: (Int, CMTimeRange).self) { group in
            for (index, asset) in assets.enumerated() {
                group.addTask {
                    guard let track = try await asset.loadTracks(withMediaType: .audio).first else {
                        throw CocoaError(.fileReadCorruptFile)
                    }
                    return (index, try await track.load(.timeRange))
                }
            }
            var ranges = [CMTimeRange](repeating: .zero, count: assets.count)
            for try await (index, range) in group { ranges[index] = range }
            return ranges
        }
        var tracks: [AVAssetTrack] = []
        for asset in assets {
            guard let track = try await asset.loadTracks(withMediaType: .audio).first else {
                throw CocoaError(.fileReadCorruptFile)
            }
            tracks.append(track)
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
