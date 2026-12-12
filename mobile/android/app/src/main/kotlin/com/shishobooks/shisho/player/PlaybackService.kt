package com.shishobooks.shisho.player

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.service.media.MediaBrowserService
import android.view.KeyEvent
import androidx.annotation.OptIn
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.os.BundleCompat
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.CommandButton
import androidx.media3.session.DefaultMediaNotificationProvider
import androidx.media3.session.LibraryResult
import androidx.media3.session.MediaLibraryService
import androidx.media3.session.MediaSession
import androidx.media3.session.SessionCommand
import androidx.media3.session.SessionError
import androidx.media3.session.SessionResult
import com.google.common.collect.ImmutableList
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import com.google.common.util.concurrent.SettableFuture
import com.shishobooks.shisho.BuildConfig
import com.shishobooks.shisho.MainActivity
import com.shishobooks.shisho.R
import com.shishobooks.shisho.ShishoApp
import com.shishobooks.shisho.core.CarConnections
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.describe
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

/**
 * The media session the notification, headphones, Bluetooth, the system's
 * media controls, and Android Auto share, over the app's one player. Media3
 * keeps the service in the foreground while it plays, so playback goes on
 * with the app in the background and the screen off. Android Auto browses
 * the audiobooks through it (CarBrowser), with the app never opened.
 */
@OptIn(UnstableApi::class)
class PlaybackService : MediaLibraryService() {
    private var session: MediaLibrarySession? = null
    private val scope = MainScope()
    private lateinit var car: CarBrowser

    /** The cars connected, so the app syncs as the first comes and the last goes, as CarPlay does on iOS. */
    private val cars = CarConnections<MediaSession.ControllerInfo>()

    /**
     * Android Auto, on the phone or built into the car. It browses and
     * controls the older way, so it connects through Media3's legacy stub,
     * which says when it comes but never when it goes ([onUnbind] does).
     */
    private fun isCar(session: MediaSession, controller: MediaSession.ControllerInfo) =
        session.isAutoCompanionController(controller) || session.isAutomotiveController(controller)

