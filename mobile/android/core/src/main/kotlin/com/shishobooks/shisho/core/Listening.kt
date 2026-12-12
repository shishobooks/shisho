package com.shishobooks.shisho.core

import java.util.Locale
import java.util.UUID
import kotlin.math.abs
import kotlin.math.roundToLong
import kotlinx.serialization.Serializable

// Times here are seconds since 1970, as the account database keeps them.

/**
 * One sitting of listening to a File, timed in wall-clock time while
 * playing. A pause of up to [ListeningRules.SPLIT_AFTER] keeps it going
 * without counting the pause; a longer one ends it where the pause began.
 * It's kept in the account's database as it goes, so a sitting the app was
 * killed during still becomes a Reading Session on the next launch.
 */
@Serializable
data class ListeningSitting(
    /**
     * Names the sitting's Reading Session: every snapshot of it sent on a
     * pause carries this, and the server keeps one session for it.
     */
    val id: String = UUID.randomUUID().toString(),
    val fileId: Long,
    val startedAt: Double,
    val startPercentage: Double,
    /** Time played before [playingSince]. */
    val playedSeconds: Double,
    /** When playback last started, while it plays. */
    val playingSince: Double?,
    /**
     * The last moment known to belong to the sitting: now while playing (as
     * of the last save), and the pause while paused.
     */
    val lastActiveAt: Double,
    val lastPercentage: Double,
) {
    val isPlaying: Boolean get() = playingSince != null

    /** Seconds played up to at, which counts only while playing. */
    fun played(at: Double): Double = playedSeconds + (playingSince?.let { maxOf(0.0, at - it) } ?: 0.0)
}

/**
 * A Reading Session ready for the journal: a sitting's session so far, or
 * all of it once the sitting ends.
 */
data class FinishedSession(
    /** The sitting's id, which every snapshot of its session carries. */
    val sittingId: String,
    val fileId: Long,
    val startedAt: Double,
    val endedAt: Double,
    val startPercentage: Double,
    val endPercentage: Double,
    /** Seconds played, which leaves out pauses and interruptions. */
    val duration: Long,
)

/**
 * How listening is timed, the same rules as the web player's: a session is
 * a sitting, a pause longer than five minutes splits it, and only time
 * playing counts.
 */
object ListeningRules {
    const val SPLIT_AFTER = 5 * 60.0

    /** The position is saved this often while playing, and on pause. */
    const val SAVE_INTERVAL = 5.0

    /** A place this close to a File's end is the end: playing from it starts over. */
    fun isAtEnd(seconds: Double, duration: Double): Boolean = duration > 0 && seconds >= duration - 0.5

    /**
     * Starts playing fileId at at. The current sitting goes on unless it's
     * for another File or was paused too long; then it's finished and
     * returned, to record, beside the new one.
     */
    fun play(current: ListeningSitting?, fileId: Long, at: Double, percentage: Double): Pair<ListeningSitting, FinishedSession?> {
        if (current != null && current.fileId == fileId && !isOver(current, at)) {
            return current.copy(playingSince = current.playingSince ?: at, lastActiveAt = at) to null
        }
        val ended = current?.let { finish(it, at) }
        val fresh = ListeningSitting(
            fileId = fileId, startedAt = at, startPercentage = percentage, playedSeconds = 0.0, playingSince = at,
            lastActiveAt = at, lastPercentage = percentage,
        )
        return fresh to ended
    }

    /** Notes that the sitting is still playing at at, at percentage. */
    fun tick(sitting: ListeningSitting, at: Double, percentage: Double): ListeningSitting = sitting.copy(
        lastActiveAt = if (sitting.isPlaying) maxOf(sitting.lastActiveAt, at) else sitting.lastActiveAt,
        lastPercentage = percentage,
    )

    /** Pauses the sitting at at. It goes on if playback resumes in time. */
    fun pause(sitting: ListeningSitting, at: Double, percentage: Double): ListeningSitting = sitting.copy(
        playedSeconds = sitting.played(at), playingSince = null, lastActiveAt = maxOf(sitting.lastActiveAt, at), lastPercentage = percentage,
    )

