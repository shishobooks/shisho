package com.shishobooks.shisho.core

/**
 * Which Library the Library tab opens on for an account with none picked on
 * this device.
 */
object LibraryChoice {
    /**
     * The Library to open on, and keep as the device's pick, once a sync
     * ends for an account with no pick yet (picked null): the user's default
     * when that sync brought the first copy, as the web opens on it, or else
     * the one showing, so a default set on the web later never moves someone
     * mid-use. Null when the device already has a pick.
     */
    fun afterSync(picked: Long?, showing: Long, firstCopy: Boolean, defaultLibrary: Long?): Long? =
        if (picked != null) null else if (firstCopy) defaultLibrary ?: showing else showing
}