    override fun onCreate() {
        super.onCreate()
        val app = application as ShishoApp
        // The model opens the account, and with it the player the controls
        // go to.
        val player = app.model.playback.session
        car = CarBrowser(this, app.model)
        val open = PendingIntent.getActivity(
            this, 0, Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        session = MediaLibrarySession.Builder(this, player, Callback())
            .setSessionActivity(open)
            .setMediaButtonPreferences(buttons())
            .build()
            .also { built -> player.foreground = { onUpdateNotificationAsync(built, true) } }
        // The skip buttons show the listener's lengths, changed in Now Playing.
        player.onSkipLengthsChanged = { session?.setMediaButtonPreferences(buttons()) }
        car.watch(scope) { parentId -> session?.notifyChildrenChanged(parentId, Int.MAX_VALUE, null) }
    }

    /** Skip back and forward beside play, by the listener's lengths, and the chapters in the overflow. */
    private fun buttons(): List<CommandButton> {
        val playback = (application as ShishoApp).model.playback
        val back = playback.skipBack.toInt()
        val forward = playback.skipForward.toInt()
        return listOf(
            CommandButton.Builder(backIcon(back)).setPlayerCommand(Player.COMMAND_SEEK_BACK)
                .setDisplayName(resources.getQuantityString(R.plurals.back_seconds, back, back)).setSlots(CommandButton.SLOT_BACK).build(),
            CommandButton.Builder(forwardIcon(forward)).setPlayerCommand(Player.COMMAND_SEEK_FORWARD)
                .setDisplayName(resources.getQuantityString(R.plurals.forward_seconds, forward, forward)).setSlots(CommandButton.SLOT_FORWARD).build(),
            CommandButton.Builder(CommandButton.ICON_PREVIOUS).setSessionCommand(PREVIOUS_CHAPTER)
                .setDisplayName(getString(R.string.previous_chapter)).setSlots(CommandButton.SLOT_OVERFLOW).build(),
            CommandButton.Builder(CommandButton.ICON_NEXT).setSessionCommand(NEXT_CHAPTER)
                .setDisplayName(getString(R.string.next_chapter)).setSlots(CommandButton.SLOT_OVERFLOW).build(),
        )
    }

    /** The system's icon for a skip back by seconds, numbered where it has one. */
    private fun backIcon(seconds: Int) = when (seconds) {
        5 -> CommandButton.ICON_SKIP_BACK_5
        10 -> CommandButton.ICON_SKIP_BACK_10
        15 -> CommandButton.ICON_SKIP_BACK_15
        30 -> CommandButton.ICON_SKIP_BACK_30
        else -> CommandButton.ICON_SKIP_BACK
    }

    private fun forwardIcon(seconds: Int) = when (seconds) {
        5 -> CommandButton.ICON_SKIP_FORWARD_5
        10 -> CommandButton.ICON_SKIP_FORWARD_10
        15 -> CommandButton.ICON_SKIP_FORWARD_15
        30 -> CommandButton.ICON_SKIP_FORWARD_30
        else -> CommandButton.ICON_SKIP_FORWARD
    }

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaLibrarySession? = session

    /**
     * A car that browses the older way, as Android Auto does, goes without
     * Media3 saying so. Android unbinds the service once the last such car
     * has gone, and the lists those cars showed stop being followed. While
     * another such car stays, the lists of one that left stay followed too.
     * True asks Android to unbind again after the next car comes and goes:
     * with false, it never calls this again while the service lives.
     */
    override fun onUnbind(intent: Intent?): Boolean {
        if (intent?.action != MediaBrowserService.SERVICE_INTERFACE) return super.onUnbind(intent)
        car.subscriptions.disconnected { it.controllerVersion == MediaSession.ControllerInfo.LEGACY_CONTROLLER_VERSION }
        // Its controls, which connect apart on older Androids, went with it.
        if (cars.disconnected { it.controllerVersion == MediaSession.ControllerInfo.LEGACY_CONTROLLER_VERSION }) {
            (application as ShishoApp).model.carDisconnected()
        }
        return true
    }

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
        scope.cancel()
        (application as ShishoApp).model.playback.session.foreground = null
        (application as ShishoApp).model.playback.session.onSkipLengthsChanged = null
        session?.release()
        session = null
        super.onDestroy()
    }

