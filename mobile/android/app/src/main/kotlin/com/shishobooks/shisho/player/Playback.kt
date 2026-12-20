package com.shishobooks.shisho.player

import android.content.Context
import android.os.Handler
import android.os.Looper
import androidx.annotation.OptIn
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.ForwardingSimpleBasePlayer
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import com.google.common.util.concurrent.SettableFuture
import com.shishobooks.shisho.core.AccountData
import com.shishobooks.shisho.core.PlayerSettings

/**
 * What the media notification, headphones, and a car ask of the account's
 * player. They go through the account's AudioPlayer, which keeps the place
 * and the Reading Sessions, rather than straight to ExoPlayer.
 */
interface PlayerControls {
    fun play()
    fun pause()
    fun skipBack()
    fun skipForward()
    fun previousChapter()
    fun nextChapter()

    /**
     * Paused by a call or another app's sound, and to play again when it
     * ends. The session shows it held back, as ExoPlayer shows a call, so
     * it shows Play and the service stays in the foreground to play again
     * after a long call.
     */
    val interrupted: Boolean

    /** Moves to seconds into the File, as the notification's bar does. */
    fun seek(seconds: Double)

    /**
     * Where positionMs into ExoPlayer's playlist item index is in the File,
     * in milliseconds: a File of several Tracks plays them as a playlist
     * (ADR 0035), which the session shows as the one File.
     */
    fun fileTimeMs(index: Int, positionMs: Long): Long = positionMs

    /** Opens a File, paused and ready to play, as resuming from the system does. */
    fun open(fileId: Long)

    /**
     * Calls done with the File to resume from the system's media controls,
     * and where in it in milliseconds, once the last launch's File is
     * loaded, or with null when there's none.
     */
    fun resumable(done: (MediaItem?, Long) -> Unit)

    /**
     * Opens a File, as a car picking an audiobook does, and calls done with
     * it as resumable does, once it's loaded, or with null when it can't be.
     */
    fun opened(fileId: Long, done: (MediaItem?, Long) -> Unit)
}

/**
 * The app's one ExoPlayer, which the account showing plays through, and the
 * player its media session shows: the notification, headphones, Bluetooth,
 * and the car all share it. It holds the player's settings, which are this
 * device's for every account, as the iOS app's are. Made and used on the
 * main thread.
 */
@OptIn(UnstableApi::class)
class Playback(context: Context, private val settings: PlayerSettings) {
    val exo: ExoPlayer = ExoPlayer.Builder(
        context,
        // FFmpeg's decoders (:ffmpeg) after the phone's own, for ALAC, which
        // few phones can decode.
        DefaultRenderersFactory(context).setExtensionRendererMode(DefaultRenderersFactory.EXTENSION_RENDERER_MODE_ON),
    )
        // Spoken audio: other apps' sounds, a notification's included, pause
        // it rather than duck it, as the iOS app's spoken audio pauses for
        // another app's short sound, and unplugging headphones pauses it.
        .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_SPEECH).build(), true)
        .setHandleAudioBecomingNoisy(true)
        // Streaming with the screen off keeps the CPU and Wi-Fi awake.
        .setWakeMode(C.WAKE_MODE_NETWORK)
        .setLoadControl(
            // Ten minutes ahead, as the iOS player buffers, so listening goes
            // on through a lost connection.
            DefaultLoadControl.Builder()
                .setBufferDurationsMs(MIN_BUFFER_MS, MAX_BUFFER_MS, 2_500, 5_000)
                .setPrioritizeTimeOverSizeThresholds(true)
                // The last two minutes stay too, so skipping back plays from
                // memory rather than asking the server again, which fails in
                // a moment without a network, as when the phone locks.
                .setBackBuffer(BACK_BUFFER_MS, true)
                .build(),
        )
        .build()

    /** How far skipping back goes, in the app, the notification, headphones, and the car. */
    var skipBack by mutableDoubleStateOf(settings.skipBack)
        private set

    var skipForward by mutableDoubleStateOf(settings.skipForward)
        private set

    /** Going back a little after a long pause. */
    var smartRewind by mutableStateOf(settings.smartRewind)
        private set

    /** The player the media session shows, with the chapter as its title. */
    val session = ChapterPlayer(exo) { (skipBack * 1000).toLong() to (skipForward * 1000).toLong() }

    /** Shakes, which extend a sleep timer. */
    val shake = ShakeDetector(context)

    fun chooseSkipBack(seconds: Double) {
        settings.skipBack = seconds
        skipBack = settings.skipBack
        session.skipLengthsChanged()
    }

    fun chooseSkipForward(seconds: Double) {
        settings.skipForward = seconds
        skipForward = settings.skipForward
        session.skipLengthsChanged()
    }

    fun chooseSmartRewind(on: Boolean) {
        settings.smartRewind = on
        smartRewind = on
    }

    /** A File's own speed, for the account whose data it is. */
    fun rate(account: AccountData, fileId: Long): Double = settings.rate(account, fileId)

    fun setRate(account: AccountData, fileId: Long, rate: Double) = settings.setRate(account, fileId, rate)

    companion object {
        private const val MIN_BUFFER_MS = 60_000
        private const val MAX_BUFFER_MS = 10 * 60_000
        private const val BACK_BUFFER_MS = 2 * 60_000
    }
}

