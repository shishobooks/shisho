package com.shishobooks.shisho.player

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.KeyEvent
import androidx.annotation.OptIn
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.os.BundleCompat
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.CommandButton
import androidx.media3.session.DefaultMediaNotificationProvider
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

    /**
     * Resuming found nothing to play. A media button may have started the
     * service, which Android ends the app for unless it shows a
     * notification in time, and Media3 shows none for an empty player, so
     * a play's service shows one and takes it down at once, as Media3 does
     * for a start it can't act on.
     */
    private fun nothingToResume(isForPlayback: Boolean, why: String): ListenableFuture<MediaSession.MediaItemsWithStartPosition> {
        if (isForPlayback) {
            Handler(Looper.getMainLooper()).post {
                if (session?.player?.currentTimeline?.isEmpty != false) stopSafely()
            }
        }
        return Futures.immediateFailedFuture(UnsupportedOperationException(why))
    }

    private fun stopSafely() {
        try {
            val manager = getSystemService(NotificationManager::class.java)
            // Media3's own channel, which the player's notification uses.
            val channel = DefaultMediaNotificationProvider.DEFAULT_CHANNEL_ID
            manager.createNotificationChannel(
                NotificationChannel(channel, getString(DefaultMediaNotificationProvider.DEFAULT_CHANNEL_NAME_RESOURCE_ID), NotificationManager.IMPORTANCE_LOW),
            )
            val notification = NotificationCompat.Builder(this, channel).setSmallIcon(R.drawable.lucide_headphones).build()
            ServiceCompat.startForeground(this, STOPPING_NOTIFICATION, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK)
            ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        } catch (error: IllegalStateException) {
            // Refused the foreground with the app in the background, which
            // only a service not started by a media button is.
        } finally {
            stopSelf()
        }
    }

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
            val player = (application as ShishoApp).model.playback.session
            val controls = player.controls ?: return nothingToResume(isForPlayback, "no account")
            val result = SettableFuture.create<MediaSession.MediaItemsWithStartPosition>()
            val ask = player.asks
            controls.resumable { item, positionMs ->
                when {
                    item == null -> result.setFuture(nothingToResume(isForPlayback, "nothing to resume"))
                    // A stop or pause while the File loaded calls it off.
                    player.asks != ask -> {
                        player.dropNextPlay = isForPlayback
                        result.setFuture(nothingToResume(isForPlayback, "called off"))
                    }
                    else -> result.set(MediaSession.MediaItemsWithStartPosition(listOf(item), 0, positionMs))
                }
            }
            return result
        }

        override fun onPlayerCommandRequest(session: MediaSession, controller: MediaSession.ControllerInfo, playerCommand: Int): Int {
            commandName(playerCommand)?.let { note(session, controller, it) }
            return super.onPlayerCommandRequest(session, controller, playerCommand)
        }

        override fun onMediaButtonEvent(session: MediaSession, controllerInfo: MediaSession.ControllerInfo, intent: Intent): Boolean {
            val key = intent.extras?.let { BundleCompat.getParcelable(it, Intent.EXTRA_KEY_EVENT, KeyEvent::class.java) }
            if (key?.action == KeyEvent.ACTION_DOWN) note(session, controllerInfo, KeyEvent.keyCodeToString(key.keyCode))
            return super.onMediaButtonEvent(session, controllerInfo, intent)
        }

        override fun onCustomCommand(
            session: MediaSession, controller: MediaSession.ControllerInfo, customCommand: SessionCommand, args: Bundle,
        ): ListenableFuture<SessionResult> {
            note(session, controller, customCommand.customAction)
            val controls = (application as ShishoApp).model.playback.session.controls
            when (customCommand.customAction) {
                PREVIOUS_CHAPTER.customAction -> controls?.previousChapter()
                NEXT_CHAPTER.customAction -> controls?.nextChapter()
                else -> return Futures.immediateFuture(SessionResult(SessionError.ERROR_NOT_SUPPORTED))
            }
            return Futures.immediateFuture(SessionResult(SessionResult.RESULT_SUCCESS))
        }
    }

    /**
     * Notes in the diagnostics which control sent what, as the iOS app
     * does: a lock screen, a car, or headphones can send a command other
     * than the button they show.
     */
    private fun note(session: MediaSession, controller: MediaSession.ControllerInfo, what: String) {
        val from = if (session.isMediaNotificationController(controller)) "the notification" else controller.packageName
        (application as ShishoApp).model.logControl("control from $from: $what")
    }

    private fun commandName(command: Int): String? = when (command) {
        Player.COMMAND_PLAY_PAUSE -> "play/pause"
        Player.COMMAND_STOP -> "stop"
        Player.COMMAND_SEEK_BACK -> "skip back"
        Player.COMMAND_SEEK_FORWARD -> "skip forward"
        Player.COMMAND_SEEK_TO_PREVIOUS, Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM -> "previous track"
        Player.COMMAND_SEEK_TO_NEXT, Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM -> "next track"
        Player.COMMAND_SEEK_IN_CURRENT_MEDIA_ITEM -> "seek bar"
        Player.COMMAND_SET_MEDIA_ITEM -> "resume"
        else -> null
    }

    private companion object {
        val PREVIOUS_CHAPTER = SessionCommand("shisho.previousChapter", Bundle.EMPTY)
        val NEXT_CHAPTER = SessionCommand("shisho.nextChapter", Bundle.EMPTY)
        const val SKIP_SECONDS = (Playback.SKIP_MS / 1000).toInt()

        /** Shown for the moment the service takes to stop with nothing to play (stopSafely). */
        const val STOPPING_NOTIFICATION = DefaultMediaNotificationProvider.DEFAULT_NOTIFICATION_ID + 1
    }
}
