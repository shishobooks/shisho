package com.shishobooks.shisho.core

/** What this installation tells a Shisho server about itself. */
data class Installation(
    /** The installation's own id, kept across signing out and back in. */
    val id: String,
    /** The app's version and build, such as "0.1.0 (1)". */
    val appVersion: String,
    /** The hardware's name for the Device list, such as "Pixel 10 Pro". */
    val deviceName: String,
) {
    companion object {
        /** The Device surface protocol this app speaks (ADR 0020). */
        const val APP_PROTOCOL = 1

        /**
         * The first Shisho release whose Device surface speaks
         * [APP_PROTOCOL], named when a server is too old.
         */
        const val MINIMUM_SERVER_VERSION = "0.10.0"

        /** Where to update the app. A placeholder until the app is in the store. */
        const val UPDATE_URL = "https://www.shishobooks.com/docs/shisho-app"
    }
}
