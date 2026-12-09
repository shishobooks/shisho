package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.JournalEventType
import com.shishobooks.shisho.api.shishoapp.JournalPageFlowPayload
import kotlinx.coroutines.CancellationException
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Paginated, a page or spread a screen, turned sideways; or scrolled, the
 * pages in one column, as a webtoon is read. A Book's, kept on the server
 * with the user's record of it.
 */
enum class PageFlow(val raw: String) {
    Paginated("paginated"),
    Scrolled("scrolled"),
    ;

    companion object {
        /** The flow named raw, or null for none or one this version doesn't know. */
        fun of(raw: String?): PageFlow? = entries.firstOrNull { it.raw == raw }
    }
}

// Page flow

/** The Page flow the user chose for bookId, here or on the web, or null while the pages' shapes pick it. */
fun pageFlow(db: Db, bookId: Long): PageFlow? = PageFlow.of(
    db.first(
        """
        SELECT COALESCE((SELECT page_flow FROM chosen_page_flows WHERE book_id = ?),
                        (SELECT page_flow FROM user_books WHERE book_id = ?))
        """,
        bookId, bookId,
    ) { it.stringOrNull(0) },
)

/**
 * Saves the Page flow the user chose for bookId: it's queued for the server,
 * which keeps it for the Book on the web too, and shows here until the feed
 * brings the Book's record back after the server took it in. A later choice
 * replaces one not yet sent.
 */
fun CatalogStore.choosePageFlow(flow: PageFlow, bookId: Long, at: Double, onFailure: (Throwable) -> Unit = {}) =
    // Queued, so a reader closed and opened again straight after reads it.
    writeQueued(onFailure) { db -> savePageFlow(db, flow, bookId, at) }

private fun savePageFlow(db: Db, flow: PageFlow, bookId: Long, at: Double) {
    val payload = journalJson.encodeToString(
        JournalPageFlowPayload.serializer(),
        JournalPageFlowPayload(bookId = bookId, pageFlow = com.shishobooks.shisho.api.models.PageFlow.of(flow.raw)),
    )
    val key = "page_flow:$bookId"
    db.execute("DELETE FROM journal WHERE coalesce_key = ? AND held_for IS NULL", key)
    val seq = append(db, JournalEventType.PageFlow, at, payload, fileId = null, coalesceKey = key, bookId = bookId)
    val eventId = db.first("SELECT event_id FROM journal WHERE seq = ?", seq) { it.string(0) }
    db.execute(
        """
        INSERT INTO chosen_page_flows (book_id, page_flow, event_id, accepted) VALUES (?, ?, ?, 0)
        ON CONFLICT (book_id) DO UPDATE SET page_flow = excluded.page_flow, event_id = excluded.event_id, accepted = 0
        """,
        bookId, flow.raw, eventId,
    )
}

// Page lists

/**
 * The pages of the CBZs the user downloads, fetched apart from the feed from
 * a server that lists them on their own (`page_lists`), so a sync never has
 * the server open every archive in a library of comics. The reader opens a
 * CBZ's copy by these names, in the server's order (ADR 0025).
 */
internal fun createPageLists(db: Db) {
    db.run(
        """
        CREATE TABLE page_lists (
            file_id INTEGER PRIMARY KEY,
            -- The File's size in the catalog when its list was fetched: one
            -- replaced with another copy has another size, and needs its
            -- list again.
            size_bytes INTEGER NOT NULL,
            pages TEXT NOT NULL
        )
        """,
    )
}

/** A File's pages, as book_files is read: its list fetched for the copy the catalog has, or the ones the feed sent. */
internal const val PAGES_COLUMN = """COALESCE((SELECT pl.pages FROM page_lists pl WHERE pl.file_id = book_files.id AND pl.size_bytes = book_files.size_bytes),
    book_files.pages)"""

/** A CBZ the device downloads, or is downloading, with no list of its pages for the copy the catalog has. */
data class PageListWant(val fileId: Long, val sizeBytes: Long)

/** The CBZs downloaded or on their way with no list for the copy the catalog has. */
fun filesNeedingPageLists(db: Db): List<PageListWant> = db.query(
    """
    SELECT bf.id, bf.size_bytes FROM book_files bf JOIN downloads d ON d.file_id = bf.id
    WHERE bf.file_type = 'cbz' AND d.state != 'failed'
        AND NOT EXISTS (SELECT 1 FROM page_lists pl WHERE pl.file_id = bf.id AND pl.size_bytes = bf.size_bytes)
    ORDER BY bf.id
    """,
) { PageListWant(it.long("id"), it.long("size_bytes")) }

