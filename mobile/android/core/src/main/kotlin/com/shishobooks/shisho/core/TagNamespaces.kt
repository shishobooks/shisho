package com.shishobooks.shisho.core

import java.text.Normalizer

/** A tag name split by its Library's tag namespaces. */
data class SplitTag(
    /** The namespace the tag is in, as the Library lists it, or null. */
    val namespace: String?,
    /** The name to show: without the prefix when namespaced. */
    val name: String,
)

/**
 * Which tags a list or picker shows: every tag, the plain tags outside every
 * namespace, or one namespace's.
 */
sealed interface TagScope {
    data object All : TagScope
    data object Plain : TagScope
    data class Namespace(val name: String) : TagScope

    /**
     * Whether a tag in namespace, or in none for null, is in the scope. A
     * namespace compares as the server compares them, ignoring the case of
     * ASCII letters.
     */
    fun contains(namespace: String?): Boolean = when (this) {
        All -> true
        Plain -> namespace == null
        is Namespace -> namespace != null && nocase(namespace) == nocase(name)
    }
}

/** Folds text as SQLite's NOCASE does: ASCII letters only. */
fun nocase(text: String): String = buildString(text.length) {
    for (c in text) append(if (c in 'A'..'Z') c + 32 else c)
}

/** Whether text contains typed, whatever either's case or accents: "epique" finds "Épique". */
fun containsIgnoringAccents(text: String, typed: String): Boolean = folded(text).contains(folded(typed))

private val marks = Regex("\\p{Mn}+")

private fun folded(text: String): String = Normalizer.normalize(text, Normalizer.Form.NFD).replace(marks, "").lowercase()

/** One row of a Book's tags: a namespace's, or the plain tags' for null. */
data class TagRow<Tag>(val namespace: String?, val tags: List<Pair<Tag, String>>)

/**
 * Tag namespaces, as the web shows them (metadata.md, Tag Namespaces): a
 * Library lists prefixes, and a tag named "Circle: Moon Factory" is the tag
 * "Moon Factory" in Circle. Only the display changes; tag names stay whole.
 *
 * The rule is the server's (`pkg/tags/namespaces.go`), the web's
 * (`app/utils/tagNamespaces.ts`), and the iOS app's (`TagNamespaces.swift`):
 * a tag is in a namespace when its name starts with the namespace and a
 * colon, compared case-insensitively for ASCII letters only, and something
 * other than spaces follows. Change all four together.
 */
object TagNamespaces {
    fun split(tag: String, namespaces: List<String>): SplitTag {
        val folded = nocase(tag)
        for (namespace in namespaces) {
            // Folding only ASCII letters keeps every character where it was,
            // so the prefix's length is the same in the tag.
            val prefix = nocase(namespace) + ":"
            if (!folded.startsWith(prefix)) continue
            val name = tag.drop(prefix.length).trimStart(' ')
            if (name.isNotEmpty()) return SplitTag(namespace, name)
        }
        return SplitTag(null, tag)
    }

    /**
     * A Book's tags as the web's Book page lists them: the plain tags under
     * Tags, then a row for each namespace in the Library's order, leaving out
     * any with none. Each tag keeps what it came from, with the name to show.
     */
    fun <Tag> group(tags: List<Tag>, name: (Tag) -> String, namespaces: List<String>): List<TagRow<Tag>> {
        val splits = tags.map { it to split(name(it), namespaces) }
        return (listOf<String?>(null) + namespaces).map { namespace ->
            TagRow(namespace, splits.filter { it.second.namespace == namespace }.map { it.first to it.second.name })
        }.filter { it.tags.isNotEmpty() }
    }

    /**
     * Every Library's namespaces once, in order, for every Library at once:
     * the first Library to list one names it.
     */
    fun merged(lists: List<List<String>>): List<String> = lists.flatten().distinctBy(::nocase)
}
