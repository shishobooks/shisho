package com.shishobooks.shisho.player

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.annotation.OptIn
import androidx.compose.runtime.snapshotFlow
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.MediaConstants
import com.shishobooks.shisho.AccountSession
import com.shishobooks.shisho.AppModel
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.CarAudiobook
import com.shishobooks.shisho.core.CarCatalog
import com.shishobooks.shisho.core.CarRow
import com.shishobooks.shisho.core.Db
import com.shishobooks.shisho.core.LibrarySummary
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.merge
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * Android Auto's browse tree: Recent (the audiobooks partway through),
 * Downloads, and Library, named as CarPlay's tabs are. It's read from the
 * account's database (`CarCatalog`), so it works offline and with the app
 * never opened on the phone, and it follows the database while a car shows
 * it. Covers come from [CarCovers]. Used on the main thread.
 */
@OptIn(UnstableApi::class)
class CarBrowser(private val context: Context, private val model: AppModel) {
    /** The root, whose children Android Auto shows as tabs. */
    fun root(): MediaItem = folder(ROOT, context.getString(R.string.app_name), Bundle().apply {
        putInt(MediaConstants.EXTRAS_KEY_CONTENT_STYLE_BROWSABLE, MediaConstants.EXTRAS_VALUE_CONTENT_STYLE_LIST_ITEM)
        putInt(MediaConstants.EXTRAS_KEY_CONTENT_STYLE_PLAYABLE, MediaConstants.EXTRAS_VALUE_CONTENT_STYLE_LIST_ITEM)
    })

    private val tabs get() = listOf(
        folder(RECENT, context.getString(R.string.recent)),
        folder(DOWNLOADS, context.getString(R.string.downloads)),
        folder(LIBRARY, context.getString(R.string.library)),
    )

    /** What's under parentId, for the car whose package is browser, or null for something that isn't there. */
    suspend fun children(parentId: String, browser: String): List<MediaItem>? {
        if (parentId == ROOT) return tabs
        val session = model.session ?: return emptyList()
        val rows = session.store.read { db -> rows(db, parentId, session) } ?: return null
        return rows.map { row ->
            when (row) {
                is CarRow.Audiobook -> audiobook(row.audiobook, session, browser)
                is CarRow.Library -> library(row.library)
            }
        }
    }

    /** The rows listed under parentId, or null for something that isn't there. */
    private fun rows(db: Db, parentId: String, session: AccountSession): List<CarRow>? = when {
        parentId == RECENT -> CarCatalog.continueListening(db, RECENT_LIMIT, session.account.deviceId).map(CarRow::Audiobook)
        parentId == DOWNLOADS -> CarCatalog.downloadedAudiobooks(db).map(CarRow::Audiobook)
        parentId == LIBRARY -> CarCatalog.libraries(db, model::sortSpec)
        parentId.startsWith(LIBRARY_PREFIX) -> parentId.removePrefix(LIBRARY_PREFIX).toLongOrNull()?.let { id ->
            CarCatalog.audiobooks(db, id, model.sortSpec(id)).map(CarRow::Audiobook)
        }
        else -> null
    }

    /** The lists a car shows, and how many cars show each, which are the ones followed. */
    private val subscribed = MutableStateFlow<Map<String, Int>>(emptyMap())

    fun subscribe(parentId: String) = subscribed.update { it + (parentId to (it[parentId] ?: 0) + 1) }

    fun unsubscribe(parentId: String) = subscribed.update { lists ->
        val left = (lists[parentId] ?: 0) - 1
        if (left > 0) lists + (parentId to left) else lists - parentId
    }

    /** The File a spoken title names, as "play Hyperion" by voice, or null for none. */
    suspend fun spoken(query: String): Long? {
        val session = model.session ?: return null
        return session.store.read { CarCatalog.spoken(it, query) }?.fileId
    }

    /** What the car says with no account signed in. */
    val signedOut: String get() = context.getString(R.string.car_signed_out)

