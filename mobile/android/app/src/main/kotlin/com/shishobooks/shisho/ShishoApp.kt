package com.shishobooks.shisho

import android.app.Application

class ShishoApp : Application() {
    private val made = lazy { AppModel(this) }

    /** The one model, which every activity shares. Made on the main thread. */
    val model: AppModel by made

    /** The model, if the app or its media service made it already: a content provider asked first mustn't make it off the main thread. */
    val madeModel: AppModel? get() = if (made.isInitialized()) made.value else null
}
