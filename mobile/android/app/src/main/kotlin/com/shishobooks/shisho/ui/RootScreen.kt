package com.shishobooks.shisho.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.key
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.clearAndSetSemantics
import com.shishobooks.shisho.AppModel

/** The app: the tabs of the account showing, or signing in to one. */
@Composable
fun RootScreen(model: AppModel) {
    CompositionLocalProvider(LocalModel provides model) {
        Box(Modifier.fillMaxSize().background(Theme.background).testIds()) {
            // Another account's screens start fresh, never showing the last
            // one's rows while its own load.
            val session = model.session
            key(session?.account?.id) {
                // Covered, not gone, while adding a server, so TalkBack mustn't
                // find what's underneath.
                FadedIn(if (model.addingAccount) Modifier.clearAndSetSemantics {} else Modifier) {
                    if (session != null) MainTabs() else SignInScreen()
                }
            }
            AnimatedVisibility(
                model.addingAccount, enter = slideInVertically(tween(300)) { it }, exit = slideOutVertically(tween(250)) { it },
            ) {
                BackHandler { model.closeAddAccount() }
                SignInScreen(adding = true)
            }
        }
    }
}

@Composable
private fun FadedIn(modifier: Modifier, content: @Composable () -> Unit) {
    val alpha = remember { Animatable(0f) }
    LaunchedEffect(Unit) { alpha.animateTo(1f, tween(250)) }
    Box(modifier.fillMaxSize().graphicsLayer { this.alpha = alpha.value }) { content() }
}
