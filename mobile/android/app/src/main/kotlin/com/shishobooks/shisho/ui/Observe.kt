package com.shishobooks.shisho.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import com.shishobooks.shisho.AppModel
import com.shishobooks.shisho.core.Db

val LocalModel = staticCompositionLocalOf<AppModel> { error("no model") }

/**
 * What a page last read, kept while it's under others, so going back to it
 * shows it at once, where it was scrolled to.
 */
class PageValues {
    internal val read = mutableMapOf<String, Any?>()
}

/** Every page's values, by its key, for as long as it's on a tab's stack. */
class PagesValues {
    private val pages = mutableMapOf<String, PageValues>()

    fun of(key: String): PageValues = pages.getOrPut(key) { PageValues() }

    fun keepOnly(keys: Set<String>) {
        pages.keys.retainAll(keys)
    }
}

val LocalPageValues = staticCompositionLocalOf<PageValues?> { null }

/**
 * What read finds in the account's copy of the catalog, kept current as
 * syncs land, or null until it's first read. It's read again whenever keys
 * change, showing what was there until then. name sets it apart from what
 * else its page reads.
 */
@Composable
fun <T> observed(name: String, vararg keys: Any?, read: (Db) -> T): State<T?> {
    val store = LocalModel.current.session?.store
    val page = LocalPageValues.current
    val state = remember(store, page, name) {
        @Suppress("UNCHECKED_CAST")
        mutableStateOf(page?.read?.get(name) as T?)
    }
    LaunchedEffect(store, name, *keys) {
        store?.observe(read)?.collect {
            state.value = it
            page?.read?.set(name, it)
        }
    }
    return state
}
