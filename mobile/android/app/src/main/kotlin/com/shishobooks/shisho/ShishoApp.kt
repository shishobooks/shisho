package com.shishobooks.shisho

import android.app.Application

class ShishoApp : Application() {
    /** The model, when it's made, opens the primary account rather than the one the app was on. */
    private var opensPrimary = false
    private val made = lazy { AppModel(this, opensPrimary) }

    /** The one model, which every activity shares. Made on the main thread. */
    val model: AppModel by made

    /** The model, if the app or its media service made it already: a content provider asked first mustn't make it off the main thread. */
    val madeModel: AppModel? get() = if (made.isInitialized()) made.value else null

    /**
     * The app was opened from the launcher, rather than restored by Android or
     * from the player's notification, so it opens on the primary account. A
     * model made already, as for the player, a car, or a worker, switches to
     * it; otherwise the model opens it as it's made, before anything shows.
     */
    fun openedFromLauncher() {
        if (made.isInitialized()) made.value.openPrimary() else opensPrimary = true
    }
}