    /** Whether the sitting, paused, has been paused long enough at at to be over. */
    fun isOver(sitting: ListeningSitting, at: Double): Boolean = !sitting.isPlaying && at - sitting.lastActiveAt > SPLIT_AFTER

    /**
     * The Reading Session the sitting makes so far, ending where it was last
     * known to be going, or null when nothing was played. Sent on every
     * pause, and again when the sitting ends. at is now, for a sitting still
     * playing; a sitting found after a relaunch ends at its last save.
     */
    fun finish(sitting: ListeningSitting, at: Double? = null): FinishedSession? {
        val end = if (sitting.isPlaying) maxOf(sitting.lastActiveAt, at ?: sitting.lastActiveAt) else sitting.lastActiveAt
        val played = sitting.played(end)
        if (played < 1 || end <= sitting.startedAt) return null
        return FinishedSession(
            sittingId = sitting.id, fileId = sitting.fileId, startedAt = sitting.startedAt, endedAt = end,
            startPercentage = sitting.startPercentage, endPercentage = sitting.lastPercentage, duration = played.roundToLong(),
        )
    }
}

/**
 * A place in a File, as the server last said: seconds in an audiobook, or a
 * CFI and how far through in an ebook.
 */
data class ServerPlace(
    val seconds: Double,
    val occurredAt: Double,
    val deviceId: String?,
    val source: String,
    /** The place in an ebook's text, or null where the reader that left it gave only a percentage. */
    val cfi: String? = null,
    val percentage: Double = 0.0,
    /** The 0-based page in a Page-based File. */
    val page: Long? = null,
    /** The Device's name as its user sees it, or null for the web and for a Device deleted since. */
    val deviceName: String? = null,
) {
    /**
     * Whether other is this same move, whatever its Device is called now:
     * renaming or deleting a Device sends its places again, changed only in
     * the Device, and a place dismissed stays dismissed.
     */
    fun isSameMove(other: ServerPlace?): Boolean {
        if (other == null) return false
        // An older server sent a KOReader or Kobo place without the CFI it now gives it.
        val sameCfi = cfi == other.cfi || cfi == null || other.cfi == null
        return seconds == other.seconds && occurredAt == other.occurredAt && source == other.source && sameCfi &&
            page == other.page && percentage == other.percentage
    }
}

/** This installation's own place in a File. */
data class LocalPlace(
    val seconds: Double,
    val updatedAt: Double,
    /** Moves not yet taken in by the server are waiting in the journal. */
    val pending: Boolean,
    /**
     * When the server's place was from, as this installation knew it when it
     * first moved since its last sync, or null when the server had none.
     */
    val base: Double?,
    /**
     * Another device's place that arrived while this one had moves of its
     * own to send, kept until the user picks one: once both sent theirs, the
     * server holds only the newer.
     */
    val offer: ServerPlace? = null,
    val cfi: String? = null,
    val percentage: Double = 0.0,
    val page: Long? = null,
)

/**
 * Where a File opens, across devices (#912): the newest synced place when
 * this device hasn't moved since its last sync; its own when it has, with
 * the other place offered when another device moved too.
 */
object PlaceRules {
    /** Places closer than this are the same place. */
    const val SAME_WITHIN = 5.0

    data class Choice(val start: Double, val offer: ServerPlace?)

    /**
     * Places are compared by what this device knew of the server's place
     * when it began moving ([LocalPlace.base]), never by the phone's clock
     * against the server's.
     */
    fun open(local: LocalPlace?, server: ServerPlace?, ownDeviceId: String): Choice {
        val (useServer, offer) = decide(local, server, ownDeviceId) { s, l -> abs(s.seconds - l.seconds) > SAME_WITHIN }
        return Choice(start = if (useServer) server?.seconds ?: 0.0 else local?.seconds ?: 0.0, offer = offer)
    }