/** Keeps a CBZ's pages fetched for the copy of sizeBytes, dropping the lists of Files gone from the catalog. */
suspend fun CatalogStore.savePageList(fileId: Long, sizeBytes: Long, pages: List<String>) = write { db ->
    db.execute("INSERT OR REPLACE INTO page_lists (file_id, size_bytes, pages) VALUES (?, ?, ?)", fileId, sizeBytes, namesJson(pages))
    db.execute("DELETE FROM page_lists WHERE file_id NOT IN (SELECT id FROM book_files)")
}

/**
 * Records whether the feed is asked to leave CBZs' pages out. Once it was, a
 * server that stops offering that, as one rolled back to an older release,
 * would never send the pages of the Books it already sent, so the copy
 * downloads again from the start with them.
 */
suspend fun CatalogStore.feedPagesLeftOut(leftOut: Boolean) = write { db ->
    val was = db.first("SELECT pages_left_out FROM sync_state WHERE id = 1") { it.long(0) != 0L } ?: false
    if (was == leftOut) return@write
    val state = syncState(db)
    if (was && !(state.startingOver && state.cursor == 0L)) startOver(db)
    db.execute("UPDATE sync_state SET pages_left_out = ? WHERE id = 1", leftOut)
}

/**
 * Fetches the pages of the CBZs the user downloads, from a server that lists
 * them apart from the feed (`page_lists`), so the reader can open a
 * downloaded copy offline. The feed then leaves them out, and a sync never
 * has the server open every archive in a library of comics. A server
 * without it sends them in the feed, which the reader uses instead.
 */
class PageLists(
    private val client: ApiClient,
    private val store: CatalogStore,
    private val capabilities: () -> Collection<String>,
    private val log: (String) -> Unit = {},
) {
    /** The server lists CBZs' pages apart from the feed. */
    val offered: Boolean get() = CAPABILITY in capabilities()

    /**
     * Fetches the list of each CBZ downloaded or on its way that has none for
     * its copy. One that can't be fetched now, such as a File the server
     * can't read, is tried at the next call, as after the next sync, and
     * doesn't hold up the rest; only losing the server stops it. A File that
     * timed out marks the server unreachable, so it's asked whether it's
     * still there before giving up on the rest.
     */
    suspend fun fetchMissing() {
        if (!offered) return
        // Asked while a run is under way, as each Download queued and the
        // sync do, it runs once more after it rather than alongside it.
        pending.set(true)
        while (pending.get() && running.compareAndSet(false, true)) {
            try {
                while (pending.getAndSet(false)) fetchEach()
            } finally {
                running.set(false)
            }
        }
    }

    private val pending = AtomicBoolean(false)
    private val running = AtomicBoolean(false)

    private suspend fun fetchEach() {
        val wants = wants() ?: return
        for (want in wants) {
            if (!fetch(want) && !client.reachability.allowsRequests && !client.checkServer()) return
        }
    }

    /** Whether fileId is waiting for its list from a server that lists them, as opposed to having one, if empty. */
    suspend fun needs(fileId: Long): Boolean = offered && wants()?.any { it.fileId == fileId } == true

    /** Fetches fileId's list now when it needs one, as opening it does. */
    suspend fun ensure(fileId: Long) {
        if (!offered) return
        val want = wants()?.firstOrNull { it.fileId == fileId } ?: return
        fetch(want)
    }

    private suspend fun wants(): List<PageListWant>? = try {
        store.read(::filesNeedingPageLists)
    } catch (error: CancellationException) {
        throw error
    } catch (error: Exception) {
        log("pages to fetch not read: ${describe(error)}")
        null
    }

    /** Fetches and keeps one list, and whether it could. */
    private suspend fun fetch(want: PageListWant): Boolean = try {
        val pages = client.pageList(want.fileId)
        store.savePageList(want.fileId, want.sizeBytes, pages)
        true
    } catch (error: CancellationException) {
        throw error
    } catch (error: Exception) {
        log("file ${want.fileId}: pages not fetched: ${describe(error)}")
        false
    }

    companion object {
        const val CAPABILITY = "page_lists"
    }
}
