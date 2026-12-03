package com.shishobooks.shisho.player

import android.app.PendingIntent
import android.content.Intent
import android.os.Bundle
import androidx.annotation.OptIn
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.CommandButton
import androidx.media3.session.MediaLibraryService
import androidx.media3.session.MediaSession
import androidx.media3.session.SessionCommand
import androidx.media3.session.SessionError
import androidx.media3.session.SessionResult
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import com.google.common.util.concurrent.SettableFuture
import com.shishobooks.shisho.MainActivity
import com.shishobooks.shisho.R
import com.shishobooks.shisho.ShishoApp

/**
 * The media session the notification, headphones, Bluetooth, and the
 * system's media controls share, over the app's one player. Media3 keeps
 * the service in the foreground while it plays, so playback goes on with
 * the app in the background and the screen off.
 */
@OptIn(UnstableApi::class)
class PlaybackService : MediaLibraryService() {
    private var session: MediaLibrarySession? = null

    override fun onCreate() {
        super.onCreate()
        val app = application as ShishoApp
        // The model opens the account, and with it the player the controls
        // go to.
        val player = app.model.playback.session
        val open = PendingIntent.getActivity(
            this, 0, Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        session = MediaLibrarySession.Builder(this, player, Callback())
            .setSessionActivity(open)
            .setMediaButtonPreferences(buttons())
            .build()
            .also { built -> player.foreground = { onUpdateNotificationAsync(built, true) } }
    }

    /** Skip back and forward beside play, and the chapters in the overflow. */
    private fun buttons(): List<CommandButton> = listOf(
        CommandButton.Builder(CommandButton.ICON_SKIP_BACK_30).setPlayerCommand(Player.COMMAND_SEEK_BACK)
            .setDisplayName(resources.getQuantityString(R.plurals.back_seconds, SKIP_SECONDS, SKIP_SECONDS)).setSlots(CommandButton.SLOT_BACK).build(),
        CommandButton.Builder(CommandButton.ICON_SKIP_FORWARD_30).setPlayerCommand(Player.COMMAND_SEEK_FORWARD)
            .setDisplayName(resources.getQuantityString(R.plurals.forward_seconds, SKIP_SECONDS, SKIP_SECONDS)).setSlots(CommandButton.SLOT_FORWARD).build(),
        CommandButton.Builder(CommandButton.ICON_PREVIOUS).setSessionCommand(PREVIOUS_CHAPTER)
            .setDisplayName(getString(R.string.previous_chapter)).setSlots(CommandButton.SLOT_OVERFLOW).build(),
        CommandButton.Builder(CommandButton.ICON_NEXT).setSessionCommand(NEXT_CHAPTER)
            .setDisplayName(getString(R.string.next_chapter)).setSlots(CommandButton.SLOT_OVERFLOW).build(),
    )

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaLibrarySession? = session

    override fun onDestroy() {
        (application as ShishoApp).model.playback.session.foreground = null
        session?.release()
        session = null
        super.onDestroy()
    }

    private inner class Callback : MediaLibrarySession.Callback {
        override fun onConnect(session: MediaSession, controller: MediaSession.ControllerInfo): MediaSession.ConnectionResult =
            MediaSession.ConnectionResult.AcceptedResultBuilder(session, controller)
                .setAvailableSessionCommands(
                    MediaSession.ConnectionResult.DEFAULT_SESSION_AND_LIBRARY_COMMANDS.buildUpon().add(PREVIOUS_CHAPTER).add(NEXT_CHAPTER).build(),
                )
                .setAvailablePlayerCommands(ChapterPlayer.COMMANDS)
                .build()

        /**
         * The system's media controls resume the last File after the app or
         * the phone restarted: its card shows it, and play plays it.
         */
        override fun onPlaybackResumption(
            session: MediaSession, controller: MediaSession.ControllerInfo, isForPlayback: Boolean,
        ): ListenableFuture<MediaSession.MediaItemsWithStartPosition> {
            val controls = (application as ShishoApp).model.playback.session.controls
                ?: return Futures.immediateFailedFuture(UnsupportedOperationException("no account"))
            val result = SettableFuture.create<MediaSession.MediaItemsWithStartPosition>()
            controls.resumable { item, positionMs ->
                if (item == null) {
                    result.setException(UnsupportedOperationException("nothing to resume"))
                } else {
                    result.set(MediaSession.MediaItemsWithStartPosition(listOf(item), 0, positionMs))
                }
            }
            return result
        }

        override fun onCustomCommand(
            session: MediaSession, controller: MediaSession.ControllerInfo, customCommand: SessionCommand, args: Bundle,
        ): ListenableFuture<SessionResult> {
            val controls = (application as ShishoApp).model.playback.session.controls
            when (customCommand.customAction) {
                PREVIOUS_CHAPTER.customAction -> controls?.previousChapter()
                NEXT_CHAPTER.customAction -> controls?.nextChapter()
                else -> return Futures.immediateFuture(SessionResult(SessionError.ERROR_NOT_SUPPORTED))
            }
            return Futures.immediateFuture(SessionResult(SessionResult.RESULT_SUCCESS))
        }
    }

    private companion object {
        val PREVIOUS_CHAPTER = SessionCommand("shisho.previousChapter", Bundle.EMPTY)
        val NEXT_CHAPTER = SessionCommand("shisho.nextChapter", Bundle.EMPTY)
        const val SKIP_SECONDS = (Playback.SKIP_MS / 1000).toInt()
    }
}
