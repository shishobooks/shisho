package com.shishobooks.shisho.core

/**
 * Replacing a temporary password an admin set, at sign-in, so a new user
 * gets set up in the app without visiting the web. The server takes the new
 * password with the temporary one (SignInPayload.newPassword) and signs in
 * with it.
 */
object PasswordReset {
    /**
     * What a server that takes a new password at sign-in lists. One from
     * before refuses the field, so the app has the user change it on the web.
     */
    const val CAPABILITY = "password_reset"

    /** The shortest password the server takes, as on the web. */
    const val MINIMUM_LENGTH = 8

    /** The longest password the server takes, in UTF-8 bytes: all of one that bcrypt uses. */
    const val MAXIMUM_BYTES = 72

    enum class Problem { TooShort, TooLong, Mismatch }

    /**
     * What's wrong with the new password and its confirmation, checked in the
     * web's order, or null when they can be sent. Its length is counted as
     * the server counts it, in code points and in bytes.
     */
    fun problem(newPassword: String, confirmation: String): Problem? = when {
        newPassword.codePointCount(0, newPassword.length) < MINIMUM_LENGTH -> Problem.TooShort
        newPassword.toByteArray(Charsets.UTF_8).size > MAXIMUM_BYTES -> Problem.TooLong
        newPassword != confirmation -> Problem.Mismatch
        else -> null
    }
}
