package com.shishobooks.shisho

import android.annotation.SuppressLint
import android.content.Intent
import android.os.Bundle
import android.view.KeyEvent
import android.view.KeyboardShortcutGroup
import android.view.KeyboardShortcutInfo
import android.view.Menu
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.core.splashscreen.SplashScreen.Companion.installSplashScreen
import com.shishobooks.shisho.core.TabNavigation
import com.shishobooks.shisho.reader.OpenReader
import com.shishobooks.shisho.reader.ReaderShortcut
import com.shishobooks.shisho.ui.RootScreen
import com.shishobooks.shisho.ui.ShishoTheme
import kotlinx.serialization.json.Json

class MainActivity : ComponentActivity() {
    private val model get() = (application as ShishoApp).model

    override fun onCreate(savedInstanceState: Bundle?) {
        installSplashScreen()
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        // Where the user was, when Android ended the app in the background.
        savedInstanceState?.getString(NAVIGATION)?.let { saved ->
            val navigation = runCatching { Json.decodeFromString(TabNavigation.serializer(), saved) }.getOrNull()
            if (navigation != null) model.restoreNavigation(savedInstanceState.getString(ACCOUNT), navigation)
        }
        if (savedInstanceState == null) {
            // Opened from the launcher, not restored or from the player's
            // notification, the app opens on the primary account.
            if (intent?.hasCategory(Intent.CATEGORY_LAUNCHER) == true) model.openPrimary()
            harnessSignIn(intent)?.let(model::harnessSignIn)
        }
        setContent {
            ShishoTheme { RootScreen(model) }
        }
    }

    /**
     * The reader's shortcuts come first, whichever of its views has the key
     * focus, as a book's page does. This is Activity's own override point;
     * ComponentActivity only marks its override as internal to androidx.
     */
    @SuppressLint("RestrictedApi")
    override fun dispatchKeyEvent(event: KeyEvent): Boolean = (model.reader as? OpenReader.Reflowable)?.model?.onKey?.invoke(event) == true || super.dispatchKeyEvent(event)

    /** The reader's shortcuts in the system's list of them, as iOS lists its key commands. */
    override fun onProvideKeyboardShortcuts(data: MutableList<KeyboardShortcutGroup>, menu: Menu?, deviceId: Int) {
        super.onProvideKeyboardShortcuts(data, menu, deviceId)
        val reader = (model.reader as? OpenReader.Reflowable)?.model ?: return
        val searching = reader.search.state.value.active
        val shortcuts = ReaderShortcut.entries.filter { !it.inSearch || searching }.map { KeyboardShortcutInfo(getString(it.label), it.keyCode, it.meta) }
        data += KeyboardShortcutGroup(getString(R.string.reader_shortcuts), shortcuts)
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString(NAVIGATION, Json.encodeToString(TabNavigation.serializer(), model.navigation))
        outState.putString(ACCOUNT, model.session?.account?.id)
    }

    private companion object {
        const val NAVIGATION = "navigation"
        const val ACCOUNT = "account"
    }
}
