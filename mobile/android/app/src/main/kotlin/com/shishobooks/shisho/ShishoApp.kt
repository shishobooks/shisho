package com.shishobooks.shisho

import android.app.Application

class ShishoApp : Application() {
    /** The one model, which every activity shares. */
    val model: AppModel by lazy { AppModel(this) }
}
