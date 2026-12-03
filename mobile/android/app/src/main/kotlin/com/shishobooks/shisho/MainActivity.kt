package com.shishobooks.shisho

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.core.splashscreen.SplashScreen.Companion.installSplashScreen
import com.shishobooks.shisho.core.TabNavigation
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
        if (savedInstanceState == null) harnessSignIn(intent)?.let(model::harnessSignIn)
        setContent {
            ShishoTheme { RootScreen(model) }
        }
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