    /**
     * Where an ebook opens: a CFI in a Reflowable File, a 0-based page in a
     * Page-based one, or how far through the book when the place has only a
     * percentage.
     */
    sealed interface EbookStart {
        data class Cfi(val cfi: String) : EbookStart

        data class Page(val page: Long) : EbookStart

        data class Fraction(val fraction: Double) : EbookStart
    }

    data class EbookChoice(
        /** Where it opens, or null for the start. */
        val start: EbookStart?,
        /** How far through the book start is, which is where it opens when this copy of the book can't find the CFI. */
        val percentage: Double,
        val offer: ServerPlace?,
    )

    /** A place in an ebook: its CFI, when the reader that left it gave one, and how far through the book it is. */
    data class EbookPlace(val cfi: String?, val percentage: Double)

    /** The same rules for an ebook, whose places are CFIs, or pages in a Page-based File. */
    fun openEbook(local: LocalPlace?, server: ServerPlace?, ownDeviceId: String): EbookChoice {
        val (useServer, offer) = decide(local, server, ownDeviceId) { s, l ->
            ebookPlacesDiffer(EbookPlace(s.cfi, s.percentage), EbookPlace(l.cfi, l.percentage), s.page to l.page)
        }
        if (useServer && server != null) {
            return EbookChoice(start(server.cfi, server.page, server.percentage), server.percentage, offer)
        }
        if (local == null) return EbookChoice(null, 0.0, offer)
        return EbookChoice(start(local.cfi, local.page, local.percentage), local.percentage, offer)
    }

    private fun start(cfi: String?, page: Long?, percentage: Double): EbookStart = when {
        page != null -> EbookStart.Page(page)
        cfi != null -> EbookStart.Cfi(cfi)
        else -> EbookStart.Fraction(percentage)
    }

    /** Ebook places this close are the same place, when either has no CFI to compare. */
    const val EBOOK_SAME_WITHIN = 0.005

    /**
     * pages are each place's page in a Page-based File: two pages are the
     * same place only when they're the same page. Two places in a Reflowable
     * File are the same when one is on the other's page, as a reader saves
     * its page as a range: going there wouldn't move the reader. Readers
     * measure how far through a book they are each in their own way
     * (KOReader counts its pages), so percentages are only the last resort,
     * for a place without a CFI.
     */
    fun ebookPlacesDiffer(a: EbookPlace, b: EbookPlace, pages: Pair<Long?, Long?> = null to null): Boolean {
        val (first, second) = pages
        if (first != null && second != null) return first != second
        if (a.cfi != null && a.cfi == b.cfi) return false
        val spanA = a.cfi?.let(CfiSpan::parse)
        val spanB = b.cfi?.let(CfiSpan::parse)
        if (spanA != null && spanB != null) return !spanA.overlaps(spanB)
        return abs(a.percentage - b.percentage) >= EBOOK_SAME_WITHIN
    }

    /**
     * Which side's place a File opens at, and the other device's place to
     * offer instead. differs says whether a server place and a local one are
     * different places.
     */
    private fun decide(
        local: LocalPlace?, server: ServerPlace?, ownDeviceId: String, differs: (ServerPlace, LocalPlace) -> Boolean,
    ): Pair<Boolean, ServerPlace?> {
        if (server == null) return false to local?.offer
        if (local == null) return true to null
        local.offer?.let { offer -> return false to offer.takeIf { differs(it, local) } }
        // Another device moved since this one began moving. A place this
        // device already knew is older than its own moves, as when the feed
        // hasn't brought back its last move yet.
        val movedElsewhere = server.deviceId != ownDeviceId && server.occurredAt > (local.base ?: Double.NEGATIVE_INFINITY)
        if (!local.pending) return movedElsewhere to null
        return false to server.takeIf { movedElsewhere && differs(it, local) }
    }

