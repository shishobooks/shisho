package com.shishobooks.shisho.core

import java.util.UUID

/** What this installation tells a Shisho server about itself. */
data class Installation(
    /**
     * The installation's own id, kept across signing out and back in. The
     * server takes the installation's Device back by it when it signs in
     * again.
     */
    val id: String,
    /** The app's version and build, such as "0.1.0 (1)". */
    val appVersion: String,
    /** The device's name for the Device list, such as "Galaxy S23+". */
    val deviceName: String,
) {
    companion object {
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
         * The id for an installation that has none yet. It comes from the
         * phone's [androidId], which Android keeps for each app signing key
         * until a factory reset, so deleting and reinstalling the app makes
         * the same id. The [packageName] keeps apart apps that share a key,
         * as Shisho and Shisho Dev do, and the id never shows the
         * ANDROID_ID itself. Without one, the id is [random].
         */
        fun newId(androidId: String?, packageName: String, random: () -> String): String {
            val phone = androidId?.trim().orEmpty()
            if (phone.isEmpty()) return random()
            return UUID.nameUUIDFromBytes("$packageName:$phone".toByteArray(Charsets.UTF_8)).toString()
        }

        /**
         * The first Shisho release whose Device surface speaks a protocol
         * this app does ([AppProtocol.SUPPORTED]), named when a server is
         * too old.
         */
        const val MINIMUM_SERVER_VERSION = "0.10.0"

        /** Where to update the app. A placeholder until the app is in the store. */
        const val UPDATE_URL = "https://www.shishobooks.com/docs/shisho-app"
    }
}