    /** The item with mediaId, for a car asking after one it was given. */
    suspend fun item(mediaId: String, browser: String): MediaItem? {
        if (mediaId == ROOT) return root()
        tabs.firstOrNull { it.mediaId == mediaId }?.let { return it }
        val fileId = fileId(mediaId) ?: return null
        val session = model.session ?: return null
        val listed = session.store.read { db -> CarCatalog.downloadedAudiobooks(db) + CarCatalog.continueListening(db, RECENT_LIMIT, session.account.deviceId) }
        return listed.firstOrNull { it.fileId == fileId }?.let { audiobook(it, session, browser) }
    }

    /**
     * Calls changed with each list a car shows whose rows change as the
     * account's database does, and with every list when the account
     * changes, until scope ends. With no car, nothing is read.
     */
    fun watch(scope: CoroutineScope, changed: (parentId: String) -> Unit) {
        scope.launch {
            snapshotFlow { model.session }.distinctUntilChanged().collectLatest { session ->
                (listOf(ROOT) + subscribed.value.keys).distinct().forEach(changed)
                if (session == null) return@collectLatest
                subscribed.map { it.keys }.distinctUntilChanged().collectLatest { lists ->
                    val followed = lists.filter { it != ROOT }.map { parentId ->
                        session.store.observe { rows(it, parentId, session) }.distinctUntilChanged().drop(1).map { parentId }
                    }
                    if (followed.isNotEmpty()) merge(*followed.toTypedArray()).collect(changed)
                }
            }
        }
    }

    private fun folder(id: String, title: String, extras: Bundle? = null): MediaItem = MediaItem.Builder()
        .setMediaId(id)
        .setMediaMetadata(
            MediaMetadata.Builder().setTitle(title).setIsBrowsable(true).setIsPlayable(false)
                .setMediaType(MediaMetadata.MEDIA_TYPE_FOLDER_AUDIO_BOOKS).apply { extras?.let(::setExtras) }.build(),
        )
        .build()

    private fun library(library: LibrarySummary): MediaItem = folder("$LIBRARY_PREFIX${library.id}", library.name)

    /** A row for an audiobook: its Book's title, its authors and label, its own cover, and how far through it the user is. */
    private fun audiobook(book: CarAudiobook, session: AccountSession, browser: String): MediaItem {
        val detail = listOfNotNull(book.authors.ifEmpty { null }, book.label).joinToString(" · ")
        val extras = Bundle()
        book.progress?.let { progress ->
            val status = when {
                progress >= 1 -> MediaConstants.EXTRAS_VALUE_COMPLETION_STATUS_FULLY_PLAYED
                progress > 0 -> MediaConstants.EXTRAS_VALUE_COMPLETION_STATUS_PARTIALLY_PLAYED
                else -> MediaConstants.EXTRAS_VALUE_COMPLETION_STATUS_NOT_PLAYED
            }
            extras.putInt(MediaConstants.EXTRAS_KEY_COMPLETION_STATUS, status)
            extras.putDouble(MediaConstants.EXTRAS_KEY_COMPLETION_PERCENTAGE, progress)
        }
        val metadata = MediaMetadata.Builder()
            .setTitle(book.title)
            .setSubtitle(detail.ifEmpty { null })
            .setArtist(book.authors.ifEmpty { null })
            .setIsBrowsable(false)
            .setIsPlayable(true)
            .setMediaType(MediaMetadata.MEDIA_TYPE_AUDIO_BOOK)
            .setExtras(extras)
        if (book.coverVersion.isNotEmpty()) {
            val uri = CarCovers.uri(context, session.account.id, book.fileId, book.coverVersion)
            // The car reads the cover as itself, so it's let in to this one.
            context.grantUriPermission(browser, uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
            metadata.setArtworkUri(uri)
        }
        return MediaItem.Builder().setMediaId("$FILE_PREFIX${book.fileId}").setMediaMetadata(metadata.build()).build()
    }

    companion object {
        const val ROOT = "root"
        private const val RECENT = "recent"
        private const val DOWNLOADS = "downloads"
        private const val LIBRARY = "library"
        private const val LIBRARY_PREFIX = "library/"
        private const val FILE_PREFIX = "file/"

        /** The most audiobooks Recent lists, as CarPlay's does. */
        private const val RECENT_LIMIT = 100

        /** The File a playable item is, or null for anything else. */
        fun fileId(mediaId: String): Long? = mediaId.takeIf { it.startsWith(FILE_PREFIX) }?.removePrefix(FILE_PREFIX)?.toLongOrNull()
    }
}
