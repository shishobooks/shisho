package com.shishobooks.shisho.core

/**
 * Which Device surface protocol the app speaks to each server (ADR 0020,
 * ADR 0037). Each account keeps the range its server accepts, read from the
 * server info, and speaks the highest protocol both accept, so one server
 * that hasn't upgraded holds back only its own account. As iOS's
 * `AppProtocol`.
 */
object AppProtocol {
    /** The protocols this version speaks. */
    val SUPPORTED = 1..2

    /**
     * What released apps before protocol 2 speak, and what an account whose
     * server hasn't said what it accepts speaks until it does.
     */
    const val FIRST = 1

    /** The first protocol whose feed lists a File's Tracks, and sends Files of several Tracks at all (ADR 0037). */
    const val TRACKS = 2

    /**
     * The capabilities protocol 1 lists that protocol 2 folds into its
     * baseline, as every protocol bump does (ADR 0020): a server lists them
     * only to an app speaking protocol 1.
     */
    val FOLDED_INTO_TRACKS: List<String> get() = listOf(PageLists.CAPABILITY, JOURNAL_OUTCOMES)

    /**
     * How long a server's accepted range is trusted before it's asked again,
     * so a server that upgraded without changing what it lists is noticed.
     */
    const val RECHECK_AFTER_SECONDS = 60 * 60.0

    /**
     * The protocol to speak to a server that accepts serverMin through
     * serverMax: the highest both sides accept. An account that doesn't know
     * its server's range yet speaks protocol 1, as released apps did. With
     * none in common it speaks its newest, and the server's 426 says which
     * side is too old.
     */
    fun choose(serverMin: Long?, serverMax: Long?): Int {
        if (serverMin == null || serverMax == null) return FIRST
        val low = maxOf(serverMin, SUPPORTED.first.toLong())
        val high = minOf(serverMax, SUPPORTED.last.toLong())
        return if (low <= high) high.toInt() else SUPPORTED.last
    }

    /**
     * What a server offers an app speaking protocol, from the list it sent
     * for that protocol: from protocol 2 on, what protocol 1 listed is part
     * of the baseline, so it's offered without being listed.
     */
    fun capabilities(listed: List<String>, protocol: Int): List<String> {
        if (protocol < TRACKS) return listed
        return FOLDED_INTO_TRACKS.filter { it !in listed } + listed
    }
}
