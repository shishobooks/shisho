package com.shishobooks.shisho.core

/**
 * A request that failed before any of it reached the server, so the server
 * can't have acted on it, with why. Only the journal asks to tell these apart
 * ([ApiClient.journal]).
 */
class RequestNotSent(val error: ApiError) : Exception(error.message, error)

/**
 * Why a request to a Shisho server didn't succeed, in the terms the app
 * explains to the user.
 */
sealed class ApiError(message: String? = null) : Exception(message) {
    /** Whether the server turned the request away for the app protocol it named (426), either side being too old. */
    val isVersionGap: Boolean get() = this is AppTooOld || this is ServerTooOld

    /** The server's Shisho predates the Shisho app. */
    data object ServerPredatesApp : ApiError()

    /** The server needs a newer app. serverVersion is known once signed in. */
    data class AppTooOld(val serverVersion: String?) : ApiError()

    /** The app needs a newer server. */
    data class ServerTooOld(val serverVersion: String?) : ApiError()

    /** A Demo Mode server, which the app doesn't connect to. */
    data object DemoMode : ApiError()

    /** The username or password is wrong. */
    data object WrongPassword : ApiError()

    /** The account's password must be changed on the web first. */
    data object PasswordResetRequired : ApiError()

    /** The account can't read Books. */
    data object NoAccess : ApiError()

    /** The Device was revoked, or its user deactivated: sign in again. */
    data object SignedOut : ApiError()

    /**
     * The server at the account's address isn't the one the account was made
     * on, such as one set up again from scratch: sign in again.
     */
    data object ServerReplaced : ApiError()

    /**
     * Something in front of the server, such as an authentication proxy,
     * refused the request. The credential is still good.
     */
    data object BlockedByProxy : ApiError()

    /** The server couldn't be reached. */
    data class Unreachable(val reason: String) : ApiError(reason)

    /** The server's certificate isn't one the device trusts. */
    data object UntrustedCertificate : ApiError()

    /** The server sends the app to another server, which it doesn't follow. */
    data class Redirected(val server: String) : ApiError(server)

    /** The server kept asking to download again from the start. */
    data object KeepsStartingOver : ApiError()

    /** Anything else the server said. */
    data class Server(val status: Int, val said: String) : ApiError(said)
}
