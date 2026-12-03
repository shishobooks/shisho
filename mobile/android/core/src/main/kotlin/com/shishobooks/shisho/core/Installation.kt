package com.shishobooks.shisho.core

/** What this installation tells a Shisho server about itself. */
data class Installation(
    /** The installation's own id, kept across signing out and back in. */
    val id: String,
    /** The app's version and build, such as "0.1.0 (1)". */
    val appVersion: String,
    /** The device's name for the Device list, such as "Galaxy S23+". */
    val deviceName: String,
) {
    companion object {
        /** The Device surface protocol this app speaks (ADR 0020). */
        const val APP_PROTOCOL = 1

        /** The platform the Device list names the app by. */
        const val PLATFORM = "android"

        /** The longest Device name a server takes. */
        private const val MAX_DEVICE_NAME = 100

        /**
         * The device's name as its owner sees it in Settings, such as
         * "Galaxy S23+", or without one, its maker and model, since a model
         * such as Samsung's "SM-S916U" says nothing without the maker.
         */
        fun deviceName(given: String?, manufacturer: String, model: String): String {
            val named = given?.trim().orEmpty().ifEmpty {
                if (model.startsWith(manufacturer, ignoreCase = true)) model else "${manufacturer.replaceFirstChar(Char::uppercase)} $model"
            }
            // Cut by character, as the server counts, never inside an emoji.
            return if (named.codePointCount(0, named.length) <= MAX_DEVICE_NAME) named else named.substring(0, named.offsetByCodePoints(0, MAX_DEVICE_NAME))
        }

        /**
         * The first Shisho release whose Device surface speaks
         * [APP_PROTOCOL], named when a server is too old.
         */
        const val MINIMUM_SERVER_VERSION = "0.10.0"

        /** Where to update the app. A placeholder until the app is in the store. */
        const val UPDATE_URL = "https://www.shishobooks.com/docs/shisho-app"
    }
}
