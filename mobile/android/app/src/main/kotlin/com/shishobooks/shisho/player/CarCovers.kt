package com.shishobooks.shisho.player

import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.database.Cursor
import android.net.Uri
import android.os.ParcelFileDescriptor
import com.shishobooks.shisho.ShishoApp
import com.shishobooks.shisho.core.CoverFiles
import com.shishobooks.shisho.core.CoverKey
import com.shishobooks.shisho.core.CoverOwner
import java.io.FileNotFoundException
import kotlin.concurrent.thread
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Serves an audiobook's own cover to Android Auto, which loads a list's
 * artwork from a URI as itself, not from the app. Only the account signed
 * in is served, and only to a car let in to the URI (CarBrowser).
 */
class CarCovers : ContentProvider() {
    override fun onCreate(): Boolean = true

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
        val (accountId, fileId, version) = parse(uri) ?: throw FileNotFoundException(uri.toString())
        val app = context?.applicationContext as? ShishoApp ?: throw FileNotFoundException(uri.toString())
        // Asked before the app's media service started, as after the
        // process was ended, it serves nothing until the car connects.
        val session = app.madeModel?.session?.takeIf { it.account.id == accountId } ?: throw FileNotFoundException(uri.toString())
        // A cover not kept yet is fetched, which can take a while on a
        // car's connection, so the car waits on the pipe, not on this
        // call's thread, which its other calls need.
        val (read, write) = ParcelFileDescriptor.createPipe()
        thread(name = "car cover") {
            // Closed whatever happens, so the car never waits on it for good.
            ParcelFileDescriptor.AutoCloseOutputStream(write).use { output ->
                val bytes = runBlocking {
                    try {
                        withTimeoutOrNull(FETCH_WAIT_MS) { session.covers.files.bytes(CoverKey(CoverOwner.File(fileId), version), CoverFiles.sizeFor(SIZE)) }
                    } catch (error: CancellationException) {
                        throw error
                    } catch (_: Exception) {
                        null
                    }
                }
                // The car may close its end first, having moved on.
                if (bytes != null) runCatching { output.write(bytes) }
            }
        }
        return read
    }

    override fun getType(uri: Uri): String = "image/jpeg"

    override fun query(uri: Uri, projection: Array<out String>?, selection: String?, selectionArgs: Array<out String>?, sortOrder: String?): Cursor? = null

    override fun insert(uri: Uri, values: ContentValues?): Uri? = null

    override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?): Int = 0

    override fun update(uri: Uri, values: ContentValues?, selection: String?, selectionArgs: Array<out String>?): Int = 0

    companion object {
        /** The size covers are served at: a car's list and Now Playing both fit it. */
        private const val SIZE = 512

        /** How long a cover not kept yet is waited for. */
        private const val FETCH_WAIT_MS = 10_000L

        /** A File's own cover, for the account with accountId. The version keys it, so a new cover is a new URI. */
        fun uri(context: Context, accountId: String, fileId: Long, version: String): Uri = Uri.Builder()
            .scheme("content").authority("${context.packageName}.carcovers")
            .appendPath(accountId).appendPath(fileId.toString()).appendPath(version)
            .build()

        private fun parse(uri: Uri): Triple<String, Long, String>? {
            val segments = uri.pathSegments.takeIf { it.size == 3 } ?: return null
            val fileId = segments[1].toLongOrNull() ?: return null
            return Triple(segments[0], fileId, segments[2])
        }
    }
}
