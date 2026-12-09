package com.shishobooks.shisho.core

/**
 * TalkBack's adjustments of a reader's scrubber, each a few seconds from
 * the last, are one jump, so going back returns to where the run started.
 * Any other move ends the run.
 */
class AdjustmentRun(private val gapMillis: Long = GAP_MILLIS) {
    private var last: Long? = null

    /** A move at now, in milliseconds; says whether it's a jump of its own, the start of a run when adjusting. */
    fun starts(adjusting: Boolean, now: Long): Boolean {
        val starts = !adjusting || last?.let { now - it > gapMillis } != false
        last = if (adjusting) now else null
        return starts
    }

    /** Another move, such as a turn or a jump from Contents, ended the run. */
    fun end() {
        last = null
    }

    companion object {
        const val GAP_MILLIS = 3_000L
    }
}