    private inner class Callback : MediaLibrarySession.Callback {
        /**
         * This app and the system's own apps, Android Auto and the Assistant
         * among them, browse the account's audiobooks and pick one. Other
         * apps the system trusts with media, such as a watch's, control
         * what plays, and any other app only sees it.
         */
        override fun onConnect(session: MediaSession, controller: MediaSession.ControllerInfo): MediaSession.ConnectionResult {
            val own = controller.packageName == packageName
            val system = isSystemApp(controller.packageName)
            val result = MediaSession.ConnectionResult.AcceptedResultBuilder(session, controller)
            when {
                // A debug build lets in test apps, such as Google's media controller test.
                own || (system && controller.isPackageNameVerified) || BuildConfig.DEBUG -> result
                    .setAvailableSessionCommands(MediaSession.ConnectionResult.DEFAULT_SESSION_AND_LIBRARY_COMMANDS.buildUpon().add(PREVIOUS_CHAPTER).add(NEXT_CHAPTER).build())
                    .setAvailablePlayerCommands(ChapterPlayer.COMMANDS)
                // Before Android 13 a car's controls connect apart from its
                // browsing, under a name Media3 can't verify.
                controller.isTrusted || system -> result
                    .setAvailableSessionCommands(MediaSession.ConnectionResult.DEFAULT_SESSION_COMMANDS.buildUpon().add(PREVIOUS_CHAPTER).add(NEXT_CHAPTER).build())
                    .setAvailablePlayerCommands(ChapterPlayer.COMMANDS)
                else -> {
                    log("${controller.packageName} only sees what's playing")
                    result.setAvailableSessionCommands(MediaSession.ConnectionResult.DEFAULT_UNTRUSTED_SESSION_COMMANDS)
                        .setAvailablePlayerCommands(MediaSession.ConnectionResult.DEFAULT_UNTRUSTED_PLAYER_COMMANDS)
                }
            }
            if (isCar(session, controller) && cars.connected(controller)) (application as ShishoApp).model.carConnected()
            return result.build()
        }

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
                    // Another account took over while it loaded; the play
                    // that follows mustn't start that account's File.
                    player.controls !== controls -> {
                        player.dropNextPlay = isForPlayback
                        result.setFuture(nothingToResume(isForPlayback, "account changed"))
                    }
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

        override fun onGetLibraryRoot(
            session: MediaLibrarySession, browser: MediaSession.ControllerInfo, params: LibraryParams?,
        ): ListenableFuture<LibraryResult<MediaItem>> = Futures.immediateFuture(
            // Signed out, the car says how to list the audiobooks.
            if ((application as ShishoApp).model.session == null) {
                LibraryResult.ofError(SessionError(SessionError.ERROR_SESSION_AUTHENTICATION_EXPIRED, car.signedOut))
            } else {
                LibraryResult.ofItem(car.root(), params)
            },
        )

        override fun onGetChildren(
            session: MediaLibrarySession, browser: MediaSession.ControllerInfo, parentId: String, page: Int, pageSize: Int, params: LibraryParams?,
        ): ListenableFuture<LibraryResult<ImmutableList<MediaItem>>> = answer {
            val children = try {
                car.children(parentId, browser.packageName, page, pageSize)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("Android Auto couldn't list $parentId: ${describe(error)}")
                null
            } ?: return@answer LibraryResult.ofError(SessionError.ERROR_BAD_VALUE)
            LibraryResult.ofItemList(children, params)
        }

        override fun onSubscribe(
            session: MediaLibrarySession, browser: MediaSession.ControllerInfo, parentId: String, params: LibraryParams?,
        ): ListenableFuture<LibraryResult<Void>> {
            car.subscriptions.subscribe(parentId, browser)
            return Futures.immediateFuture(LibraryResult.ofVoid())
        }

        override fun onUnsubscribe(session: MediaLibrarySession, browser: MediaSession.ControllerInfo, parentId: String): ListenableFuture<LibraryResult<Void>> {
            car.subscriptions.unsubscribe(parentId, browser)
            return Futures.immediateFuture(LibraryResult.ofVoid())
        }

        override fun onDisconnected(session: MediaSession, controller: MediaSession.ControllerInfo) {
            car.subscriptions.disconnected { it == controller }
            // A legacy car's controls are dropped after a while without a
            // command, with the car still there; its browsing unbinding says
            // it went (onUnbind).
            if (controller.controllerVersion != MediaSession.ControllerInfo.LEGACY_CONTROLLER_VERSION && cars.disconnected { it == controller }) {
                (application as ShishoApp).model.carDisconnected()
            }
        }

        override fun onGetItem(
            session: MediaLibrarySession, browser: MediaSession.ControllerInfo, mediaId: String,
        ): ListenableFuture<LibraryResult<MediaItem>> = answer {
            val item = try {
                car.item(mediaId, browser.packageName)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("Android Auto couldn't find $mediaId: ${describe(error)}")
                null
            }
            item?.let { LibraryResult.ofItem(it, null) } ?: LibraryResult.ofError(SessionError.ERROR_BAD_VALUE)
        }

        /**
         * A car picked an audiobook: it opens at its place, ready for the
         * play that follows. One that needs a connection it can't have says
         * so on the car's screen, as CarPlay's alert does. A title spoken,
         * as "play Hyperion on Shisho", plays the audiobook it names, and a
         * pick with neither, as "play Shisho", resumes the last File.
         */
        override fun onSetMediaItems(
            session: MediaSession, controller: MediaSession.ControllerInfo, mediaItems: MutableList<MediaItem>, startIndex: Int, startPositionMs: Long,
        ): ListenableFuture<MediaSession.MediaItemsWithStartPosition> {
            val item = mediaItems.getOrNull(maxOf(0, startIndex))
            val picked = item?.mediaId ?: ""
            val query = item?.requestMetadata?.searchQuery?.trim().orEmpty()
            car.fileId(picked)?.let { return open(session, controller, it) }
            if (picked.isNotEmpty()) return super.onSetMediaItems(session, controller, mediaItems, startIndex, startPositionMs)
            if (query.isEmpty()) return onPlaybackResumption(session, controller, false)
            val result = SettableFuture.create<MediaSession.MediaItemsWithStartPosition>()
            val searched = (application as ShishoApp).model.session
            scope.launch {
                val fileId = try {
                    car.spoken(query)
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    log("voice search for an audiobook failed: ${describe(error)}")
                    null
                }
                if ((application as ShishoApp).model.session !== searched) {
                    result.setException(UnsupportedOperationException("the account changed"))
                    return@launch
                }
                log("voice search for an audiobook ${if (fileId == null) "found none" else "found file $fileId"}")
                result.setFuture(if (fileId == null) onPlaybackResumption(session, controller, false) else open(session, controller, fileId))
            }
            return result
        }

        /** Opens fileId for a controller's play, or says why it can't. */
        private fun open(session: MediaSession, controller: MediaSession.ControllerInfo, fileId: Long): ListenableFuture<MediaSession.MediaItemsWithStartPosition> {
            val model = (application as ShishoApp).model
            val controls = model.playback.session.controls ?: return Futures.immediateFailedFuture(UnsupportedOperationException("no account"))
            // Its account is going: the File would play for one signed out.
            if (model.isSigningOut) return Futures.immediateFailedFuture(UnsupportedOperationException("signing out"))
            if (!model.canOpen(fileId)) {
                val offline = model.connection == Connection.Offline
                session.setPlaybackException(
                    controller,
                    PlaybackException(
                        getString(if (offline) R.string.audiobook_offline else R.string.audiobook_unreachable), null,
                        PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED,
                    ),
                )
                // The server may be back; the next try finds out.
                model.checkConnection()
                return Futures.immediateFailedFuture(UnsupportedOperationException("needs a connection"))
            }
            session.setPlaybackException(controller, null)
            log("Android Auto picked file $fileId")
            val result = SettableFuture.create<MediaSession.MediaItemsWithStartPosition>()
            controls.opened(fileId) { item, positionMs ->
                if (item == null) {
                    result.setException(UnsupportedOperationException("file $fileId can't be opened"))
                } else {
                    result.set(MediaSession.MediaItemsWithStartPosition(listOf(item), 0, positionMs))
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

    /** A future of what block finds, read on the main thread. */
    private fun <T> answer(block: suspend () -> T): ListenableFuture<T> {
        val result = SettableFuture.create<T>()
        scope.launch {
            try {
                result.set(block())
            } catch (error: Throwable) {
                result.setException(error)
                if (error is CancellationException) throw error
            }
        }
        return result
    }

    private fun log(message: String) = (application as ShishoApp).model.logControl(message)

    /** An app installed with the system, as Android Auto and the Assistant are, which no app installed later can pose as. */
    private fun isSystemApp(name: String): Boolean = try {
        val flags = packageManager.getApplicationInfo(name, 0).flags
        flags and (ApplicationInfo.FLAG_SYSTEM or ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) != 0
    } catch (_: PackageManager.NameNotFoundException) {
        false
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

        /** Shown for the moment the service takes to stop with nothing to play (stopSafely). */
        const val STOPPING_NOTIFICATION = DefaultMediaNotificationProvider.DEFAULT_NOTIFICATION_ID + 1
    }
}
