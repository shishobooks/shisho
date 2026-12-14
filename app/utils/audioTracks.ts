// Pure mapping between an audiobook File's timeline and its Tracks (ADR
// 0035). Every time in a File (Reading Positions, Bookmarks, Reading Sessions,
// chapters) counts in seconds from the start of its first Track, while each
// audio element plays one Track and reports its own time. This module turns
// one into the other and touches no React or DOM, so the player and the
// chapter editor share it and it's tested on its own.

import type { File, FileTrack } from "@/types";
import { fileStreamUrl, fileTrackStreamUrl } from "@/utils/downloadUrl";

/** A Track placed on its File's timeline, as a player plays it. */
export interface TimelineTrack {
  /** The Track's id, or null for a File loaded without its Tracks. */
  id: number | null;
  /** Where the Track streams from. */
  url: string;
  /** Where the Track starts, in seconds from the start of the File. */
  startSeconds: number;
  /** How long the Track plays, in seconds; 0 when unknown. */
  durationSeconds: number;
  /** The Track's codec, which the browser must decode while it plays. */
  codec?: string | null;
}

/** A moment of a File as a Track and a time within it. */
export interface TrackPosition {
  /** Zero-based index into the File's Tracks, in play order. */
  index: number;
  /** Seconds from the start of that Track. */
  offsetSeconds: number;
}

type TrackedFile = Pick<
  File,
  "id" | "tracks" | "audiobook_duration_seconds" | "audiobook_codec"
>;

/** The File's Tracks in play order. Empty for a File loaded without them. */
export const sortedTracks = (tracks: FileTrack[] | undefined): FileTrack[] =>
  [...(tracks ?? [])].sort((a, b) => a.sort_order - b.sort_order);

/**
 * The File's Tracks laid end to end. A File loaded without its Tracks plays
 * as one Track at the File's stream, as long as the whole File.
 */
export function timelineTracks(file: TrackedFile): TimelineTrack[] {
  const tracks = sortedTracks(file.tracks);
  if (tracks.length === 0) {
    return [
      {
        id: null,
        url: fileStreamUrl(file.id),
        startSeconds: 0,
        durationSeconds: Math.max(0, file.audiobook_duration_seconds ?? 0),
        codec: file.audiobook_codec,
      },
    ];
  }
  let start = 0;
  return tracks.map((track) => {
    const durationSeconds = Math.max(0, track.duration_seconds);
    const placed = {
      id: track.id,
      url: fileTrackStreamUrl(file.id, track.id),
      startSeconds: start,
      durationSeconds,
      codec: track.codec,
    };
    start += durationSeconds;
    return placed;
  });
}

/** The length of the whole timeline: where its last Track ends. */
export function timelineDuration(tracks: readonly TimelineTrack[]): number {
  const last = tracks[tracks.length - 1];
  return last ? last.startSeconds + last.durationSeconds : 0;
}

// Chapters are stored in whole milliseconds, so one that starts where a
// Track does can sit up to a millisecond before the Track's exact start.
// A time that near a boundary belongs to the Track after it, or a chapter
// would open at the very end of the Track before.
const BOUNDARY_TOLERANCE_SECONDS = 0.001;

/**
 * Finds the Track playing at a moment of the File and how far into it. A
 * moment on a boundary, or within a millisecond below it, belongs to the
 * Track that starts there. Times before the start clamp to the first Track's
 * start and times past the end to the last Track's end; a last Track of
 * unknown length takes any later time.
 */
export function locateTime(
  tracks: readonly TimelineTrack[],
  seconds: number,
): TrackPosition {
  const time = Number.isFinite(seconds) ? Math.max(0, seconds) : 0;
  const last = tracks.length - 1;
  if (last < 0) return { index: 0, offsetSeconds: time };
  for (let index = 0; index < last; index++) {
    const track = tracks[index];
    const end = track.startSeconds + track.durationSeconds;
    if (time < end - BOUNDARY_TOLERANCE_SECONDS) {
      return {
        index,
        offsetSeconds: Math.max(0, time - track.startSeconds),
      };
    }
  }
  const lastTrack = tracks[last];
  const offset = Math.max(0, time - lastTrack.startSeconds);
  return {
    index: last,
    offsetSeconds:
      lastTrack.durationSeconds > 0
        ? Math.min(offset, lastTrack.durationSeconds)
        : offset,
  };
}

/** The codec of the Track playing at a moment of the File. */
export function trackCodec(
  tracks: readonly TimelineTrack[],
  seconds: number,
): string | null | undefined {
  return tracks[locateTime(tracks, seconds).index]?.codec;
}

/** The moment of the File a time within one of its Tracks is. */
export function timeInFile(
  tracks: readonly TimelineTrack[],
  index: number,
  offsetSeconds: number,
): number {
  return (tracks[index]?.startSeconds ?? 0) + offsetSeconds;
}