    /**
     * A place that arrives while listening is only ever offered: when
     * another device moved after the place the player knew when it opened
     * the File, somewhere else.
     */
    fun offerDuringListening(server: ServerPlace?, at: Double, known: Double?, ownDeviceId: String): ServerPlace? =
        server?.takeIf {
            it.deviceId != ownDeviceId && it.occurredAt > (known ?: Double.NEGATIVE_INFINITY) && abs(it.seconds - at) > SAME_WITHIN
        }

    /**
     * The same for an ebook, where the reader is at a CFI, or at page in a
     * Page-based File. sentTo is the place the reader was sent to, opening
     * the book or from the offer, while they haven't moved from it: the
     * screen can land a few lines past it, as a scrolled book does, and this
     * device's own place, come back from a device that went there, would
     * otherwise be offered back.
     */
    fun offerWhileReading(
        server: ServerPlace?, at: EbookPlace, page: Long? = null, sentTo: String? = null, known: Double?, ownDeviceId: String,
    ): ServerPlace? = server?.takeIf {
        it.deviceId != ownDeviceId && it.occurredAt > (known ?: Double.NEGATIVE_INFINITY) &&
            ebookPlacesDiffer(EbookPlace(it.cfi, it.percentage), at, it.page to page) && !overlap(it.cfi, sentTo)
    }

    /** Whether two CFIs share some of the book: a point on a page, or two pages that overlap. False when either isn't a CFI. */
    private fun overlap(a: String?, b: String?): Boolean {
        val first = a?.let(CfiSpan::parse) ?: return false
        val second = b?.let(CfiSpan::parse) ?: return false
        return first.overlaps(second)
    }

    /**
     * The place to save for page, a reader's page as a range CFI, after a
     * jump to another device's place target: target itself while the page
     * holds it. Saved as the page, the place would go back to the other
     * device as the top of this page, a little before its own, and the
     * readers would move each other back a little at each handoff. Null once
     * the page doesn't hold it, as after a turn.
     */
    fun arrived(page: String?, goingTo: String): String? = goingTo.takeIf { overlap(page, goingTo) }
}

/** A chapter of an audiobook, from Shisho's chapter list (ADR 0022). */
data class AudioChapter(val title: String, val start: Double)

object AudioChapters {
    /**
     * The index of the chapter playing at seconds, or null without chapters.
     * A chapter counts from a quarter second before its start, so a seek to
     * its start lands in it.
     */
    fun index(seconds: Double, chapters: List<AudioChapter>): Int? {
        if (chapters.isEmpty()) return null
        return chapters.indexOfLast { it.start <= seconds + 0.25 }.coerceAtLeast(0)
    }

    /**
     * The chapter's title, or null when it has none, for the player to name
     * by its number instead. Never its number beside its title, which can
     * disagree with it, as "2. Chapter 1" after an introduction.
     */
    fun title(index: Int, chapters: List<AudioChapter>): String? = chapters[index].title.trim().ifEmpty { null }

    /** Where chapter index ends: the next one's start, or the end. */
    fun end(index: Int, chapters: List<AudioChapter>, duration: Double): Double =
        if (index + 1 < chapters.size) chapters[index + 1].start else duration

    /**
     * Where "previous chapter" goes from seconds: the start of this chapter,
     * or of the one before when this one started under three seconds ago.
     */
    fun previousTarget(seconds: Double, chapters: List<AudioChapter>): Double {
        val index = index(seconds, chapters) ?: return 0.0
        if (seconds - chapters[index].start > 3 || index == 0) return chapters[index].start
        return chapters[index - 1].start
    }

    /** Where "next chapter" goes from seconds, or null in the last chapter. */
    fun nextTarget(seconds: Double, chapters: List<AudioChapter>): Double? {
        val index = index(seconds, chapters) ?: return null
        return chapters.getOrNull(index + 1)?.start
    }
}

/** Playback speed, in the web player's 0.1 steps. */
object PlaybackSpeed {
    val range = 0.5..4.0
    const val STEP = 0.1

    fun clamp(rate: Double): Double = Math.round(rate.coerceIn(range) * 10) / 10.0

