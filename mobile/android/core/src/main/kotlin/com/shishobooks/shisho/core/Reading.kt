package com.shishobooks.shisho.core

import java.util.UUID
import kotlin.math.roundToLong

// Times here are seconds since 1970, as the account database keeps them.

/**
 * One Reading Session in an ebook, timed with the web reader's rules
 * (app/libraries/readingSession.ts): time counts per page, from 5 seconds up
 * to 2 minutes a page, and five idle minutes end the session.
 *
 * Unlike the web reader's, it survives going to the background briefly:
 * backgrounding or locking ends it there, and coming back within 30 seconds
 * goes on with the same session, without counting the time away.
 */
data class ReadingSession(
    /** Names the session: every snapshot of it carries this, and the server keeps one session for it. */
    val id: String = UUID.randomUUID().toString(),
    val fileId: Long,
    val startedAt: Double,
    val startPercentage: Double,
    val lastPercentage: Double,
    /** The last input: a turn, a tap, a scroll. */
    val lastActivityAt: Double,
    /** Seconds counted on pages already left. */
    val countedSeconds: Double = 0.0,
    /** The page showing, as the reader names it. */
    val page: String,
    /** Time on the page showing before [pageSince], from before the app went away. */
    val pageElapsed: Double = 0.0,
    /** When the page showing started counting, or null while the app is away. */
    val pageSince: Double?,
    /** When the app went away, while it's away. */
    val awayAt: Double? = null,
) {
    /** Time on the page showing, up to at. */
    fun onPage(at: Double): Double = pageElapsed + (pageSince?.let { maxOf(0.0, at - it) } ?: 0.0)
}

object ReadingRules {
    const val IDLE_AFTER = 5 * 60.0
    const val MIN_PAGE = 5.0
    const val MAX_PAGE = 2 * 60.0

    /** Coming back from the background this soon goes on with the session. */
    const val RESUME_WITHIN = 30.0

    /** The time one visit to a page counts for. */
    fun pageTime(seconds: Double): Double = if (seconds < MIN_PAGE) 0.0 else minOf(seconds, MAX_PAGE)

    fun begin(fileId: Long, page: String, percentage: Double, at: Double): ReadingSession = ReadingSession(
        fileId = fileId, startedAt = at, startPercentage = percentage, lastPercentage = percentage, lastActivityAt = at, page = page,
        pageSince = at,
    )

    /**
     * The reader shows page now, after a turn or a scroll: the page left
     * counts its time. The same page again only counts as input.
     */
    fun turned(session: ReadingSession, page: String, percentage: Double, at: Double): ReadingSession {
        val touched = touched(session, at).copy(lastPercentage = percentage)
        if (page == touched.page) return touched
        return touched.copy(
            countedSeconds = touched.countedSeconds + pageTime(touched.onPage(at)), page = page, pageElapsed = 0.0, pageSince = at,
        )
    }

    /** Input that isn't a turn, such as a tap that shows the controls. */
    fun touched(session: ReadingSession, at: Double): ReadingSession = session.copy(lastActivityAt = maxOf(session.lastActivityAt, at))

    fun isIdle(session: ReadingSession, at: Double): Boolean = session.awayAt == null && at - session.lastActivityAt > IDLE_AFTER

    /** The session so far, ending at at, or null when nothing counted yet. */
    fun snapshot(session: ReadingSession, at: Double): FinishedSession? {
        val end = session.awayAt?.let { minOf(it, at) } ?: at
        val counted = session.countedSeconds + pageTime(session.onPage(end))
        val duration = counted.roundToLong()
        if (duration <= 0 || end <= session.startedAt) return null
        return FinishedSession(
            sittingId = session.id, fileId = session.fileId, startedAt = session.startedAt, endedAt = end,
            startPercentage = session.startPercentage, endPercentage = session.lastPercentage, duration = duration,
        )
    }

    /** The session, idle five minutes, ends at its last input, or two minutes into the page when that's later, as on the web. */
    fun endIdle(session: ReadingSession): FinishedSession? {
        val pageCap = session.pageSince?.let { it + MAX_PAGE - session.pageElapsed } ?: session.lastActivityAt
        return snapshot(session, maxOf(session.lastActivityAt, pageCap))
    }

    /**
     * The app went to the background, or the phone locked: the session ends
     * here, and is kept a while in case the reader comes back.
     */
    fun background(session: ReadingSession, at: Double): Pair<ReadingSession, FinishedSession?> {
        if (session.awayAt != null) return session to null
        val ended = snapshot(session, at)
        return session.copy(pageElapsed = session.onPage(at), pageSince = null, awayAt = at) to ended
    }

    /** The reader is back: the same session goes on when it was away under 30 seconds, or null when a new one starts. */
    fun foreground(session: ReadingSession, at: Double): ReadingSession? {
        val awayAt = session.awayAt ?: return session
        if (at - awayAt > RESUME_WITHIN) return null
        return session.copy(awayAt = null, pageSince = at, lastActivityAt = at)
    }
}
