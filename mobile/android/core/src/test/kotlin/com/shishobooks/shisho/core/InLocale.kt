package com.shishobooks.shisho.core

import java.util.Locale

/**
 * Runs block with the device set to Arabic as Egypt writes it, whose digits
 * aren't Latin, so a key, date, or SQL argument formatted for the device's
 * locale stops matching.
 */
inline fun <T> inArabicDigits(block: () -> T): T {
    val before = Locale.getDefault()
    Locale.setDefault(Locale.forLanguageTag("ar-EG"))
    try {
        return block()
    } finally {
        Locale.setDefault(before)
    }
}
