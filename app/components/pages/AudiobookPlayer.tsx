import {
  AlertTriangle,
  ArrowLeft,
  BookmarkPlus,
  NotebookPen,
  Pause,
  Play,
  RotateCcw,
  RotateCw,
  SkipBack,
  SkipForward,
} from "lucide-react";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type SyntheticEvent,
} from "react";
import { useNavigate } from "react-router-dom";

import CoverImage from "@/components/library/CoverImage";
import CoverPlaceholder from "@/components/library/CoverPlaceholder";
import ProgressMarks from "@/components/library/ProgressMarks";
import ReaderChapterSelect from "@/components/library/ReaderChapterSelect";
import ReaderTooltip from "@/components/library/ReaderTooltip";
import BookmarkNoteDialog from "@/components/player/BookmarkNoteDialog";
import BookmarksSheet from "@/components/player/BookmarksSheet";
import PlaybackSpeedControl from "@/components/player/PlaybackSpeedControl";
import { Button } from "@/components/ui/button";
import { Slider } from "@/components/ui/slider";
import { useCreateBookmark, useFileBookmarks } from "@/hooks/queries/bookmarks";
import { usePageTitle } from "@/hooks/usePageTitle";
import { useReadingProgress } from "@/hooks/useReadingProgress";
import { useSavedPosition } from "@/hooks/useSavedPosition";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";
import type { Book, Bookmark, File } from "@/types";
import {
  AUTOPLAY_TIMEOUT_MS,
  resolveCodecSupport,
  resolveRuntimeFailureMessage,
  RESTORE_SEEK_TIMEOUT_MS,
  SEEK_TIMEOUT_MS,
  shouldIgnoreMediaError,
} from "@/utils/audioCodec";
import {
  locateTime,
  timeInFile,
  timelineDuration,
  timelineTracks,
  trackCodec,
  type TimelineTrack,
} from "@/utils/audioTracks";
import {
  resolveChapters,
  resolvePlayback,
  resolveSkipTarget,
  SKIP_SECONDS,
} from "@/utils/chapters";
import { fileCoverUrl } from "@/utils/coverUrl";
import { fileTitle, formatPlayerTime } from "@/utils/format";
import { loadBookSpeed, saveBookSpeed } from "@/utils/playbackSpeed";
import { savedSeconds } from "@/utils/readingPosition";

// How often the place saves while playing. Pausing and seeking save at once.
const SAVE_WHILE_PLAYING_MS = 15_000;

// A File's Tracks play through two audio elements (ADR 0035). One, the
// active element, plays the current Track while the other, idle one holds
// the next Track, loaded ahead, and takes over at the boundary, so moving
// from Track to Track waits on no network. Then the roles swap. Everything
// the player shows and saves is a time in the whole File; only the elements
// work in a Track's own time, and app/utils/audioTracks.ts maps between them.
// Events from the idle element never count as the listener's.
type Slot = 0 | 1;
const otherSlot = (slot: Slot): Slot => (slot === 0 ? 1 : 0);

// The next Track starts this long before the current one is due to end,
// covering the moment a browser takes to start a paused element, while the
// current one plays out its last few milliseconds underneath.
const HANDOFF_LEAD_MS = 20;
// How near its end the current Track must be before that early start is
// timed: about two timeupdate events.
const HANDOFF_WINDOW_SECONDS = 0.5;
// How near its end the current Track must really be when the early start is
// due. One that buffered or fell behind meanwhile isn't paused, and would
// play on under the next Track, so the ended event hands over instead.
const HANDOFF_DUE_SECONDS = 0.1;
// The early start is timed only while the element's own length agrees with
// the Track's stored one, so a misjudged length can't start the next Track
// over the current one. The ended event still hands over otherwise.
const DURATION_AGREEMENT_SECONDS = 0.5;
// A seek within this of where an element already sits isn't worth the pause
// it costs.
const SEEK_EPSILON_SECONDS = 0.05;

interface AudiobookPlayerProps {
  file: File;
  book?: Book;
  libraryId: string;
}

function joinNames(
  people: Array<{ person?: { name?: string } }> | undefined,
): string {
  if (!people) return "";
  return people
    .map((p) => p.person?.name)
    .filter((name): name is string => Boolean(name))
    .join(", ");
}

// Stable while the Bookmarks load or fail, so the seek bar's marks aren't
// rebuilt on every second of playback meanwhile.
const NO_BOOKMARKS: Bookmark[] = [];

