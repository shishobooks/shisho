package com.shishobooks.shisho.ui

import androidx.activity.compose.BackHandler
import androidx.activity.compose.PredictiveBackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.tween
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.AppModel
import com.shishobooks.shisho.reader.OpenReader
import com.shishobooks.shisho.reader.PageReaderScreen
import com.shishobooks.shisho.reader.ReaderScreen
import kotlin.coroutines.cancellation.CancellationException

/** The app: the tabs of the account showing, or signing in to one. */
@Composable
fun RootScreen(model: AppModel) {
    CompositionLocalProvider(LocalModel provides model) {
        Box(Modifier.fillMaxSize().background(Theme.background).testIds()) {
            // Another account's screens start fresh, never showing the last
            // one's rows while its own load.
            val session = model.session
            val adding = remember { MutableTransitionState(model.addingAccount) }
            // The reader slides up over the tabs, as the iOS app's full-screen cover does.
            val reader = model.reader
            val reading = remember { MutableTransitionState(reader != null) }
            reading.targetState = reader != null
            // The last one shown, so it can slide away after it closes.
            var shownReader by remember { mutableStateOf(reader) }
            if (reader != null) shownReader = reader
            // And let go once it has, with its book and pictures.
            if (reading.isIdle && !reading.currentState) shownReader = null
            adding.targetState = model.addingAccount
            key(session?.account?.id) {
                // Covered, not gone, while adding a server, until it has slid
                // away (or back, when Back cuts its entrance short), so
                // TalkBack mustn't find what's underneath.
                FadedIn(if (adding.targetState || !adding.isIdle || !reading.isIdle || reading.targetState) Modifier.clearAndSetSemantics {} else Modifier) {
                    if (session != null) MainTabs() else SignInScreen()
                }
            }
            // How far a back gesture has gone: the reader shrinks with it, as
            // the system's own back preview does, and slides away on commit.
            var backProgress by remember { mutableFloatStateOf(0f) }
            LaunchedEffect(reader) { if (reader != null) backProgress = 0f }
            AnimatedVisibility(reading, enter = slideInVertically(tween(300)) { it }, exit = slideOutVertically(tween(250)) { it }) {
                shownReader?.let { shown ->
                    if (reader != null) {
                        PredictiveBackHandler { events ->
                            try {
                                events.collect { backProgress = it.progress }
                                model.closeReader()
                            } catch (error: CancellationException) {
                                backProgress = 0f
                                throw error
                            }
                        }
                    }
                    Box(
                        Modifier.graphicsLayer {
                            val scale = 1f - 0.1f * backProgress
                            scaleX = scale
                            scaleY = scale
                            shape = RoundedCornerShape(28.dp * backProgress)
                            clip = backProgress > 0f
                        },
                    ) {
                        when (shown) {
                            is OpenReader.Reflowable -> ReaderScreen(shown.model, model::closeReader)
                            is OpenReader.Pages -> PageReaderScreen(shown.model, model::closeReader)
                        }
                    }
                }
            }
            AnimatedVisibility(
                adding, enter = slideInVertically(tween(300)) { it }, exit = slideOutVertically(tween(250)) { it },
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