/**
 * ExoPlayer as the media session shows it: titled by the chapter playing,
 * and with every control routed through [controls], so the notification's
 * and headphones' presses are tracked as the app's own. Its skip back and
 * forward, and a headphone's double and triple press, skip as the iOS app's
 * lock screen does; the notification's chapter buttons are custom commands
 * (PlaybackService).
 */
@OptIn(UnstableApi::class)
class ChapterPlayer(
    private val player: Player,
    /** How far skipping back and forward go, in milliseconds. */
    private val skipLengths: () -> Pair<Long, Long>,
) : ForwardingSimpleBasePlayer(player) {
    /** The account's player, or null with nothing open. */
    var controls: PlayerControls? = null

    /** Called when the skip lengths change, so the notification's buttons show them. */
    var onSkipLengthsChanged: (() -> Unit)? = null

    fun skipLengthsChanged() {
        invalidateState()
        onSkipLengthsChanged?.invoke()
    }

    private var metadata: MediaMetadata? = null

    /** Where the chapter playing starts and ends in the File, in milliseconds. */
    private var chapter: Pair<Long, Long>? = null

    /**
     * Shows metadata for what's playing, or what ExoPlayer has with null,
     * and its timeline as the chapter's, as the iOS app's lock screen does.
     */
    fun show(metadata: MediaMetadata?, chapter: Pair<Long, Long>? = null) {
        this.metadata = metadata
        this.chapter = chapter?.takeIf { it.second > it.first }
        invalidateState()
    }

    override fun getState(): State {
        val state = super.getState()
        // Only what the account's player handles, even with nothing open, so
        // no controller changes ExoPlayer behind its back, such as its speed.
        val (back, forward) = skipLengths()
        val restricted = state.buildUpon().setAvailableCommands(COMMANDS).setSeekBackIncrementMs(back).setSeekForwardIncrementMs(forward)
        if (state.playlist.isEmpty() || controls == null) return restricted.build()
        val shown = metadata
        val bounds = chapter
        // A File of several Tracks is ExoPlayer's playlist of them, shown as
        // the one File: its first item stands for all of them, so moving
        // from one Track to the next isn't a new item to the car or the
        // notification, and its place is the File's.
        val tracks = state.playlist.size > 1
        val items = if (tracks) state.playlist.take(1) else state.playlist
        val playlist = items.map { item ->
            item.buildUpon().apply {
                if (shown != null) setMediaMetadata(shown)
                if (bounds != null) setDurationUs((bounds.second - bounds.first) * 1000)
            }.build()
        }
        restricted.setPlaylist(playlist)
        if (tracks) restricted.setCurrentMediaItemIndex(0)
        val index = state.currentMediaItemIndex
        val fileTime = { ms: Long -> if (tracks) controls?.fileTimeMs(index, ms) ?: ms else ms }
        if (controls?.interrupted == true) {
            restricted.setPlayWhenReady(true, Player.PLAY_WHEN_READY_CHANGE_REASON_USER_REQUEST)
                .setPlaybackSuppressionReason(Player.PLAYBACK_SUPPRESSION_REASON_TRANSIENT_AUDIO_FOCUS_LOSS)
        }
        val position = state.contentPositionMsSupplier
        val buffered = state.contentBufferedPositionMsSupplier
        if (bounds != null) {
            val length = bounds.second - bounds.first
            restricted.setContentPositionMs { (fileTime(position.get()) - bounds.first).coerceIn(0, length) }
            restricted.setContentBufferedPositionMs { (fileTime(buffered.get()) - bounds.first).coerceIn(0, length) }
        } else if (tracks) {
            restricted.setContentPositionMs { fileTime(position.get()) }
            restricted.setContentBufferedPositionMs { fileTime(buffered.get()) }
        }
        return restricted.build()
    }

    override fun handleStop(): ListenableFuture<*> {
        val controls = controls ?: return super.handleStop()
        asks++
        // A controller's Stop pauses, so the place is saved and the player
        // stays ready to go on.
        controls.pause()
        return Futures.immediateVoidFuture()
    }

    companion object {
        private val ALLOWED = intArrayOf(
            Player.COMMAND_PLAY_PAUSE, Player.COMMAND_PREPARE, Player.COMMAND_STOP,
            Player.COMMAND_SEEK_BACK, Player.COMMAND_SEEK_FORWARD, Player.COMMAND_SEEK_TO_NEXT, Player.COMMAND_SEEK_TO_PREVIOUS,
            Player.COMMAND_SEEK_IN_CURRENT_MEDIA_ITEM, Player.COMMAND_SET_MEDIA_ITEM,
            Player.COMMAND_GET_CURRENT_MEDIA_ITEM, Player.COMMAND_GET_TIMELINE, Player.COMMAND_GET_METADATA, Player.COMMAND_GET_AUDIO_ATTRIBUTES,
        )

        /** The player commands a controller may send, which the session grants on connecting too. */
        val COMMANDS: Player.Commands = Player.Commands.Builder().addAll(*ALLOWED).build()
    }

    /**
     * Puts the playback service in the foreground, set by PlaybackService
     * while it runs. A controller's play can come with the app in the
     * background, as a headphone's does after a restart, and from Android 15
     * a background app is refused audio focus. Media3 starts the service
     * before a play only on Android 12, so a play waits for this first.
     */
    var foreground: (() -> ListenableFuture<*>)? = null

    private val main = Handler(Looper.getMainLooper())

    /** Counts a controller's asks, so a play waiting for the foreground gives way to a pause or stop after it. */
    var asks = 0
        private set

    /**
     * Media3 plays after resuming even when resuming was called off, as by
     * a stop while it loaded (PlaybackService.onPlaybackResumption), so
     * that play is dropped.
     */
    var dropNextPlay = false

    override fun handleSetPlayWhenReady(playWhenReady: Boolean): ListenableFuture<*> {
        val controls = controls ?: return super.handleSetPlayWhenReady(playWhenReady)
        val ask = ++asks
        if (dropNextPlay) {
            dropNextPlay = false
            if (playWhenReady) return Futures.immediateVoidFuture()
        }
        if (!playWhenReady) {
            controls.pause()
            return Futures.immediateVoidFuture()
        }
        val ready = foreground?.invoke()
        if (ready == null) {
            controls.play()
            return Futures.immediateVoidFuture()
        }
        val played = SettableFuture.create<Unit>()
        // It plays whether or not the service made it to the foreground.
        ready.addListener({
            if (ask == asks) controls.play()
            played.set(Unit)
        }, { main.post(it) })
        return played
    }

    override fun handleSetMediaItems(mediaItems: MutableList<MediaItem>, startIndex: Int, startPositionMs: Long): ListenableFuture<*> {
        // Only a File the account's player opens itself, as resuming from the
        // system sets: nothing else reaches ExoPlayer.
        val fileId = mediaItems.getOrNull(maxOf(0, startIndex))?.mediaId?.toLongOrNull()
        if (fileId != null) {
            asks++
            controls?.open(fileId)
        }
        return Futures.immediateVoidFuture()
    }

    override fun handlePrepare(): ListenableFuture<*> {
        // The account's player prepares what it plays itself.
        if (controls == null) return super.handlePrepare()
        return Futures.immediateVoidFuture()
    }

    override fun handleSeek(mediaItemIndex: Int, positionMs: Long, seekCommand: Int): ListenableFuture<*> {
        val controls = controls ?: return super.handleSeek(mediaItemIndex, positionMs, seekCommand)
        when (seekCommand) {
            Player.COMMAND_SEEK_BACK, Player.COMMAND_SEEK_TO_PREVIOUS, Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM -> controls.skipBack()
            Player.COMMAND_SEEK_FORWARD, Player.COMMAND_SEEK_TO_NEXT, Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM -> controls.skipForward()
            // The bar is the chapter's, so its place is into the chapter.
            else -> if (positionMs != C.TIME_UNSET) controls.seek(((chapter?.first ?: 0L) + positionMs) / 1000.0)
        }
        return Futures.immediateVoidFuture()
    }
}