    /** The speed as the web player writes it, such as "1.4x". */
    fun label(rate: Double): String = String.format(Locale.ROOT, "%.1fx", rate)

    /** How long playing from seconds to end takes at rate, never below nothing. */
    fun timeLeft(seconds: Double, end: Double, rate: Double): Double = maxOf(0.0, end - seconds) / rate
}

/**
 * Going back a little after a long pause, so the listener picks up the
 * thread. The longer the pause, the further back.
 */
object SmartRewind {
    fun seconds(afterPause: Double): Double = when {
        afterPause < 60 -> 0.0
        afterPause < 10 * 60 -> 5.0
        afterPause < 3600 -> 10.0
        else -> 20.0
    }

    /**
     * Where playing again starts: back from position by the pause since
     * pausedAt, never before the start. With no pause noted, as once the
     * listener chose a place, it plays from position.
     */
    fun resumeAt(position: Double, pausedAt: Double?, now: Double): Double =
        pausedAt?.let { maxOf(0.0, position - seconds(now - it)) } ?: position
}

/**
 * The system taking the player's audio away for a while, as a call does,
 * and giving it back, as the iOS app handles an interruption. One that
 * begins while playing pauses as the listener's pause does, so the place is
 * saved, the session so far goes out, and smart rewind counts from then;
 * its end plays again. Audio taken for good, as by another player, or the
 * headphones unplugged, pauses and stays paused.
 */
class AudioInterruption {
    /** Playing when the interruption underway began, so its end plays again. */
    var resumes = false
        private set

    /** The audio was taken for a while. Returns whether to pause, which it does only when playing. */
    fun began(playing: Boolean): Boolean {
        resumes = playing
        return playing
    }

    /** The audio was given back. Returns whether to play again, once. */
    fun ended(): Boolean = resumes.also { resumes = false }

    /** The audio was taken for good. Returns whether to pause; it never plays again by itself. */
    fun lost(playing: Boolean): Boolean {
        resumes = false
        return playing
    }

    /** The listener played, or the File closed: the interruption's end leaves it be. */
    fun forget() {
        resumes = false
    }
}

/** When a stream that stopped with an error is played again on its own: once per failure. */
object StreamStopRules {
    /** How long after a failure the player may play again on its own. */
    const val WINDOW = 5.0

    /** How far listening must get past the last failure for the next to be a failure of its own. */
    const val PROGRESS = 2.0

    /**
     * Whether a stop at position is a failure of its own, with its own
     * retry, rather than the last one again: one failure is reported several
     * times in a row, and a stream that can't play fails at the same place
     * each time it's played again.
     */
    fun isNew(at: Double, position: Double, last: Pair<Double, Double>?): Boolean {
        if (last == null) return true
        return at - last.first > WINDOW && abs(position - last.second) > PROGRESS
    }
}

/**
 * The player's settings on this installation: skip lengths and smart rewind
 * are the same for every account, and speed is each File's, since it suits
 * the narrator: a Book's two audiobooks are often read by different people.
 */
class PlayerSettings(private val settings: Settings) {
    /** How far back the skip back buttons go, in the app, the notification, headphones, and the car. */
    var skipBack: Double
        get() = skip(settings.string(SKIP_BACK_KEY)?.toDoubleOrNull() ?: 0.0)
        set(value) = settings.set(SKIP_BACK_KEY, skip(value).toString())

    var skipForward: Double
        get() = skip(settings.string(SKIP_FORWARD_KEY)?.toDoubleOrNull() ?: 0.0)
        set(value) = settings.set(SKIP_FORWARD_KEY, skip(value).toString())

    /** Going back a little after a long pause: on unless turned off. */
    var smartRewind: Boolean
        get() = settings.string(SMART_REWIND_KEY) != "false"
        set(value) = settings.set(SMART_REWIND_KEY, value.toString())

    /** Now Playing's bar spans the whole File rather than the chapter. */
    var scrubsWholeBook: Boolean
        get() = settings.string(SCRUBS_WHOLE_BOOK_KEY) == "true"
        set(value) = settings.set(SCRUBS_WHOLE_BOOK_KEY, value.toString())

