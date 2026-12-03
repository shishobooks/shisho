package com.shishobooks.shisho.player

import android.content.Context
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.ForwardingSimpleBasePlayer
import androidx.media3.common.MediaMetadata
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.ExoPlayer
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture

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

    /** Moves to seconds into the File, as the notification's bar does. */
    fun seek(seconds: Double)
}

/**
 * The app's one ExoPlayer, which the account showing plays through, and the
 * player its media session shows: the notification, headphones, and Bluetooth
 * controls all share it. Made and used on the main thread.
 */
@OptIn(UnstableApi::class)
class Playback(context: Context) {
    val exo: ExoPlayer = ExoPlayer.Builder(context)
        // Spoken audio: other apps' sounds pause it rather than duck it, and
        // unplugging headphones pauses it.
        .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_SPEECH).build(), true)
        .setHandleAudioBecomingNoisy(true)
        // Streaming with the screen off keeps the CPU and Wi-Fi awake.
        .setWakeMode(C.WAKE_MODE_NETWORK)
        .setSeekBackIncrementMs(SKIP_MS)
        .setSeekForwardIncrementMs(SKIP_MS)
        .setLoadControl(
            // Ten minutes ahead, as the iOS player buffers, so listening goes
            // on through a lost connection.
            DefaultLoadControl.Builder()
                .setBufferDurationsMs(MIN_BUFFER_MS, MAX_BUFFER_MS, 2_500, 5_000)
                .setPrioritizeTimeOverSizeThresholds(true)
                .build(),
        )
        .build()

    /** The player the media session shows, with the chapter as its title. */
    val session = ChapterPlayer(exo)

    companion object {
        /** How far the skip buttons go, until #924's settings choose it. */
        const val SKIP_MS = 30_000L
        private const val MIN_BUFFER_MS = 60_000
        private const val MAX_BUFFER_MS = 10 * 60_000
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
class ChapterPlayer(private val player: Player) : ForwardingSimpleBasePlayer(player) {
    /** The account's player, or null with nothing open. */
    var controls: PlayerControls? = null

    private var metadata: MediaMetadata? = null

    /** Shows metadata for what's playing, or what ExoPlayer has with null. */
    fun show(metadata: MediaMetadata?) {
        this.metadata = metadata
        invalidateState()
    }

    override fun getState(): State {
        val state = super.getState()
        // Only what the account's player handles, even with nothing open, so
        // no controller changes ExoPlayer behind its back, such as its speed.
        val restricted = state.buildUpon().setAvailableCommands(COMMANDS)
        if (state.playlist.isEmpty() || controls == null) return restricted.build()
        val shown = metadata
        val playlist = if (shown == null) state.playlist else state.playlist.map { it.buildUpon().setMediaMetadata(shown).build() }
        return restricted.setPlaylist(playlist).build()
    }

    override fun handleStop(): ListenableFuture<*> {
        val controls = controls ?: return super.handleStop()
        // A controller's Stop pauses, so the place is saved and the player
        // stays ready to go on.
        controls.pause()
        return Futures.immediateVoidFuture()
    }

    companion object {
        private val ALLOWED = intArrayOf(
            Player.COMMAND_PLAY_PAUSE, Player.COMMAND_PREPARE, Player.COMMAND_STOP,
            Player.COMMAND_SEEK_BACK, Player.COMMAND_SEEK_FORWARD, Player.COMMAND_SEEK_TO_NEXT, Player.COMMAND_SEEK_TO_PREVIOUS,
            Player.COMMAND_SEEK_IN_CURRENT_MEDIA_ITEM,
            Player.COMMAND_GET_CURRENT_MEDIA_ITEM, Player.COMMAND_GET_TIMELINE, Player.COMMAND_GET_METADATA, Player.COMMAND_GET_AUDIO_ATTRIBUTES,
        )

        /** The player commands a controller may send, which the session grants on connecting too. */
        val COMMANDS: Player.Commands = Player.Commands.Builder().addAll(*ALLOWED).build()
    }

    override fun handleSetPlayWhenReady(playWhenReady: Boolean): ListenableFuture<*> {
        val controls = controls ?: return super.handleSetPlayWhenReady(playWhenReady)
        if (playWhenReady) controls.play() else controls.pause()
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
            else -> if (positionMs != C.TIME_UNSET) controls.seek(positionMs / 1000.0)
        }
        return Futures.immediateVoidFuture()
    }
}
