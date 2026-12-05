package com.shishobooks.shisho.reader

import android.view.KeyEvent
import androidx.annotation.StringRes
import com.shishobooks.shisho.R

/**
 * The reader's keyboard shortcuts, as the iOS reader's key commands, which
 * the reader, its search sheet, and the system's list of shortcuts share.
 * Those after Search only work while a search is open.
 */
enum class ReaderShortcut(@param:StringRes val label: Int, val keyCode: Int, val meta: Int) {
    Search(R.string.reader_search_in_book, KeyEvent.KEYCODE_F, KeyEvent.META_CTRL_ON),
    NextResult(R.string.reader_next_result, KeyEvent.KEYCODE_G, KeyEvent.META_CTRL_ON),
    PreviousResult(R.string.reader_previous_result, KeyEvent.KEYCODE_G, KeyEvent.META_CTRL_ON or KeyEvent.META_SHIFT_ON),
    CloseSearch(R.string.reader_close_search, KeyEvent.KEYCODE_ESCAPE, 0),
    ;

    /** Needs a search open. */
    val inSearch: Boolean get() = this != Search

    companion object {
        /** The shortcut a key press is, if any: its key with exactly its modifiers, as the system's list shows it. */
        fun of(event: KeyEvent): ReaderShortcut? {
            if (event.action != KeyEvent.ACTION_DOWN) return null
            return entries.firstOrNull { event.keyCode == it.keyCode && event.hasModifiers(it.meta) }
        }
    }
}