    /** The File's own speed on this installation; a new File starts at 1x. */
    fun rate(account: AccountData, fileId: Long): Double =
        settings.string(account.speedKey(fileId))?.toDoubleOrNull()?.takeIf { it > 0 }?.let(PlaybackSpeed::clamp) ?: 1.0

    fun setRate(account: AccountData, fileId: Long, rate: Double) = settings.set(account.speedKey(fileId), PlaybackSpeed.clamp(rate).toString())

    companion object {
        /** The skip lengths offered. */
        val skipLengths = listOf(5.0, 10.0, 15.0, 30.0, 45.0, 60.0, 75.0, 90.0)
        const val DEFAULT_SKIP = 30.0
        private const val SKIP_BACK_KEY = "player.skipBack"
        private const val SKIP_FORWARD_KEY = "player.skipForward"
        private const val SMART_REWIND_KEY = "player.smartRewind"
        private const val SCRUBS_WHOLE_BOOK_KEY = "player.scrubsWholeBook"

        /** A length offered, or the default for anything else. */
        fun skip(seconds: Double): Double = if (seconds in skipLengths) seconds else DEFAULT_SKIP
    }
}

/** The sleep timer: off, counting down a length of listening, or stopping at the end of the chapter playing. */
sealed interface SleepTimer {
    data object Off : SleepTimer

    /** Counts only time played, so a pause doesn't run it out. */
    data class Counting(val length: Double, val left: Double) : SleepTimer

    data object EndOfChapter : SleepTimer
}

object SleepTimerRules {
    /** The lengths offered, in seconds. */
    val lengths = listOf(5, 10, 15, 30, 45, 60).map { it * 60.0 }

    /** The last seconds fade out, so stopping doesn't jolt the listener awake. */
    const val FADE_OVER = 10.0

    /** The timer after seconds more were played, and whether it ran out. */
    fun played(timer: SleepTimer, seconds: Double): Pair<SleepTimer, Boolean> {
        if (timer !is SleepTimer.Counting) return timer to false
        val remaining = timer.left - maxOf(0.0, seconds)
        if (remaining <= 0) return SleepTimer.Off to true
        return timer.copy(left = remaining) to false
    }

    /** A shake starts the length over. */
    fun extended(timer: SleepTimer): SleepTimer = if (timer is SleepTimer.Counting) timer.copy(left = timer.length) else timer

    /** How loud playback is while the timer runs: full until the last seconds, then fading to nothing. */
    fun volume(timer: SleepTimer): Float {
        if (timer !is SleepTimer.Counting || timer.left >= FADE_OVER) return 1f
        return (maxOf(0.0, timer.left) / FADE_OVER).toFloat()
    }

    /**
     * Where an end of chapter timer set at position stops: the next chapter
     * start after it, or the end of the File in the last chapter or without
     * chapters. It's the next start strictly after, not the end of the
     * chapter the player shows, which counts from a moment before its start:
     * just before a boundary, that boundary is the one to stop at.
     */
    fun chapterEnd(position: Double, chapters: List<AudioChapter>, duration: Double): Double =
        chapters.firstOrNull { it.start > position }?.start ?: duration
}

/** How many of a File's authors and narrators the player names before "+N more": two of each, unless the user asked for everyone. */
object PlayerPeople {
    const val SHOWN = 2

    data class Cut(
        /** How many authors, and how many narrators, show. */
        val limit: Int,
        /** How many more there are, which "+N more" shows. */
        val hidden: Int,
        /** Everyone shows, and there are more than the first few: "Show less" cuts them again. */
        val collapsible: Boolean,
    )

    fun cut(authors: Int, narrators: Int, all: Boolean): Cut {
        val limit = if (all) Int.MAX_VALUE else SHOWN
        return Cut(limit, maxOf(0, authors - limit) + maxOf(0, narrators - limit), all && (authors > SHOWN || narrators > SHOWN))
    }
}
