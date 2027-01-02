package com.shishobooks.shisho.ui

import android.content.res.Resources
import android.text.format.Formatter
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import com.shishobooks.shisho.BuildConfig
import com.shishobooks.shisho.R
import com.shishobooks.shisho.SignInProblem
import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.core.Account
import com.shishobooks.shisho.core.ApiError
import com.shishobooks.shisho.core.BookDetail
import com.shishobooks.shisho.core.BookRelated
import com.shishobooks.shisho.core.FileTypes
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.Installation
import com.shishobooks.shisho.core.PasswordReset
import com.shishobooks.shisho.core.ProgressLeft
import com.shishobooks.shisho.core.ResourceKind
import com.shishobooks.shisho.core.ServerAddress
import com.shishobooks.shisho.core.ServerAddresses

// Core works out numbers and facts; these are the words around them, the
// same as the web's and the iOS app's.

// Counts

@Composable
@ReadOnlyComposable
fun countOf(plural: Int, count: Int): String = pluralStringResource(plural, count, count)

@Composable
@ReadOnlyComposable
fun booksCount(count: Int): String = countOf(R.plurals.books, count)

fun Resources.pages(count: Long): String = getQuantityString(R.plurals.pages, count.toInt(), count.toInt())

/** How many Tracks an audiobook File plays, as the web's `fileTrackCount`: "12 Tracks", and null for a File of one Track. */
fun Resources.tracks(count: Int): String? = if (count > 1) getQuantityString(R.plurals.tracks, count, count) else null

/** In the ballpark, since the count takes in front and back matter. */
fun Resources.words(count: Long): String = getQuantityString(R.plurals.words, count.coerceAtMost(1000).toInt(), Format.compact(count))

fun Resources.exactWords(count: Long): String = getQuantityString(R.plurals.words, count.coerceAtMost(1000).toInt(), count.toString())

/** Its one size, as "4.2 MB". */
@Composable
fun fileSize(bytes: Long): String = Formatter.formatShortFileSize(LocalContext.current, bytes)

/** text with its spaces no-break ones, so a fact like "2.0 MB" stays on one line. */
fun noBreak(text: String): String = text.replace(' ', '\u00A0')

// Ratings

/** A Rating filter's range, as the web words it; either end null is open. */
fun Resources.ratingRange(min: Int?, max: Int?): String = when {
    // Only exactly one star is singular.
    min != null && min == max -> getQuantityString(R.plurals.stars, if (min == 4) 1 else 2, Format.rating(min))
    min != null && max != null -> getString(R.string.rating_range, Format.rating(min), Format.rating(max))
    min != null -> getString(R.string.rating_from, Format.rating(min))
    max != null -> getString(R.string.rating_to, Format.rating(max))
    else -> getString(R.string.any_rating)
}

// Names

/**
 * The reader or player reading came from, as Reading Stats' places and the
 * Calendar's sessions name it: the web's or the app's reader, or player when
 * it was listening, or the device the source is.
 */
fun Resources.sourceName(source: ReadingSource, listening: Boolean): String = when (source) {
    ReadingSource.WebReader -> getString(if (listening) R.string.source_web_player else R.string.source_web_reader)
    ReadingSource.ShishoApp -> getString(if (listening) R.string.source_app_player else R.string.source_app_reader)
    ReadingSource.Kobo -> getString(R.string.source_kobo)
    ReadingSource.Koreader -> getString(R.string.source_koreader)
    ReadingSource.Audible -> getString(R.string.source_audible)
    ReadingSource.Crosspoint -> getString(R.string.source_crosspoint)
    ReadingSource.Crossink -> getString(R.string.source_crossink)
    is ReadingSource.Unknown -> source.raw
}

/** Each Reading Status as the web names it, with "none" for a Book without one. */
fun Resources.statusName(status: String): String = when (status) {
    "currently_reading" -> getString(R.string.status_currently_reading)
    "paused" -> getString(R.string.status_paused)
    "to_read" -> getString(R.string.status_to_read)
    "read" -> getString(R.string.status_read)
    "did_not_finish" -> getString(R.string.status_did_not_finish)
    "reference" -> getString(R.string.status_reference)
    "none" -> getString(R.string.no_status)
    else -> humanized(status)
}

fun Resources.sortFieldName(field: String): String = when (field) {
    "title" -> getString(R.string.sort_title)
    "author" -> getString(R.string.sort_author)
    "series" -> getString(R.string.sort_series)
    "date_added" -> getString(R.string.sort_date_added)
    "date_released" -> getString(R.string.sort_date_released)
    "page_count" -> getString(R.string.sort_page_count)
    "word_count" -> getString(R.string.sort_word_count)
    "duration" -> getString(R.string.sort_duration)
    "reading_status" -> getString(R.string.sort_reading_status)
    "rating" -> getString(R.string.sort_rating)
    "date_finished" -> getString(R.string.sort_date_finished)
    "last_read" -> getString(R.string.sort_last_read)
    else -> field
}

/** A creator's role as the web names it. */
fun Resources.roleName(role: String): String = when (role) {
    "writer" -> getString(R.string.role_writer)
    "penciller" -> getString(R.string.role_penciller)
    "inker" -> getString(R.string.role_inker)
    "colorist" -> getString(R.string.role_colorist)
    "letterer" -> getString(R.string.role_letterer)
    "cover_artist" -> getString(R.string.role_cover_artist)
    "editor" -> getString(R.string.role_editor)
    "translator" -> getString(R.string.role_translator)
    else -> humanized(role)
}

private fun humanized(name: String): String = name.split('_').joinToString(" ") { it.replaceFirstChar(Char::uppercase) }

