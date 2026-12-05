package com.shishobooks.shisho.core

/**
 * Where an EPUB CFI points, read only as far as putting two places in order
 * needs: each step's index, and the character offset after the last. It
 * reads and orders CFIs as foliate does (parse and compare in
 * app/libraries/foliate/epubcfi.js), so the app judges two places the way
 * its reader would lay them out. A range, such as the page a reader saved,
 * spans its start up to its end; a point spans itself.
 *
 * A place is a list of paths, one per indirection (`!`), each a list of
 * steps.
 */
data class CfiSpan(val start: List<List<Step>>, val end: List<List<Step>>) {
    data class Step(val index: Int, val offset: Int? = null)

    /**
     * Whether the place point is in this span: from its start up to its end
     * in the text, since a page ends where the next starts, or at a point
     * span's place. An end at an element, as foliate ends a page at a
     * picture that shows whole, takes the element in.
     */
    fun contains(point: List<List<Step>>): Boolean {
        if (order(start, point) > 0) return false
        val toEnd = order(point, end)
        if (start == end) return toEnd == 0
        return toEnd < 0 || (toEnd == 0 && end.lastOrNull()?.lastOrNull()?.offset == null)
    }

    /** Whether either starts within the other: a place on a page a reader saved, or two pages that share some of the text. */
    fun overlaps(other: CfiSpan): Boolean = contains(other.start) || other.contains(start)

    companion object {
        /** The span cfi names, or null when it isn't a CFI. */
        fun parse(cfi: String): CfiSpan? {
            val trimmed = cfi.trim(' ', '\t')
            if (!trimmed.startsWith("epubcfi(") || !trimmed.endsWith(")") || trimmed.length < "epubcfi()".length) return null
            val chars = trimmed.substring("epubcfi(".length, trimmed.length - 1)
            // A range is a parent, a start, and an end, split by commas.
            val sections = mutableListOf(mutableListOf(mutableListOf<Step>()))
            var i = 0
            fun digits(extra: String = ""): String {
                val out = StringBuilder()
                while (i < chars.length && (chars[i] in '0'..'9' || chars[i] in extra)) {
                    out.append(chars[i])
                    i += 1
                }
                return out.toString()
            }
            while (i < chars.length) {
                val char = chars[i]
                i += 1
                when (char) {
                    '/' -> {
                        val index = digits().toIntOrNull() ?: return null
                        sections.last().last().add(Step(index))
                    }
                    ':' -> {
                        val offset = digits().toIntOrNull() ?: return null
                        val steps = sections.last().last()
                        if (steps.isEmpty()) return null
                        steps[steps.lastIndex] = steps.last().copy(offset = offset)
                    }
                    '!' -> sections.last().add(mutableListOf())
                    ',' -> sections.add(mutableListOf(mutableListOf()))
                    '[' -> {
                        // An assertion (an id, text, or side), which says
                        // nothing of where the place is. ^ escapes the
                        // character after it.
                        while (i < chars.length && chars[i] != ']') i += if (chars[i] == '^') 2 else 1
                        i += 1
                    }
                    '~' -> digits(".")
                    '@' -> digits(".:")
                    else -> return null
                }
            }
            return when (sections.size) {
                1 -> if (sections[0].all { it.isEmpty() }) null else CfiSpan(sections[0], sections[0])
                3 -> CfiSpan(join(sections[0], sections[1]), join(sections[0], sections[2]))
                else -> null
            }
        }

        /**
         * A range's parent followed by its start or end, as foliate's
         * collapse joins them: the last path of the one and the first of
         * the other are one path.
         */
        private fun join(parent: List<List<Step>>, rest: List<List<Step>>): List<List<Step>> {
            val last = parent.lastOrNull() ?: return parent + rest
            val first = rest.firstOrNull() ?: return parent + rest
            return parent.dropLast(1) + listOf(last + first) + rest.drop(1)
        }

        /**
         * Orders two places, as foliate's compare does: by each step's index
         * in turn, a shorter path first, then by the last step's offset.
         * Negative when a comes first, zero when they're the same place.
         */
        fun order(a: List<List<Step>>, b: List<List<Step>>): Int {
            for (part in 0 until maxOf(a.size, b.size)) {
                val p = a.getOrElse(part) { emptyList() }
                val q = b.getOrElse(part) { emptyList() }
                val last = maxOf(p.size, q.size) - 1
                if (last < 0) continue
                for (step in 0..last) {
                    if (step >= p.size) return -1
                    if (step >= q.size) return 1
                    val x = p[step]
                    val y = q[step]
                    if (x.index != y.index) return if (x.index < y.index) -1 else 1
                    if (step == last && x.offset != null && y.offset != null && x.offset != y.offset) {
                        return if (x.offset < y.offset) -1 else 1
                    }
                }
            }
            return 0
        }
    }
}
