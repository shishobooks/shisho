package com.shishobooks.shisho.core

import kotlin.math.floor

/**
 * When the app syncs while the player is open with the app in front, so a
 * place another device sends arrives as the player's offer without leaving
 * the app. Times are seconds since the epoch.
 */
object OpenBookSyncRules {
    /** The first sync after opening, long enough for an e-reader just put down to have sent its place. */
    const val FIRST = 30.0

    /** Then one this often. */
    const val EVERY = 120.0

    /**
     * When the next sync is due after now, or null for none. openedAt is
     * when the player opened, or when the app came back in front with it
     * open; null when it isn't. A wake that's late, as after the phone was
     * busy, catches up with one sync, not one for each missed.
     */
    fun nextSync(openedAt: Double?, foreground: Boolean, now: Double): Double? {
        if (openedAt == null || !foreground) return null
        val elapsed = now - openedAt
        if (elapsed < FIRST) return openedAt + FIRST
        val done = floor((elapsed - FIRST) / EVERY)
        return openedAt + FIRST + (done + 1) * EVERY
    }
}
