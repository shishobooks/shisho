package com.shishobooks.shisho

import android.content.Intent

/** The account the launch names, or null without all three of its parts. */
fun harnessSignIn(intent: Intent?): HarnessSignIn? {
    fun extra(name: String) = intent?.getStringExtra(name)?.takeIf { it.isNotEmpty() }
    return HarnessSignIn(
        server = extra("harnessServer") ?: return null,
        username = extra("harnessUsername") ?: return null,
        password = extra("harnessPassword") ?: return null,
    )
}
