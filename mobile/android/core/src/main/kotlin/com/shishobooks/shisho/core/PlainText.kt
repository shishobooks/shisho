package com.shishobooks.shisho.core

/** Text a description holds, which may be HTML, as a person sees it. */
fun plainText(text: String): String {
    if ('<' !in text) return text
    var plain = text
    for ((tag, replacement) in tags) plain = plain.replace(tag, replacement, ignoreCase = true)
    plain = plain.replace(Regex("<[^>]+>"), "")
    for ((entity, character) in entities) plain = plain.replace(entity, character)
    return plain.trim()
}

private val tags = listOf("<br>" to "\n", "<br/>" to "\n", "<br />" to "\n", "</p>" to "\n\n", "</li>" to "\n")

/** "&amp;" is last, so one that escapes another entity stays text. */
private val entities = listOf("&lt;" to "<", "&gt;" to ">", "&quot;" to "\"", "&#39;" to "'", "&nbsp;" to " ", "&amp;" to "&")