/** An identifier's type as the web names it. */
fun identifierName(type: String): String = when (type) {
    "isbn_10" -> "ISBN-10"
    "isbn_13" -> "ISBN-13"
    "asin" -> "ASIN"
    "uuid" -> "UUID"
    "goodreads" -> "Goodreads"
    "google" -> "Google"
    else -> type.replace('_', ' ').uppercase()
}

val ResourceKind.title: Int
    get() = when (this) {
        ResourceKind.Series -> R.string.kind_series
        ResourceKind.Person -> R.string.kind_people
        ResourceKind.Genre -> R.string.kind_genres
        ResourceKind.Tag -> R.string.kind_tags
        ResourceKind.Publisher -> R.string.kind_publishers
    }

/** The web's navigation icon for it. */
val ResourceKind.icon: Lucide
    get() = when (this) {
        ResourceKind.Series -> Lucide.Layers
        ResourceKind.Person -> Lucide.Users
        ResourceKind.Genre -> Lucide.Bookmark
        ResourceKind.Tag -> Lucide.Tags
        ResourceKind.Publisher -> Lucide.Building2
    }

/** The test tag's stem, shared with the iOS app. */
val ResourceKind.tag: String get() = name.lowercase()

/** The File's label among its Book's Files, as the web's `fileLabel`. */
val BookDetail.File.label: String get() = displayName.ifEmpty { FileTypes.label(fileType) }

/** What's left of a File, "1:00:00 left", "4 pages left", or "60K words left". */
fun Resources.progressLeft(left: ProgressLeft): String = getString(
    R.string.time_left,
    when (left) {
        is ProgressLeft.Time -> Format.clock(left.seconds)
        is ProgressLeft.Pages -> pages(left.count)
        is ProgressLeft.Words -> words(left.count)
    },
)

/** What a Book's line says beside its title, as the web's related lists do. */
fun Resources.relatedMeta(meta: BookRelated.Meta): String = when (meta) {
    is BookRelated.Meta.Number -> when {
        !meta.comic -> getString(R.string.place, meta.range)
        meta.unit == "chapter" -> getString(R.string.chapter_number, meta.range)
        else -> getString(R.string.volume, meta.range)
    }
    is BookRelated.Meta.Year -> meta.year
    is BookRelated.Meta.Place -> getString(R.string.place, meta.place.toString())
}

// Servers

/**
 * The account as named by its server, everywhere notices and rows name it:
 * its first Server Address on the internet, or its first, with the port
 * unless it's the scheme's default.
 */
val Account.serverName: String get() = ServerAddresses.name(addresses)

/** serverName for text that wraps, as in a dialog's title. */
val Account.serverNameInText: String get() = ServerAddresses.wrapping(serverName)

// Problems

/** The words for each problem, in one place. */
fun Resources.message(problem: SignInProblem): String = when (problem) {
    is SignInProblem.Address -> when (problem.problem) {
        ServerAddress.Problem.Empty -> getString(R.string.address_empty)
        ServerAddress.Problem.Invalid -> getString(R.string.address_invalid)
        ServerAddress.Problem.InsecureHttp -> getString(R.string.address_insecure)
    }
    is SignInProblem.Refused -> message(problem.error)
    is SignInProblem.Canceled -> getString(R.string.error_canceled)
    is SignInProblem.Overtaken -> getString(R.string.error_overtaken)
    is SignInProblem.NotSaved -> getString(R.string.error_not_saved)
    is SignInProblem.Storage -> getString(R.string.error_storage, problem.cause?.message ?: "")
    is SignInProblem.NewPassword -> when (problem.problem) {
        PasswordReset.Problem.TooShort -> getString(R.string.password_too_short)
        PasswordReset.Problem.TooLong -> getString(R.string.password_too_long)
        PasswordReset.Problem.Mismatch -> getString(R.string.passwords_mismatch)
    }
    // Never shown: the screen asks for the new password instead.
    is SignInProblem.NeedsNewPassword -> getString(R.string.error_password_reset)
}

fun Resources.message(error: Throwable, serverVersion: String? = null): String {
    val app = "${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})"
    return when (error) {
        ApiError.ServerPredatesApp -> getString(R.string.error_server_predates_app, app, Installation.MINIMUM_SERVER_VERSION)
        is ApiError.ServerTooOld -> getString(R.string.error_server_too_old, error.serverVersion ?: serverVersion ?: getString(R.string.older_release), app)
        is ApiError.AppTooOld -> getString(R.string.error_app_too_old, app, error.serverVersion ?: serverVersion ?: getString(R.string.newer_release))
        ApiError.DemoMode -> getString(R.string.error_demo_mode)
        ApiError.WrongPassword -> getString(R.string.error_wrong_password)
        ApiError.PasswordResetRequired -> getString(R.string.error_password_reset)
        ApiError.NoAccess -> getString(R.string.error_no_access)
        ApiError.SignedOut -> getString(R.string.error_signed_out)
        ApiError.ServerReplaced -> getString(R.string.error_server_replaced)
        ApiError.BlockedByProxy -> getString(R.string.error_blocked_by_proxy)
        ApiError.UntrustedCertificate -> getString(R.string.error_untrusted)
        ApiError.KeepsStartingOver -> getString(R.string.error_keeps_starting_over)
        is ApiError.Unreachable -> getString(R.string.error_unreachable, error.reason)
        is ApiError.Redirected -> getString(R.string.error_redirected, error.server)
        is ApiError.Server -> error.said
        else -> getString(R.string.error_unknown, error.message ?: error.javaClass.simpleName)
    }
}

@Composable
@ReadOnlyComposable
fun resources(): Resources = LocalResources.current

@Composable
@ReadOnlyComposable
fun text(id: Int, vararg arguments: Any): String = stringResource(id, *arguments)