export default function AudiobookPlayer({
  file,
  book,
  libraryId,
}: AudiobookPlayerProps) {
  const navigate = useNavigate();
  const firstAudioRef = useRef<HTMLAudioElement>(null);
  const secondAudioRef = useRef<HTMLAudioElement>(null);

  const title = fileTitle(file, book?.title);
  usePageTitle(title ? `Listening: ${title}` : "Audiobook Player");

  // The File's Tracks laid end to end. A File loaded without them plays as
  // one Track at the File's stream.
  const tracks = useMemo(() => timelineTracks(file), [file]);
  const multiTrack = tracks.length > 1;
  // Changes only when the Tracks themselves do, not on every refetch.
  const trackKey = tracks.map((track) => track.url).join(" ");
  const tracksRef = useRef<TimelineTrack[]>(tracks);
  useEffect(() => {
    tracksRef.current = tracks;
  }, [tracks]);

  // Authoritative total: prefer the duration stored on the model (available
  // immediately, before the audio element loads its metadata), then the sum
  // of the Tracks', and for a single Track fall back to the element's own
  // reported duration once metadata arrives.
  const [mediaDuration, setMediaDuration] = useState(0);
  const duration = useMemo(() => {
    const fromFile = file.audiobook_duration_seconds;
    if (fromFile && fromFile > 0) return fromFile;
    const fromTracks = timelineDuration(tracks);
    if (fromTracks > 0) return fromTracks;
    return mediaDuration;
  }, [file.audiobook_duration_seconds, mediaDuration, tracks]);

  const [currentTime, setCurrentTime] = useState(0);
  const [isPlaying, setIsPlaying] = useState(false);
  // Keep a ref in sync so the stable togglePlay callback can read the latest
  // playing state without resubscribing the document keydown listener.
  const isPlayingRef = useRef(false);
  useEffect(() => {
    isPlayingRef.current = isPlaying;
  }, [isPlaying]);

  // Keep the live time and duration in refs so the stable keydown handler can
  // compute skip targets from the latest values without resubscribing on every
  // timeupdate, and without lagging a render behind, so successive
  // synchronous arrow presses each build on the prior one's seek.
  const currentTimeRef = useRef(0);
  const durationRef = useRef(duration);
  useEffect(() => {
    durationRef.current = duration;
  }, [duration]);

  // While the user is dragging the seek bar we follow the pending scrub value
  // instead of the audio's reported time, so timeupdate events don't fight the
  // thumb. On commit we seek the element and resume following timeupdate.
  const [isScrubbing, setIsScrubbing] = useState(false);
  const [scrubValue, setScrubValue] = useState(0);

  const [coverError, setCoverError] = useState(false);

  // Codec compatibility. The stored codec of the Track playing is checked
  // against the browser up-front (xHE-AAC and ALAC do not play as a plain
  // progressive stream outside WebKit; see audioCodec.ts); the audio
  // element's error/stalled events and the seek timeout guard set the
  // runtime flag as a backstop for anything the static check misses. The
  // static message wins when both apply. A File's Tracks usually share one
  // codec, but each is checked as it plays.
  const playableAt = useCallback(
    (seconds: number) =>
      resolveCodecSupport(
        trackCodec(tracksRef.current, seconds),
        navigator.userAgent,
      ).playable,
    [],
  );
  const playingCodec = trackCodec(tracks, currentTime);
  const codecSupport = useMemo(
    () => resolveCodecSupport(playingCodec, navigator.userAgent),
    [playingCodec],
  );
  const [runtimeFailed, setRuntimeFailed] = useState(false);
  // A saved place in a Track this browser can't play opens at the start,
  // and that Track's warning stays up, so nothing here replaces the place.
  const [skippedPlaceWarning, setSkippedPlaceWarning] = useState<string | null>(
    null,
  );
  const playbackWarning = !codecSupport.playable
    ? codecSupport.message
    : (skippedPlaceWarning ??
      (runtimeFailed ? resolveRuntimeFailureMessage(playingCodec) : null));

  // Playback speed is remembered per Book in this browser, so each
  // narrator keeps its own and a Book with none saved starts at 1x. A move to
  // another Book loads that Book's speed.
  const bookId = book?.id ?? file.book_id;
  const [speedBookId, setSpeedBookId] = useState(bookId);
  const [playbackSpeed, setPlaybackSpeed] = useState(() =>
    loadBookSpeed(bookId),
  );
  if (speedBookId !== bookId) {
    setSpeedBookId(bookId);
    setPlaybackSpeed(loadBookSpeed(bookId));
  }

  // Apply the rate to both audio elements whenever it changes (including the
  // initial render, restoring the persisted speed).
  useEffect(() => {
    for (const audio of [firstAudioRef.current, secondAudioRef.current]) {
      if (audio) audio.playbackRate = playbackSpeed;
    }
  }, [playbackSpeed]);

  const handleSpeedChange = useCallback(
    (speed: number) => {
      setPlaybackSpeed(speed);
      saveBookSpeed(bookId, speed);
    },
    [bookId],
  );

  // Resolve the file's chapters into absolute second boundaries once. The pure
  // module handles unit conversion (ms -> s), sorting, and dropping chapters
  // without a start. A file with no usable chapters yields an empty list and
  // chapter navigation is simply absent.
  const chapters = useMemo(
    () => resolveChapters(file.chapters, duration),
    [file.chapters, duration],
  );
  const hasChapters = chapters.length > 0;

  // The displayed/effective time follows the scrub value while dragging so the
  // chapter readout and dropdown track the thumb, otherwise the audio's time.
  const displayTime = isScrubbing ? scrubValue : currentTime;

  // Derive all playback-relative targets (current chapter, prev/next, skips)
  // from the pure module. Recomputed as time/chapters/duration change.
  const playback = useMemo(
    () => resolvePlayback(chapters, displayTime, duration),
    [chapters, displayTime, duration],
  );

  // Where the listener is, as the Reading Position saves it. Time counts while
  // audio plays, even in a background tab. The server decides what counts as
  // real progress and as the end; this reports only playback actually ending.
  const {
    saved,
    settled: positionSettled,
    failed: positionFailed,
  } = useSavedPosition(file.id);
  const { opened, moved, setPlaying } = useReadingProgress(file.id, {
    // Audio that can't play is going nowhere, so its controls mustn't replace
    // a place saved in a browser where it does.
    enabled: !positionFailed && !playbackWarning,
    timing: "playback",
  });
  const positionAt = useCallback((seconds: number, atEnd = false) => {
    const total = durationRef.current;
    return {
      seconds,
      percentage: atEnd ? 1 : total > 0 ? Math.min(seconds / total, 1) : 0,
      atEnd,
    };
  }, []);

  // Which element is active, which Track each holds, an offset each waits to
  // seek to once its metadata loads, and a Track the idle one loads once it
  // has played out its last moment after an early handoff.
  const activeSlotRef = useRef<Slot>(0);
  const slotTracksRef = useRef<[number | null, number | null]>([null, null]);
  const pendingOffsetsRef = useRef<[number | null, number | null]>([
    null,
    null,
  ]);
  const deferredPreloadsRef = useRef<[number | null, number | null]>([
    null,
    null,
  ]);
  // Playback moved to another Track while playing, and the active element
  // starts once it can.
  const resumeWhenReadyRef = useRef(false);
  const primedRef = useRef(false);
  const handoffTimerRef = useRef<number | null>(null);
  // Whether the saved place has been gone to, or replaced by a seek; until
  // then nothing the elements do is the listener's.
  const restoredRef = useRef(false);

  const elementAt = useCallback(
    (slot: Slot) => (slot === 0 ? firstAudioRef : secondAudioRef).current,
    [],
  );
  // The moment of the File a slot's element is at.
  const fileTimeOf = useCallback(
    (slot: Slot) =>
      timeInFile(
        tracksRef.current,
        slotTracksRef.current[slot] ?? 0,
        elementAt(slot)?.currentTime ?? 0,
      ),
    [elementAt],
  );
  const holdsLastTrack = useCallback(
    (slot: Slot) =>
      (slotTracksRef.current[slot] ?? 0) >= tracksRef.current.length - 1,
    [],
  );

  // Points a slot's element at a Track, which starts it loading unless it
  // holds that Track already. An offset waits for the element's metadata,
  // since it can't seek before it knows the Track's length.
  const loadTrack = useCallback(
    (slot: Slot, index: number, offsetSeconds: number | null = null) => {
      const el = elementAt(slot);
      const track = tracksRef.current[index];
      if (!el || !track) return;
      deferredPreloadsRef.current[slot] = null;
      if (slotTracksRef.current[slot] !== index) {
        slotTracksRef.current[slot] = index;
        pendingOffsetsRef.current[slot] =
          offsetSeconds != null && offsetSeconds > 0 ? offsetSeconds : null;
        el.src = track.url;
        return;
      }
      if (offsetSeconds == null) return;
      if (el.readyState >= el.HAVE_METADATA) {
        pendingOffsetsRef.current[slot] = null;
        if (Math.abs(el.currentTime - offsetSeconds) > SEEK_EPSILON_SECONDS) {
          el.currentTime = offsetSeconds;
        }
      } else {
        pendingOffsetsRef.current[slot] =
          offsetSeconds > 0 ? offsetSeconds : null;
      }
    },
    [elementAt],
  );

  // The first Track in the first element and the second preloading in the
  // other, again whenever the Tracks change. tracksRef already holds them:
  // the effect that keeps it current runs first.
  useEffect(() => {
    activeSlotRef.current = 0;
    slotTracksRef.current = [null, null];
    pendingOffsetsRef.current = [null, null];
    deferredPreloadsRef.current = [null, null];
    loadTrack(0, 0);
    loadTrack(1, 1);
  }, [trackKey, loadTrack]);

  const cancelHandoffTimer = useCallback(() => {
    if (handoffTimerRef.current != null) {
      window.clearTimeout(handoffTimerRef.current);
      handoffTimerRef.current = null;
    }
  }, []);
  useEffect(() => cancelHandoffTimer, [cancelHandoffTimer]);

  // Playback stopped without the element pausing, as when it was waiting to
  // start on another Track: what the pause event does otherwise.
  const stopPlaying = useCallback(() => {
    setIsPlaying(false);
    if (restoredRef.current) {
      moved(positionAt(currentTimeRef.current), {
        saveAfterMs: SAVE_WHILE_PLAYING_MS,
      });
    }
    setPlaying(false);
  }, [moved, positionAt, setPlaying]);

  // A seek into a stream the browser cannot decode never completes: the
  // element reports `seeking: true` forever and the player would appear
  // frozen. Guard every seek, and every wait for another Track to load, with
  // a timeout; if the element is still waiting when it fires, pause and
  // surface the runtime failure message instead of hanging. The guard is
  // cancelled by the seeked event (or superseded by the next seek).
  const seekGuardRef = useRef<number | null>(null);
  // Whether the player will still start by itself: see tryAutoplay.
  const autoplayPendingRef = useRef(true);
  const cancelSeekGuard = useCallback(() => {
    if (seekGuardRef.current != null) {
      window.clearTimeout(seekGuardRef.current);
      seekGuardRef.current = null;
    }
  }, []);
  useEffect(() => cancelSeekGuard, [cancelSeekGuard]);
  const armSeekGuard = useCallback(
    (timeoutMs: number) => {
      cancelSeekGuard();
      seekGuardRef.current = window.setTimeout(() => {
        seekGuardRef.current = null;
        const slot = activeSlotRef.current;
        const el = elementAt(slot);
        if (
          !el ||
          !(
            el.seeking ||
            pendingOffsetsRef.current[slot] != null ||
            resumeWhenReadyRef.current
          )
        ) {
          return;
        }
        autoplayPendingRef.current = false;
        if (resumeWhenReadyRef.current) {
          resumeWhenReadyRef.current = false;
          stopPlaying();
        }
        el.pause();
        setRuntimeFailed(true);
      }, timeoutMs);
    },
    [cancelSeekGuard, elementAt, stopPlaying],
  );

  // Starts the active element after playback moved to another Track while
  // playing, once it can: never before canplay (see audioCodec.ts). Returns
  // whether it started.
  const resume = useCallback((): boolean => {
    if (!resumeWhenReadyRef.current) return false;
    const slot = activeSlotRef.current;
    const el = elementAt(slot);
    if (
      !el ||
      el.seeking ||
      pendingOffsetsRef.current[slot] != null ||
      el.readyState < el.HAVE_FUTURE_DATA
    ) {
      return false;
    }
    resumeWhenReadyRef.current = false;
    cancelSeekGuard();
    void el.play().catch((error: unknown) => {
      // A pause or a seek interrupted it, or another Track took over.
      if (
        (error instanceof DOMException && error.name === "AbortError") ||
        elementAt(activeSlotRef.current) !== el
      ) {
        return;
      }
      // Refused, as a browser does an element no press has played.
      stopPlaying();
    });
    return true;
  }, [cancelSeekGuard, elementAt, stopPlaying]);

  // Moves playback to another Track: the idle element takes it (it may hold
  // it already, preloaded) and becomes the active one, and the element left
  // behind preloads the Track after it. Pausing the one left behind isn't
  // the listener pausing, since its events no longer count.
  const switchToTrack = useCallback(
    (index: number, offsetSeconds: number) => {
      const from = activeSlotRef.current;
      const to = otherSlot(from);
      activeSlotRef.current = to;
      elementAt(from)?.pause();
      loadTrack(to, index, offsetSeconds);
      loadTrack(from, index + 1);
      // The Track it switches to decides: one that failed to load warns,
      // and one preloaded far enough to play clears a warning the last
      // Track raised, since its canplay came while it was idle.
      const el = elementAt(to);
      const error = el?.error;
      if (error && !shouldIgnoreMediaError(error.code)) setRuntimeFailed(true);
      else if (el && el.readyState >= el.HAVE_FUTURE_DATA) {
        setRuntimeFailed(false);
      }
    },
    [elementAt, loadTrack],
  );

  // The current Track reached its end, or nearly: the idle element, holding
  // the next Track, starts and becomes the active one. The element left
  // behind preloads the Track after that once it has played out.
  const handOff = useCallback(() => {
    cancelHandoffTimer();
    const from = activeSlotRef.current;
    const next = (slotTracksRef.current[from] ?? 0) + 1;
    const to = otherSlot(from);
    const fromEl = elementAt(from);
    const toEl = elementAt(to);
    if (!fromEl || !toEl || next >= tracksRef.current.length) return;
    activeSlotRef.current = to;
    resumeWhenReadyRef.current = true;
    loadTrack(to, next, 0);
    if (!resume()) armSeekGuard(SEEK_TIMEOUT_MS);
    if (fromEl.ended || fromEl.paused) {
      loadTrack(from, next + 1);
    } else {
      deferredPreloadsRef.current[from] = next + 1;
    }
    const time = timeInFile(tracksRef.current, next, toEl.currentTime);
    currentTimeRef.current = time;
    setCurrentTime(time);
  }, [armSeekGuard, cancelHandoffTimer, elementAt, loadTrack, resume]);

  // Times the handoff to start the next Track a moment before the current
  // one ends, so the next is already playing as the current one stops.
  const scheduleHandoff = useCallback(
    (slot: Slot) => {
      const el = elementAt(slot);
      const index = slotTracksRef.current[slot] ?? 0;
      const track = tracksRef.current[index];
      if (
        !el ||
        !track ||
        el.paused ||
        handoffTimerRef.current != null ||
        index >= tracksRef.current.length - 1 ||
        !Number.isFinite(el.duration) ||
        Math.abs(el.duration - track.durationSeconds) >
          DURATION_AGREEMENT_SECONDS
      ) {
        return;
      }
      const remainingOf = () =>
        (el.duration - el.currentTime) / (el.playbackRate || 1);
      const remaining = remainingOf();
      if (remaining > HANDOFF_WINDOW_SECONDS) return;
      handoffTimerRef.current = window.setTimeout(
        () => {
          handoffTimerRef.current = null;
          if (
            activeSlotRef.current === slot &&
            slotTracksRef.current[slot] === index &&
            !el.paused &&
            !el.seeking &&
            el.readyState >= el.HAVE_FUTURE_DATA &&
            remainingOf() <= HANDOFF_DUE_SECONDS
          ) {
            handOff();
          }
        },
        Math.max(0, remaining * 1000 - HANDOFF_LEAD_MS),
      );
    },
    [elementAt, handOff],
  );

  // Move playback to a moment of the File and keep our currentTime in sync.
  // Writes the time ref eagerly (before the state update flushes) so the
  // keydown handler always reads the freshest position. Returns where it
  // went, clamped to the File.
  const moveElementTo = useCallback(
    (seconds: number, seekTimeoutMs = SEEK_TIMEOUT_MS): number => {
      cancelHandoffTimer();
      const list = tracksRef.current;
      const { index, offsetSeconds } = locateTime(list, seconds);
      const slot = activeSlotRef.current;
      if ((slotTracksRef.current[slot] ?? 0) === index) {
        const el = elementAt(slot);
        if (pendingOffsetsRef.current[slot] != null) {
          // Still loading this Track: seek once it can.
          pendingOffsetsRef.current[slot] =
            offsetSeconds > 0 ? offsetSeconds : null;
        } else if (el) {
          el.currentTime = offsetSeconds;
        }
      } else {
        if (isPlayingRef.current) resumeWhenReadyRef.current = true;
        switchToTrack(index, offsetSeconds);
      }
      armSeekGuard(seekTimeoutMs);
      resume();
      const time = timeInFile(list, index, offsetSeconds);
      currentTimeRef.current = time;
      setCurrentTime(time);
      return time;
    },
    [armSeekGuard, cancelHandoffTimer, elementAt, resume, switchToTrack],
  );

  // Seeking by the listener. Centralized so the buttons, dropdown, and keyboard
  // shortcuts all go through one path. A seek before the saved position loads
  // replaces it.
  const seekTo = useCallback(
    (seconds: number) => {
      restoredRef.current = true;
      const time = moveElementTo(seconds);
      moved(positionAt(time), { saveAfterMs: 0 });
    },
    [moveElementTo, moved, positionAt],
  );

  // The player starts by itself when it opens, once it's at the saved place and
  // can play: a stream that hasn't reached canplay may never play, so play()
  // waits for it (audioCodec.ts). A browser that blocks it leaves the Play
  // button, as before. A press, or taking too long, calls it off.
  const tryAutoplay = useCallback(() => {
    const slot = activeSlotRef.current;
    const el = elementAt(slot);
    if (
      !el ||
      !autoplayPendingRef.current ||
      !restoredRef.current ||
      !playableAt(fileTimeOf(slot)) ||
      el.ended ||
      el.seeking ||
      pendingOffsetsRef.current[slot] != null ||
      el.readyState < el.HAVE_FUTURE_DATA
    ) {
      return;
    }
    autoplayPendingRef.current = false;
    void el.play().catch(() => {});
  }, [elementAt, fileTimeOf, playableAt]);
  useEffect(() => {
    const timer = window.setTimeout(() => {
      autoplayPendingRef.current = false;
    }, AUTOPLAY_TIMEOUT_MS);
    return () => window.clearTimeout(timer);
  }, []);

  // Once the element can seek and the saved position is known, go there. Where
  // it opened isn't listening, so nothing saves. A stream the browser can't
  // decode hangs on any seek, so it stays put.
  const [metadataLoaded, setMetadataLoaded] = useState(false);
  useEffect(() => {
    if (restoredRef.current || !metadataLoaded || !positionSettled) return;
    restoredRef.current = true;
    // One Track's element knows the whole File's length; with several it
    // knows only its own Track's.
    const elementLength = multiTrack
      ? 0
      : (elementAt(activeSlotRef.current)?.duration ?? 0);
    // A position with no seconds, such as one from a copy a user linked,
    // opens at its percentage of the book.
    const length =
      durationRef.current > 0 ? durationRef.current : elementLength;
    // A place in a Track the browser can't decode stays put, since any seek
    // into it hangs, and nothing plays by itself.
    const target = savedSeconds(saved, length);
    const seconds = playableAt(target) ? target : 0;
    if (seconds !== target) {
      autoplayPendingRef.current = false;
      setSkippedPlaceWarning(
        resolveCodecSupport(
          trackCodec(tracksRef.current, target),
          navigator.userAgent,
        ).message,
      );
    }
    if (seconds > 0) moveElementTo(seconds, RESTORE_SEEK_TIMEOUT_MS);
    // Playing from the very end restarts the book, which would read as going
    // back and undo a finish.
    // The stored length and the element's can disagree, so the shorter decides.
    const lengths = [durationRef.current, elementLength];
    const known = lengths.filter((length) => length > 0);
    if (known.length > 0 && seconds >= Math.min(...known) - 1) {
      autoplayPendingRef.current = false;
    }
    // A failed load doesn't know the saved place, so it waits to be told.
    if (positionFailed) autoplayPendingRef.current = false;
    opened({
      ...positionAt(seconds),
      percentage: seconds > 0 && saved ? saved.percentage : 0,
    });
    tryAutoplay();
  }, [
    elementAt,
    metadataLoaded,
    moveElementTo,
    multiTrack,
    opened,
    playableAt,
    positionAt,
    positionFailed,
    positionSettled,
    saved,
    tryAutoplay,
  ]);

  // WebKit lets an element play without a press only once a press has played
  // or loaded it, and the handoff starts the idle element without one. So the
  // first press primes the idle element too. One that can play is played and
  // paused at once. One that can't yet is loaded again instead, since play()
  // before canplay can hang (audioCodec.ts); a load() during a press lifts the
  // same restriction in WebKit, and on iOS also lets the element preload.
  const primeIdleElement = useCallback(() => {
    if (primedRef.current) return;
    const idle = elementAt(otherSlot(activeSlotRef.current));
    if (!idle) return;
    primedRef.current = true;
    if (idle.readyState >= idle.HAVE_FUTURE_DATA) {
      void idle.play().catch(() => {});
      idle.pause();
    } else {
      idle.load();
    }
  }, [elementAt]);

  const togglePlay = useCallback(() => {
    const audio = elementAt(activeSlotRef.current);
    if (!audio) return;
    autoplayPendingRef.current = false;
    // Drive the decision off our own playing state (kept in sync by the
    // play/pause events) rather than audio.paused, which is more robust and
    // testable. play() returns a promise that can reject (e.g. if interrupted);
    // the play/pause events remain the source of truth, so swallow.
    if (isPlayingRef.current) {
      if (resumeWhenReadyRef.current) {
        // Waiting to start on another Track, so there's nothing to pause.
        resumeWhenReadyRef.current = false;
        stopPlaying();
        return;
      }
      audio.pause();
    } else {
      primeIdleElement();
      void audio.play().catch(() => {});
    }
  }, [elementAt, primeIdleElement, stopPlaying]);

  // Space toggles play/pause; Left/Right arrows skip back/forward by 30s. Handle
  // at the document level and preventDefault so the page doesn't scroll. Ignore
  // the keys when focus is in a text input or when modifier keys are held so we
  // don't hijack browser shortcuts. The chapter dropdown (a Radix Select), while
  // open, handles its own arrow-key navigation and stops propagation, so its
  // keys never reach this document-level listener.
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      // A control that handled the key itself, such as the focused seek bar
      // stepping by its arrows, already moved; skipping too would move twice.
      if (e.defaultPrevented) return;
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || target?.isContentEditable) {
        return;
      }
      // A dialog, the Bookmarks panel, or an open menu has its own keys:
      // Space presses a focused button and the arrows move through a menu.
      if (
        target?.closest?.(
          '[role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"]',
        )
      ) {
        return;
      }

      if (e.key === " " || e.key === "Spacebar") {
        e.preventDefault();
        togglePlay();
        return;
      }
      if (e.key === "ArrowLeft") {
        e.preventDefault();
        seekTo(
          resolveSkipTarget(
            currentTimeRef.current,
            -SKIP_SECONDS,
            durationRef.current,
          ),
        );
        return;
      }
      if (e.key === "ArrowRight") {
        e.preventDefault();
        seekTo(
          resolveSkipTarget(
            currentTimeRef.current,
            SKIP_SECONDS,
            durationRef.current,
          ),
        );
        return;
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [togglePlay, seekTo]);

  // Only a drag follows the scrub value. Radix commits a key step before it
  // reports the change, so starting the scrub on change would leave the bar
  // stuck on the key's value while the audio plays on.
  const handleSeekStart = useCallback(() => {
    setIsScrubbing(true);
  }, []);
  // A press that doesn't move the bar commits nothing, so letting go ends
  // the scrub too.
  const handleSeekEnd = useCallback(() => {
    setIsScrubbing(false);
  }, []);

  const handleSeekChange = useCallback(([value]: number[]) => {
    setScrubValue(value);
  }, []);

  const handleSeekCommit = useCallback(
    ([value]: number[]) => {
      seekTo(value);
      setIsScrubbing(false);
    },
    [seekTo],
  );

  // Bookmarks. Adding one marks the moment the button was pressed, while
  // playback carries on as the note is written.
  const createBookmark = useCreateBookmark(file.id);
  // Marked along the seek bar, as the panel lists them.
  const { data: bookmarks = NO_BOOKMARKS } = useFileBookmarks(file.id);
  const [addingAt, setAddingAt] = useState(0);
  const [addOpen, setAddOpen] = useState(false);
  const [bookmarksOpen, setBookmarksOpen] = useState(false);
  const handleAddBookmark = useCallback(
    async (note: string) => {
      try {
        await createBookmark.mutateAsync({
          seconds: addingAt,
          note: note || null,
        });
      } catch (error) {
        toastRequestError(error, "Failed to add bookmark");
        throw error;
      }
    },
    [addingAt, createBookmark],
  );

  // Built once per change, not on every second of playback, since each mark
  // is a tooltip of its own.
  const seekMarks = useMemo(
    () =>
      duration > 0
        ? [
            ...(hasChapters ? chapters : []).map((chapter) => ({
              kind: "chapter" as const,
              position: chapter.startSeconds / duration,
              label: chapter.title,
              onSelect: () => seekTo(chapter.startSeconds),
            })),
            ...bookmarks.map((bookmark) => ({
              kind: "bookmark" as const,
              position: bookmark.seconds / duration,
              label: `Bookmark at ${formatPlayerTime(bookmark.seconds)}`,
              note: bookmark.note,
              onSelect: () => seekTo(bookmark.seconds),
            })),
          ]
        : [],
    [bookmarks, chapters, duration, hasChapters, seekTo],
  );

  // The events of both elements, each handled for the slot it came from.
  // Those from the idle element don't count as the listener's: it only
  // preloads, and pausing it is part of a switch.
  const audioEvents = useMemo(() => {
    const slotOf = (e: SyntheticEvent<HTMLAudioElement>): Slot =>
      e.currentTarget === secondAudioRef.current ? 1 : 0;
    const isActive = (slot: Slot) => activeSlotRef.current === slot;
    return {
      onCanPlay: (e: SyntheticEvent<HTMLAudioElement>) => {
        if (!isActive(slotOf(e))) return;
        // The runtime flag is a heuristic and can false-positive (e.g. a
        // transient stall on a slow first load of a perfectly playable
        // file). canplay means data is actually decodable, so any earlier
        // runtime failure was a false alarm; clear it rather than leaving a
        // wrong warning up for the rest of the session. A genuinely
        // undecodable stream never fires canplay, so real failures stick.
        setRuntimeFailed(false);
        tryAutoplay();
        resume();
      },
      onEnded: (e: SyntheticEvent<HTMLAudioElement>) => {
        const slot = slotOf(e);
        if (!isActive(slot)) {
          // The element left behind by an early handoff has played out.
          const deferred = deferredPreloadsRef.current[slot];
          if (deferred != null) loadTrack(slot, deferred);
          return;
        }
        if (!holdsLastTrack(slot)) {
          handOff();
          return;
        }
        setIsPlaying(false);
        moved(positionAt(fileTimeOf(slot), true));
      },
      onError: (e: SyntheticEvent<HTMLAudioElement>) => {
        if (!isActive(slotOf(e))) return;
        if (!shouldIgnoreMediaError(e.currentTarget.error?.code)) {
          setRuntimeFailed(true);
        }
        // A Track that fails to load doesn't hold up the restore: a saved
        // place in a later Track loads in an element of its own.
        if (multiTrack) setMetadataLoaded(true);
      },
      onLoadedMetadata: (e: SyntheticEvent<HTMLAudioElement>) => {
        const slot = slotOf(e);
        const el = e.currentTarget;
        // The media load algorithm resets playbackRate to the default as
        // part of loading the resource, which can land after the effect
        // applied the persisted speed. Re-apply it once metadata arrives.
        el.playbackRate = playbackSpeed;
        const pending = pendingOffsetsRef.current[slot];
        if (pending != null) {
          pendingOffsetsRef.current[slot] = null;
          el.currentTime = pending;
        }
        if (!isActive(slot)) return;
        // With several Tracks the element knows only its own Track's length.
        if (!multiTrack && Number.isFinite(el.duration) && el.duration > 0) {
          setMediaDuration(el.duration);
        }
        setMetadataLoaded(true);
        resume();
      },
      onPause: (e: SyntheticEvent<HTMLAudioElement>) => {
        const slot = slotOf(e);
        if (!isActive(slot)) return;
        cancelHandoffTimer();
        const el = e.currentTarget;
        // A Track pauses as it ends, on the way to the next one, which isn't
        // the listener stopping.
        if (el.ended && !holdsLastTrack(slot)) return;
        setIsPlaying(false);
        // The element pauses as playback ends, which is the end, not a place
        // to stop. It goes first, or its session would save without it.
        if (restoredRef.current) {
          moved(positionAt(fileTimeOf(slot), el.ended), {
            saveAfterMs: SAVE_WHILE_PLAYING_MS,
          });
        }
        setPlaying(false);
      },
      onPlay: (e: SyntheticEvent<HTMLAudioElement>) => {
        if (!isActive(slotOf(e))) return;
        // Playing, however it started, leaves nothing to start by itself.
        autoplayPendingRef.current = false;
        setIsPlaying(true);
        setPlaying(true);
      },
      onSeeked: (e: SyntheticEvent<HTMLAudioElement>) => {
        if (!isActive(slotOf(e))) return;
        // Still waiting to start on another Track: the guard covers that too.
        if (!resumeWhenReadyRef.current) cancelSeekGuard();
        tryAutoplay();
        resume();
      },
      onStalled: (e: SyntheticEvent<HTMLAudioElement>) => {
        if (!isActive(slotOf(e))) return;
        // Runtime backstop for undecodable streams: the xHE-AAC stuck
        // signature is a stall while only metadata has loaded (readyState
        // never reaches HAVE_CURRENT_DATA). A stall after data was
        // decodable is ordinary buffering, not a codec failure.
        const el = e.currentTarget;
        if (el.readyState <= el.HAVE_METADATA) {
          setRuntimeFailed(true);
        }
      },
      onTimeUpdate: (e: SyntheticEvent<HTMLAudioElement>) => {
        // While a Track loads to seek, its element's time isn't the File's.
        const slot = slotOf(e);
        if (
          !isActive(slot) ||
          isScrubbing ||
          pendingOffsetsRef.current[slot] != null
        ) {
          return;
        }
        const time = fileTimeOf(slot);
        currentTimeRef.current = time;
        setCurrentTime(time);
        // A timeupdate while paused is a seek landing, not listening.
        if (restoredRef.current && !e.currentTarget.paused) {
          moved(positionAt(time), { saveAfterMs: SAVE_WHILE_PLAYING_MS });
          scheduleHandoff(slot);
        }
      },
    };
  }, [
    cancelHandoffTimer,
    cancelSeekGuard,
    fileTimeOf,
    handOff,
    holdsLastTrack,
    isScrubbing,
    loadTrack,
    moved,
    multiTrack,
    playbackSpeed,
    positionAt,
    resume,
    scheduleHandoff,
    setPlaying,
    tryAutoplay,
  ]);

  const authorNames = joinNames(book?.authors);
  const narratorNames = joinNames(file.narrators);

  const coverUrl = fileCoverUrl(file);

  const sliderMax = duration > 0 ? duration : 1;
  const currentChapter =
    playback.currentChapterIndex != null
      ? chapters[playback.currentChapterIndex]
      : undefined;

  return (
    <div className="fixed inset-x-0 bottom-0 top-[var(--banner-height,0px)] bg-background flex flex-col">
      {/* Header with a way out of the player */}
      <header className="flex items-center gap-2 px-4 py-2 border-b">
        <Button
          aria-label="Back"
          onClick={() => {
            if (book?.id != null) {
              navigate(`/libraries/${libraryId}/books/${book.id}`);
            } else {
              navigate(-1);
            }
          }}
          size="icon"
          variant="ghost"
        >
          <ArrowLeft className="h-5 w-5" />
        </Button>
        <span
          className="min-w-0 flex-1 truncate text-sm font-medium"
          title={title || "Audiobook"}
        >
          {title || "Audiobook"}
        </span>
        {/* The readers' tools, in their order: chapters, the list, then the
            bookmark button. */}
        <div className="flex min-w-0 items-center gap-2">
          {hasChapters && (
            <ReaderChapterSelect
              entries={chapters.map((chapter) => ({
                value: String(chapter.index),
                label: chapter.title,
              }))}
              onValueChange={(value) => {
                const chapter = chapters[Number(value)];
                if (chapter) seekTo(chapter.startSeconds);
              }}
              value={
                playback.currentChapterIndex != null
                  ? String(playback.currentChapterIndex)
                  : ""
              }
            />
          )}
          <ReaderTooltip label="Your bookmarks in this audiobook">
            <Button
              aria-label="Bookmarks"
              onClick={() => setBookmarksOpen(true)}
              size="icon"
              variant="ghost"
            >
              <NotebookPen className="h-4 w-4" />
            </Button>
          </ReaderTooltip>
          <ReaderTooltip label="Bookmark this moment">
            <Button
              aria-label="Add Bookmark"
              onClick={() => {
                setAddingAt(currentTimeRef.current);
                setAddOpen(true);
              }}
              size="icon"
              variant="ghost"
            >
              <BookmarkPlus className="h-4 w-4" />
            </Button>
          </ReaderTooltip>
        </div>
      </header>

      {/* Main content: cover + metadata, stacks on small screens */}
      <main className="flex-1 overflow-y-auto">
        <div className="mx-auto flex h-full max-w-2xl flex-col items-center justify-center gap-6 p-4 md:p-8">
          <div className="aspect-square w-48 sm:w-56 md:w-64 shrink-0">
            {coverUrl && !coverError ? (
              <CoverImage
                alt={`${title || "Audiobook"} cover`}
                className="h-full w-full rounded-md border border-border object-cover shadow-sm"
                key={coverUrl}
                onError={() => setCoverError(true)}
                src={coverUrl}
              />
            ) : (
              <CoverPlaceholder
                className="h-full w-full rounded-md border border-border"
                variant="audiobook"
              />
            )}
          </div>

          <div className="w-full text-center">
            <h1 className="text-xl font-semibold break-words md:text-2xl">
              {title || "Audiobook"}
            </h1>
            {authorNames && (
              <p className="mt-1 text-sm text-muted-foreground break-words">
                {authorNames}
              </p>
            )}
            {narratorNames && (
              <p className="mt-1 text-sm text-muted-foreground break-words">
                Narrated by {narratorNames}
              </p>
            )}
          </div>
        </div>
      </main>

      {/* Player controls: always visible, no auto-hide. Laid out as the
          readers' footers are: the bar across the window, the chapter under
          it, then the buttons. */}
      <footer className="border-t bg-background">
        {/* Codec/playback warning. Controls stay usable: the detection is a
            strong signal, not a hard block. */}
        {playbackWarning && (
          <div className="px-4 pt-3">
            <div
              className="flex items-start gap-2 rounded-md border border-destructive/20 bg-destructive/10 p-3 text-sm"
              role="alert"
            >
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-destructive" />
              <span>{playbackWarning}</span>
            </div>
          </div>
        )}
        <div className="flex items-center gap-3 px-4 pt-3 text-xs tabular-nums text-muted-foreground">
          <span className="min-w-10">{formatPlayerTime(displayTime)}</span>
          <div className="relative flex-1">
            <Slider
              max={sliderMax}
              min={0}
              onPointerDown={handleSeekStart}
              onPointerUp={handleSeekEnd}
              onValueChange={handleSeekChange}
              onValueCommit={handleSeekCommit}
              step={1}
              thumbLabel="Seek"
              value={[Math.min(displayTime, sliderMax)]}
            >
              {/* Inside the seek bar, under its handle, so the handle can
                  still be dragged where it sits on a mark. */}
              <ProgressMarks marks={seekMarks} />
            </Slider>
          </div>
          <span className="min-w-10 text-right">
            {formatPlayerTime(duration)}
          </span>
        </div>
        {/* The chapter playing, where the readers name theirs, and the speed,
            which applies at once and is remembered for this Book. */}
        <div className="flex items-center justify-between gap-2 px-4 pt-1">
          <span className="min-w-0 truncate text-xs text-muted-foreground">
            {currentChapter?.title}
          </span>
          <PlaybackSpeedControl
            onChange={handleSpeedChange}
            speed={playbackSpeed}
          />
        </div>

        <div className="flex items-center justify-center gap-2 px-4 pb-3 sm:gap-4">
          {hasChapters && (
            <Button
              aria-label="Previous chapter"
              disabled={playback.previousChapterTarget == null}
              onClick={() => {
                if (playback.previousChapterTarget != null) {
                  seekTo(playback.previousChapterTarget);
                }
              }}
              size="icon"
              variant="ghost"
            >
              <SkipBack className="h-5 w-5" />
            </Button>
          )}
          <Button
            aria-label="Skip back 30 seconds"
            onClick={() => seekTo(playback.skipBackTarget)}
            size="icon"
            variant="ghost"
          >
            <RotateCcw className="h-5 w-5" />
          </Button>
          <Button
            aria-label={isPlaying ? "Pause" : "Play"}
            className={cn("h-14 w-14 rounded-full")}
            onClick={togglePlay}
            size="icon"
          >
            {isPlaying ? (
              <Pause className="h-6 w-6" />
            ) : (
              <Play className="h-6 w-6" />
            )}
          </Button>
          <Button
            aria-label="Skip forward 30 seconds"
            onClick={() => seekTo(playback.skipForwardTarget)}
            size="icon"
            variant="ghost"
          >
            <RotateCw className="h-5 w-5" />
          </Button>
          {hasChapters && (
            <Button
              aria-label="Next chapter"
              disabled={playback.nextChapterTarget == null}
              onClick={() => {
                if (playback.nextChapterTarget != null) {
                  seekTo(playback.nextChapterTarget);
                }
              }}
              size="icon"
              variant="ghost"
            >
              <SkipForward className="h-5 w-5" />
            </Button>
          )}
        </div>
      </footer>

      <BookmarkNoteDialog
        isPending={createBookmark.isPending}
        mode="add"
        onOpenChange={setAddOpen}
        onSave={handleAddBookmark}
        open={addOpen}
        seconds={addingAt}
      />
      <BookmarksSheet
        fileId={file.id}
        onJump={seekTo}
        onOpenChange={setBookmarksOpen}
        open={bookmarksOpen}
      />

      <audio {...audioEvents} preload="auto" ref={firstAudioRef} />
      {multiTrack && (
        <audio {...audioEvents} preload="auto" ref={secondAudioRef} />
      )}
    </div>
  );
}
