package com.shishobooks.shisho.player

import android.net.Uri
import androidx.annotation.OptIn
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.net.toUri
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.Tracks
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.FileDataSource
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.source.ClippingMediaSource
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.source.ProgressiveMediaSource
import androidx.media3.exoplayer.upstream.DefaultLoadErrorHandlingPolicy
import androidx.media3.extractor.DefaultExtractorsFactory
import androidx.media3.extractor.mp3.Mp3Extractor
import com.shishobooks.shisho.core.AccountData
import com.shishobooks.shisho.core.ApiClient
import com.shishobooks.shisho.core.AudioChapters
import com.shishobooks.shisho.core.AudioTrack
import com.shishobooks.shisho.core.AudioInterruption
import com.shishobooks.shisho.core.Bookmark
import com.shishobooks.shisho.core.CatalogStore
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.CoverFiles
import com.shishobooks.shisho.core.CoverKey
import com.shishobooks.shisho.core.CoverOwner
import com.shishobooks.shisho.core.FinishedSession
import com.shishobooks.shisho.core.ListeningFile
import com.shishobooks.shisho.core.ListeningRules
import com.shishobooks.shisho.core.ListeningSitting
import com.shishobooks.shisho.core.PlaceRules
import com.shishobooks.shisho.core.PlaybackSpeed
import com.shishobooks.shisho.core.ServerAddresses
import com.shishobooks.shisho.core.ServerPlace
import com.shishobooks.shisho.core.Settings
import com.shishobooks.shisho.core.SleepTimer
import com.shishobooks.shisho.core.SleepTimerRules
import com.shishobooks.shisho.core.SmartRewind
import com.shishobooks.shisho.core.TrackList
import com.shishobooks.shisho.core.TrackTimeline
import com.shishobooks.shisho.core.addBookmark
import com.shishobooks.shisho.core.deleteBookmark
import com.shishobooks.shisho.core.describe
import com.shishobooks.shisho.core.editBookmarkNote
import com.shishobooks.shisho.core.listeningFile
import com.shishobooks.shisho.core.localPlace
import com.shishobooks.shisho.core.nowSeconds
import com.shishobooks.shisho.core.openSitting
import com.shishobooks.shisho.core.recordListening
import com.shishobooks.shisho.core.recordPosition
import com.shishobooks.shisho.core.resolveOffer
import com.shishobooks.shisho.core.saveSitting
import com.shishobooks.shisho.core.serverPlace
import kotlin.math.abs
import kotlin.math.floor
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/** Why the player stopped, for Now Playing to say. */
sealed interface PlayerProblem {
    /** The File isn't downloaded and the server can't be reached. */
    data class NeedsConnection(val connection: Connection) : PlayerProblem

    /** The stream failed; playing again tries it again. */
    data object CouldNotPlay : PlayerProblem

    /** The File's audio is in a format no decoder in the app handles. */
    data object UnsupportedAudio : PlayerProblem
}

/** What the player needs of the account's Downloads. */
interface PlayerDownloads {
    /** The File's Download on the device, or null. */
    fun localFile(fileId: Long): java.io.File?

    /** The File was listened to its end: Remove when finished applies. */
    fun finished(fileId: Long)
}

/**
 * Plays one account's audiobooks, and keeps the user's place and time.
 *
 * Everything that tracks listening lives here, not in a screen, so it keeps
 * running with the screen off and from the notification or headphones. The
 * place is saved every five seconds of playback and on pause, sittings are
 * timed by [ListeningRules], and both go into the account's journal for the
 * next sync (ADR 0024). The notification shows the chapter as its title.
 * The speed is the File's, and the sleep timer, smart rewind, and Bookmarks
 * live here too, so they work from the notification and the car. Made,
 * used, and stopped on the main thread.
 */
@OptIn(UnstableApi::class)
class AudioPlayer(
    private val accountDeviceId: String,
    /** What the account keeps on this device, which names its settings. */
    private val account: AccountData,
    private val client: ApiClient,
    private val store: CatalogStore,
    private val covers: CoverFiles,
    private val downloads: PlayerDownloads,
    private val playback: Playback,
    private val settings: Settings,
    /** A chapter's name: its own, or "Chapter N" for one with none. */
    private val chapterName: (index: Int, title: String?) -> String,
    private val requestSync: () -> Unit,
    private val log: (String) -> Unit,
) : PlayerControls {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    /** Asks for a sync now, which rechecks the app protocol when recheckProtocol says so. */
    var onNeedsSync: ((recheckProtocol: Boolean) -> Unit)? = null

    /**
     * The player has no File to show: the one it had left the catalog, as
     * when a sync removes it, or the one it was opening in its place was
     * gone too.
     */
    var onFileGone: (() -> Unit)? = null

    /**
     * ExoPlayer, while this account's player has it: one that another
     * account's took over leaves it alone as it stops.
     */
    private val exo get() = playback.exo
    private val owns get() = playback.session.controls === this
    private val lastFileKey = account.lastFileKey

    var file: ListeningFile? by mutableStateOf(null)
        private set

    private var playWanted by mutableStateOf(false)

    /**
     * Playback is wanted: playing, or about to once loaded. A shake extends
     * the sleep timer only while it is, however it stopped.
     */
    var isPlaying: Boolean
        get() = playWanted
        private set(value) {
            playWanted = value
            watchForShakes()
        }

    /** Waiting for the stream before it can play. */
    var isBuffering by mutableStateOf(false)
        private set

    /** What the play button and the playing indicators show. */
    val showsPlaying get() = isPlaying

    /**
     * Where playback is, as the screens show it: changed only when the whole
     * second does, so a screen showing it redraws once a second.
     */
    var position by mutableDoubleStateOf(0.0)
        private set

    /** Where playback is exactly, for places and Reading Sessions. */
    private var exactPosition = 0.0

    /** The open File's speed, which it keeps on this device. */
    var rate by mutableDoubleStateOf(1.0)
        private set

    /** The speed fileId plays at: the open File's, or the one another keeps for when it opens. */
    fun rate(fileId: Long): Double = if (file?.fileId == fileId) rate else playback.rate(account, fileId)

    var sleepTimer: SleepTimer by mutableStateOf(SleepTimer.Off)
        private set

    var problem: PlayerProblem? by mutableStateOf(null)
        private set

    /** Another device's place, offered without jumping (#912). */
    var offer: ServerPlace? by mutableStateOf(null)
        private set

    /**
     * Now Playing is on screen, so another device's place is offered even
     * with the File paused and not played lately, never moved to under the
     * user. Set by the screen.
     */
    var onScreen = false

    /** How far the skip buttons go. */
    val backInterval get() = playback.skipBack
    val forwardInterval get() = playback.skipForward

    /** Going back a little after a long pause. */
    val smartRewind get() = playback.smartRewind

    /** The chapter playing, kept as playback moves so a screen redraws only when it changes. */
    var chapterIndex: Int? by mutableStateOf(null)
        private set

    /** The chapter playing, by its name or number, or null without chapters. */
    val chapterTitle: String?
        get() {
            val file = file ?: return null
            val index = chapterIndex ?: return null
            return chapterName(index, AudioChapters.title(index, file.chapters))
        }

    /** Where the chapter playing starts and ends, or the whole File without chapters. */
    val chapterBounds: Pair<Double, Double>
        get() {
            val file = file ?: return 0.0 to 0.0
            val index = chapterIndex ?: return 0.0 to file.duration
            return file.chapters[index].start to AudioChapters.end(index, file.chapters, file.duration)
        }

    /** ExoPlayer has the open File's media. */
    private var loaded = false

    /** The media loaded is the File's Download, not a stream. */
    private var playingDownload = false

    /**
     * The Tracks loaded as ExoPlayer's playlist, on the File's timeline, or
     * null for a File loaded as one file. Every time the player keeps is the
     * File's, read and set through it.
     */
    private var timeline: TrackTimeline? = null

    /**
     * The Tracks the playlist was built from ([TrackList.key]), streamed or
     * from a Download, which the catalog's can move on from while it plays.
     */
    private var builtTracks: String? = null

    /**
     * What a stream was built from ([TrackList.stream]), null when what's
     * loaded isn't one or its server sent no Tracks: the catalog can move on
     * from it while it plays.
     */
    private var builtStream: String? = null

    /** Streams what loads next even with a Download on the device, whose Tracks ended before the catalog's do. */
    private var streamNext = false

    /**
     * The Server Address the stream loaded is from. It plays on from there
     * while that keeps working, and once it fails with another address in
     * use, it loads again from that one.
     */
    private var streamAddress: String? = null

    /** The address a stream failed at while playing, which plays on once another takes over ([addressChanged]). */
    private var failedPlayingAt: String? = null

    /** Whether a play still asks for a sync, once its audio plays. */
    private var syncOncePlaying = false

    /** Counts pauses, so a play waiting on a check doesn't undo one made meanwhile. */
    private var halts = 0
    private var sitting: ListeningSitting? = null
    private var lastSave = 0.0

    /** When the server's place the player last knew of is from: a later one from another device is offered. */
    private var knownServerAt: Double? = null
    private var dismissedOffer: ServerPlace? = null
    private var ticker: Job? = null
    private var placeWatch: Job? = null
    private var fileWatch: Job? = null

    /** Counts opens, so one answered late doesn't replace a later one. */
    private var opening = 0

    /** When the listener paused, for smart rewind; null once they chose a place since. */
    private var pausedAt: Double? = null

    /** A call or another app's sound taking the audio for a while, whose end plays again. */
    private val interruption = AudioInterruption()

    override val interrupted get() = interruption.resumes

    /** Where an end of chapter timer stops. */
    private var sleepTarget: Double? = null

    /** When the last tick saw audio playing, so the sleep timer counts only time played. */
    private var lastPlayingTick: Double? = null
    private var artwork: ByteArray? = null
    private var nowPlayingChapter: Int? = null

    /** Playback stopped, or couldn't start, for want of a connection. */
    private var waitingForConnection = false

    /** When playback that's wanted began waiting for the stream. */
    private var waitingSince: Double? = null
    private var waitingLogged = false
    private var checkedWhileWaiting = false

    /**
     * The store's writes, one at a time in the order they were asked for,
     * as the iOS player's synchronous writes are. Stopping lets them finish.
     */
    private val writes = Channel<suspend () -> Unit>(Channel.UNLIMITED)
    private val writer = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate).launch {
        for (write in writes) write()
    }

    private fun write(what: String, block: suspend () -> Unit) {
        writes.trySend {
            try {
                block()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("couldn't $what: ${describe(error)}")
            }
        }
    }

    private val listener = object : Player.Listener {
        override fun onPlaybackStateChanged(playbackState: Int) {
            if (!loaded || !owns) return
            if (playbackState == Player.STATE_ENDED && isPlaying) reachedEnd()
            refreshBuffering()
        }

        override fun onIsPlayingChanged(isPlaying: Boolean) {
            if (loaded && owns) refreshBuffering()
        }

        // Audio focus taken for a while, as by a call or another app's
        // short sound, holds ExoPlayer back: the listener's pause, as the
        // iOS app pauses for an interruption. ExoPlayer keeps asking for the
        // focus while paused, so it hears when the focus comes back, and
        // that plays again, with smart rewind for the time it was away.
        override fun onPlaybackSuppressionReasonChanged(playbackSuppressionReason: Int) {
            if (!loaded || !owns) return
            val held = playbackSuppressionReason == Player.PLAYBACK_SUPPRESSION_REASON_TRANSIENT_AUDIO_FOCUS_LOSS
            if (held && interruption.began(isPlaying)) {
                log("file ${file?.fileId ?: 0}: paused by a call or another app's sound")
                halt()
            } else if (playbackSuppressionReason == Player.PLAYBACK_SUPPRESSION_REASON_NONE && interruption.ended()) {
                // Focus lost for good also ends the hold, but its change of
                // playWhenReady comes first and forgets the interruption.
                log("file ${file?.fileId ?: 0}: playing again after a call or another app's sound")
                play()
            }
            refreshBuffering()
        }

        override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
            // Audio focus taken for good, as by another player, or the
            // headphones unplugged: the listener's pause, recorded as one,
            // and an interruption underway doesn't play again.
            val outside = reason == Player.PLAY_WHEN_READY_CHANGE_REASON_AUDIO_FOCUS_LOSS ||
                reason == Player.PLAY_WHEN_READY_CHANGE_REASON_AUDIO_BECOMING_NOISY
            if (loaded && owns && outside && !playWhenReady && interruption.lost(isPlaying)) {
                log("file ${file?.fileId ?: 0}: paused by ${if (reason == Player.PLAY_WHEN_READY_CHANGE_REASON_AUDIO_BECOMING_NOISY) "the headphones going" else "another app's audio"}")
                pause()
            }
        }

        // ExoPlayer plays audio it has no decoder for as silence, with the
        // place moving on, so that's said instead. A decoder that rates the
        // audio beyond what it declares still gets to try, as ExoPlayer
        // picks it anyway, and a failure there is a playback error.
        override fun onTracksChanged(tracks: Tracks) {
            val decodable = tracks.isTypeSupported(C.TRACK_TYPE_AUDIO, /* allowExceedsCapabilities = */ true)
            if (!loaded || !owns || !tracks.containsType(C.TRACK_TYPE_AUDIO) || decodable) return
            val format = tracks.groups.firstOrNull { it.type == C.TRACK_TYPE_AUDIO }?.getTrackFormat(0)
            stopPlaying(PlayerProblem.UnsupportedAudio, "no decoder for ${format?.sampleMimeType ?: "its audio"}")
        }

        override fun onPlayerError(error: PlaybackException) {
            if (!loaded || !owns) return
            val described = "${error.errorCodeName}: ${error.message}"
            val inUse = client.addressInUse
            if (playingDownload && timeline != null && error.errorCode == PlaybackException.ERROR_CODE_IO_FILE_NOT_FOUND) {
                // A Track of a Download replaced while it played went with
                // its old copy: the Download as it is now plays on from here.
                log("file ${file?.fileId ?: 0}: a Track of its Download went while it played, loading it again: $described")
                val wasPlaying = isPlaying
                placeAt(currentPosition())
                teardownItem()
                if (wasPlaying) play()
            } else if (!playingDownload && client.reachability.allowsRequests && inUse != null && inUse != streamAddress) {
                // The address the stream came from went; another is in use now.
                log("file ${file?.fileId ?: 0}: the stream failed at an address no longer in use, loading it again: $described")
                val wasPlaying = isPlaying
                placeAt(currentPosition())
                teardownItem()
                if (wasPlaying) play()
            } else if (!playingDownload && !client.reachability.allowsRequests) {
                log("file ${file?.fileId ?: 0}: the stream failed without a connection: $described")
                showNeedsConnection(client.reachability.connection)
            } else {
                // The server may have stopped answering there, and another
                // address may answer for the stream loaded again.
                if (!playingDownload) {
                    if (isPlaying) failedPlayingAt = streamAddress
                    streamAddress?.let(client::streamFailed)
                    // Or it turned the stream away for what the app knows
                    // of it: the protocol, which it may accept no more, or a
                    // Track whose id a Scan changed (ADR 0037). A sync puts
                    // both right, so playing again builds the stream anew.
                    onNeedsSync?.invoke(true)
                }
                couldNotPlay(described)
            }
        }
    }

    private var started = false

    /**
     * Takes over the app's player, once the account shows, and picks up
     * where the last launch left off: a sitting it was ended during becomes
     * a Reading Session, and the last File is loaded, paused, at its place.
     */
    fun start() {
        if (started) return
        started = true
        // Another account's player may still have it, until it stops.
        exo.stop()
        exo.clearMediaItems()
        exo.addListener(listener)
        playback.session.controls = this
        // Claimed now, so a File opened while the sitting is recovered, as a
        // car's pick, takes the place of the last launch's.
        val attempt = ++opening
        // The first write, so a sitting begun meanwhile, as when a car plays
        // a File right away, is saved after it and never cleared by it.
        val recovered = CompletableDeferred<Unit>()
        write("recover the last sitting") {
            try {
                val left = store.read(::openSitting)
                if (left != null) {
                    val finished = ListeningRules.finish(left)
                    store.saveSitting(null, finished)
                    if (finished != null) log("file ${left.fileId}: sitting from an earlier launch recorded, ${finished.duration} s")
                }
            } finally {
                recovered.complete(Unit)
            }
        }
        restoring = scope.launch {
            recovered.await()
            settings.long(lastFileKey)?.let { load(it, autoplay = false, attempt) }
        }
    }

    /** Loads the last launch's File, which resuming from the system waits for. */
    private var restoring: Job? = null

    /** A File was open at the last launch, which the system's media controls can resume. */
    val canResume: Boolean get() = file != null || settings.long(lastFileKey) != null

    override fun resumable(done: (MediaItem?, Long) -> Unit) {
        answer(done) {
            restoring?.join()
            controllerItem(done)
        }
    }

    override fun opened(fileId: Long, done: (MediaItem?, Long) -> Unit) {
        open(fileId, autoplay = false)
        answer(done) {
            loading?.join()
            if (file?.fileId == fileId) controllerItem(done) else done(null, 0)
        }
    }

    /**
     * Runs block, which answers a controller through done, and answers with
     * nothing if the player stops first, as when another account takes
     * over, so the controller isn't left waiting.
     */
    private fun answer(done: (MediaItem?, Long) -> Unit, block: suspend () -> Unit) {
        scope.launch { block() }.invokeOnCompletion { if (it != null) done(null, 0) }
    }

    /** Calls done with the open File as a controller's item, and where in it in milliseconds, or with null when none is open. */
    private suspend fun controllerItem(done: (MediaItem?, Long) -> Unit) {
        val file = file
        if (file == null) {
            done(null, 0)
            return
        }
        // The system's card shows the cover, which may not have loaded
        // yet. Only briefly: a play from headphones started the service,
        // which Android ends with the app unless it plays in time.
        val cover = artwork ?: file.coverVersion.takeIf { it.isNotEmpty() }?.let { version ->
            try {
                withTimeoutOrNull(RESUME_COVER_WAIT_MS) {
                    covers.bytes(CoverKey(CoverOwner.File(file.fileId), version), CoverFiles.sizeFor(ARTWORK_SIZE))
                }
            } catch (error: CancellationException) {
                throw error
            } catch (_: Exception) {
                null
            }
        }
        // Another File opened while the cover loaded is the one to play.
        if (this@AudioPlayer.file?.fileId != file.fileId) {
            done(null, 0)
            return
        }
        val item = MediaItem.Builder().setMediaId(file.fileId.toString()).setMediaMetadata(nowPlayingMetadata(file, cover)).build()
        done(item, (exactPosition * 1000).toLong())
    }

    override fun open(fileId: Long) {
        open(fileId, autoplay = false)
        // Resuming plays next, and Media3 starts the service in the
        // foreground first only when the session shows something. Without
        // that, Android refuses the background app audio focus and the play
        // is lost. The File resumed is already loaded (resumable waits).
        if (file?.fileId == fileId && owns) prepareItem()
    }

    // Loading

    /**
     * Opens an audiobook File at its place (`PlaceRules.open`), playing when
     * autoplay. Opening the File already loaded only plays it. Nothing is
     * streamed until it plays.
     */
    fun open(fileId: Long, autoplay: Boolean) {
        if (file?.fileId == fileId) {
            if (sitting == null && !isPlaying) applyNewestPlace()
            if (autoplay) play()
            return
        }
        val attempt = ++opening
        loading = scope.launch { load(fileId, autoplay, attempt) }
    }

    /**
     * Opens an audiobook File and plays it from seconds in, such as a
     * chapter's start. A File that couldn't be opened, such as one a sync
     * just removed, leaves the one before it loaded, whose place mustn't
     * move. It returns whether the File opened.
     */
    suspend fun play(fileId: Long, from: Double): Boolean {
        val attempt = opening
        open(fileId, autoplay = false)
        // Only a load this started is waited for; the File already open
        // needs none.
        loading.takeIf { opening != attempt }?.join()
        if (file?.fileId != fileId) return false
        seek(from)
        play()
        return true
    }

    /** How many times the user has moved in the File, so a place read before a move doesn't undo it. */
    private var seeks = 0

    /** The File opening, which a controller's play waits for. */
    private var loading: Job? = null

    private suspend fun load(fileId: Long, autoplay: Boolean, attempt: Int) {
        // The File is found before the one playing is touched, so a File
        // that's gone leaves it playing.
        val found = try {
            store.read { db -> listeningFile(db, fileId)?.let { Triple(it, localPlace(db, fileId), serverPlace(db, fileId)) } }
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log("file $fileId: couldn't open it: ${describe(error)}")
            null
        }
        if (attempt != opening) return
        if (found == null) {
            if (file == null) {
                settings.remove(lastFileKey)
                onFileGone?.invoke()
            }
            return
        }
        val (opened, local, server) = found
        if (file != null) {
            pause()
            teardownItem()
        }
        val choice = PlaceRules.open(local, server, accountDeviceId)
        file = opened
        problem = null
        waitingForConnection = false
        offer = choice.offer
        dismissedOffer = null
        knownServerAt = server?.occurredAt
        artwork = null
        rate = playback.rate(account, fileId)
        placeAt(minOf(choice.start, maxOf(0.0, opened.duration)))
        retargetSleep()
        // Opening at this device's own place picks up after a pause as
        // long as the time since it was saved.
        pausedAt = local?.takeIf { abs(it.seconds - exactPosition) < 1 }?.updatedAt
        nowPlayingChapter = null
        settings.set(lastFileKey, fileId.toString())
        watchCatalog(fileId)
        loadArtwork(opened)
        startTicker()
        updateNowPlaying()
        if (autoplay) play()
    }

    /**
     * Loads the open File into ExoPlayer: its Download when there is one, or
     * else streamed from the address in use. With no address in use yet,
     * nothing loads; playing finds one first. A File of several Tracks
     * (ADR 0035) loads as a playlist of them, each cut to the length the
     * server gives it, from its Download's folder, whose Tracks are as they
     * were when it arrived, or streamed Track by Track.
     */
    private fun prepareItem() {
        val file = file ?: return
        if (loaded) return
        val local = if (streamNext) null else downloads.localFile(file.fileId)
        // Read once, so the stream and the address it's noted at agree.
        val address = client.addressInUse
        val stored = local?.takeIf { it.isDirectory }?.let(TrackList::stored)
        // A folder with no Tracks in it streams instead.
        val fromDownload = local != null && (stored == null || stored.isNotEmpty())
        val tracks: List<AudioTrack>?
        val sources: List<MediaSource>
        if (local != null && fromDownload) {
            val factory = ProgressiveMediaSource.Factory(FileDataSource.Factory(), extractors(local = true))
            if (stored != null) {
                tracks = stored.map { it.first }
                sources = stored.map { (track, path) -> clipped(factory, file.fileId, Uri.fromFile(path), track) }
            } else {
                tracks = null
                sources = listOf(factory.createMediaSource(item(file.fileId, Uri.fromFile(local))))
            }
        } else {
            // ExoPlayer makes its own range requests, on the account's
            // connections, with the headers that say who's asking.
            val http = OkHttpDataSource.Factory(client.callFactory).setDefaultRequestProperties(client.identity())
            val factory = ProgressiveMediaSource.Factory(http, extractors(local = false))
                // A network gone for a few seconds, as when the phone locks,
                // is waited out rather than shown as a failed stream.
                .setLoadErrorHandlingPolicy(DefaultLoadErrorHandlingPolicy(STREAM_RETRIES))
            if (file.isMultiTrack) {
                tracks = file.tracks
                sources = file.tracks.map { track ->
                    val stream = client.trackUrl(file.fileId, track.id, "stream", address) ?: return
                    clipped(factory, file.fileId, stream.toUri(), track)
                }
            } else {
                tracks = null
                val stream = client.fileUrl(file.fileId, "stream", address) ?: return
                sources = listOf(factory.createMediaSource(item(file.fileId, stream.toUri())))
            }
        }
        streamNext = false
        playingDownload = fromDownload
        streamAddress = if (playingDownload) null else address
        val timeline = tracks?.let(::TrackTimeline)
        this.timeline = timeline
        // A File loaded as one file is its one Track, when the server gave
        // it: one that gains Tracks, as after a Scan, plays on into them too.
        // A Download of one file whose File has several Tracks now ends
        // before they do, whatever they are.
        // One file loaded before the catalog listed its Tracks, as from a
        // server speaking protocol 1, is keyed as one Track is, so Tracks
        // that arrive later are told apart from it, and its stream as one of
        // no Tracks, so a paused one loads again from them rather than
        // asking for a file the server no longer has.
        val built = tracks ?: file.tracks.takeIf { it.size == 1 }
        builtTracks = built?.let(TrackList::key) ?: if (file.isMultiTrack) ONE_FILE else TrackList.key(emptyList())
        builtStream = if (!playingDownload) TrackList.stream(built.orEmpty()) else null
        exo.setPlaybackSpeed(rate.toFloat())
        exo.volume = SleepTimerRules.volume(sleepTimer)
        if (timeline != null) {
            val (index, offset) = timeline.locate(exactPosition)
            exo.setMediaSources(sources, index, (offset * 1000).toLong())
        } else {
            exo.setMediaSource(sources.first(), (exactPosition * 1000).toLong())
        }
        exo.prepare()
        loaded = true
    }

    private fun item(fileId: Long, uri: Uri) = MediaItem.Builder().setMediaId(fileId.toString()).setUri(uri).build()

    /** One Track's audio, cut to the length the server gives it, so the next starts where the File's timeline says. */
    private fun clipped(factory: ProgressiveMediaSource.Factory, fileId: Long, uri: Uri, track: AudioTrack): MediaSource {
        val source = factory.createMediaSource(item(fileId, uri))
        if (track.duration <= 0) return source
        return ClippingMediaSource.Builder(source).setEndPositionUs((track.duration * 1_000_000).toLong()).build()
    }

    /**
     * How audio is read: an MP3 without a table of where its times are
     * seeks by its bitrate, or on the device by reading it, which is exact
     * where a VBR estimate can be seconds off.
     */
    private fun extractors(local: Boolean) = DefaultExtractorsFactory()
        .setConstantBitrateSeekingEnabled(true)
        .apply { if (local) setMp3ExtractorFlags(Mp3Extractor.FLAG_ENABLE_INDEX_SEEKING) }

    /** Whether the stream loaded comes from another address than the one in use, as after a switch while it was paused. */
    private fun streamLeftItsAddress(): Boolean =
        loaded && !playingDownload && ServerAddresses.loadAgain(streamAddress, client.addressInUse)

    /** Whether the stream loaded was built from other Tracks than tracks. */
    private fun streamIsStale(tracks: List<AudioTrack>): Boolean {
        val built = builtStream ?: return false
        return loaded && !playingDownload && built != TrackList.stream(tracks)
    }

    /**
     * Another address is in use: a stream still waiting at the one before
     * loads again from there, and one that failed while playing from it
     * plays on, from where it was, as iOS's does.
     */
    fun addressChanged(address: String) {
        if (!owns || playingDownload) return
        if (loaded && isPlaying && (isBuffering || waitingSince != null) && streamAddress != null && streamAddress != address) {
            log("file ${file?.fileId ?: 0}: the stream waits at an address no longer in use, loading it again")
            placeAt(currentPosition())
            teardownItem()
            play()
        } else if (problem == PlayerProblem.CouldNotPlay && ServerAddresses.playAgain(failedPlayingAt, address)) {
            log("file ${file?.fileId ?: 0}: the stream failed at an address no longer in use, playing on at the one in use")
            play()
        }
    }

    /**
     * The device joined another network, on which a plain HTTP home address
     * the stream may come from may be someone else's server: a stream from
     * one stops before asking it for more, and loads again from where it was
     * at the address in use once one answers.
     */
    fun networkChanged() {
        val from = streamAddress
        if (!loaded || !owns || playingDownload || from == null || ServerAddresses.trusted(from)) return
        log("file ${file?.fileId ?: 0}: the network changed under the stream's address, loading it again")
        val wasPlaying = isPlaying
        placeAt(currentPosition())
        teardownItem()
        if (wasPlaying) play()
    }

    /** The connection changed: back, the message that it's needed goes; gone while a stream waits, playback stops and says why. */
    fun connectionChanged(connection: Connection) {
        if (connection == Connection.Online) {
            if (waitingForConnection) {
                waitingForConnection = false
                problem = null
            }
        } else if (isPlaying && isBuffering && loaded && !playingDownload) {
            showNeedsConnection(connection)
        }
    }

    private fun showNeedsConnection(connection: Connection) {
        if (owns) exo.pause()
        isPlaying = false
        isBuffering = false
        waitingForConnection = true
        problem = PlayerProblem.NeedsConnection(connection)
        log("file ${file?.fileId ?: 0}: no connection, ${if (connection == Connection.Offline) "offline" else "the server can't be reached"}")
        stopSitting(nowSeconds())
        updateNowPlaying()
    }

    /** Shows that the stream failed. Playing again loads it again from where it was. */
    private fun couldNotPlay(failure: String) = stopPlaying(PlayerProblem.CouldNotPlay, failure)

    private fun stopPlaying(why: PlayerProblem, failure: String) {
        if (owns) exo.pause()
        isPlaying = false
        isBuffering = false
        problem = why
        log("file ${file?.fileId ?: 0}: couldn't play: $failure")
        stopSitting(nowSeconds())
        updateNowPlaying()
    }

    // Controls

    fun togglePlay() = if (isPlaying) pause() else play()

    override fun play() {
        val file = file ?: return
        if (!owns) return
        // Played during an interruption, its end leaves it be. Before
        // ExoPlayer plays, whose hold ends at once.
        interruption.forget()
        if (problem != null || (loaded && exo.playbackState == Player.STATE_IDLE)) {
            // A failed stream is tried again from where it was.
            problem = null
            waitingForConnection = false
            placeAt(currentPosition())
            teardownItem()
        }
        // A stream loaded before its File finished downloading gives way to
        // the Download, from the same place, one whose Tracks changed while
        // it played to a stream of the new ones, and one from an address no
        // longer in use to one from the address in use.
        if (loaded && !isPlaying && !playingDownload &&
            (downloads.localFile(file.fileId) != null || streamIsStale(file.tracks) || streamLeftItsAddress())
        ) {
            placeAt(currentPosition())
            teardownItem()
        }
        // Not on the device and no connection: say so at once rather than
        // wait for a stream that can't come. One already loaded plays what
        // it has.
        if (!loaded && downloads.localFile(file.fileId) == null && !client.reachability.allowsRequests) {
            showNeedsConnection(client.reachability.connection)
            return
        }
        // No Server Address answers yet, as when the app has just started:
        // found first, then played.
        if (!loaded && downloads.localFile(file.fileId) == null && client.fileUrl(file.fileId, "stream") == null) {
            isBuffering = true
            updateNowPlaying()
            // Not if it's paused meanwhile, or another File opened.
            val halts = halts
            scope.launch {
                val found = client.checkServer()
                if (this@AudioPlayer.file?.fileId != file.fileId || !owns || this@AudioPlayer.halts != halts) return@launch
                isBuffering = false
                if (found && client.fileUrl(file.fileId, "stream") != null) play() else showNeedsConnection(client.reachability.connection)
            }
            return
        }
        // ExoPlayer's requests skip the client's own check, so a stream
        // keeps to the same rule: plain HTTP only on the local network.
        val stream = client.fileUrl(file.fileId, "stream")
        if (!loaded && downloads.localFile(file.fileId) == null && stream != null && !client.allows(stream)) {
            couldNotPlay("plain HTTP to a server off the local network")
            return
        }
        val now = nowSeconds()
        // Playing again at the end starts over, and an end-of-chapter sleep
        // timer then ends the first chapter, not the File.
        if (ListeningRules.isAtEnd(currentPosition(), file.duration)) {
            move(0.0)
            retargetSleep()
        } else if (smartRewind) {
            pausedAt?.let { since ->
                val from = currentPosition()
                val to = SmartRewind.resumeAt(from, since, now)
                if (to < from) {
                    log("file ${file.fileId}: back ${(from - to).toInt()} s after a pause of ${(now - since).toInt()} s")
                    move(to)
                }
            }
        }
        pausedAt = null
        prepareItem()
        isPlaying = true
        exo.setPlaybackSpeed(rate.toFloat())
        exo.volume = SleepTimerRules.volume(sleepTimer)
        exo.play()
        refreshBuffering()
        startTicker()
        val (next, ended) = ListeningRules.play(sitting, file.fileId, now, percentage)
        sitting = next
        persistSitting(ended)
        updateNowPlaying()
        // Tracks the server changed while it was paused, as by a Scan
        // finding one more, arrive while it plays, so it plays on into them
        // rather than ending where the old ones did (reachedEnd). Asked for
        // once audio plays (tick): a sync that failed while the stream
        // started would stop it for want of a connection, though what it
        // has loaded could play.
        syncOncePlaying = true
    }

    override fun pause() {
        // Paused by the listener during an interruption, as from the
        // notification or a car, its end doesn't play again.
        interruption.forget()
        halt()
    }

    /** Pauses, keeping an interruption underway, whose end plays again. */
    private fun halt() {
        if (file == null) return
        halts++
        failedPlayingAt = null
        syncOncePlaying = false
        if (owns) exo.pause()
        val wasPlaying = isPlaying
        isPlaying = false
        isBuffering = false
        noteWaiting(false, nowSeconds())
        refreshPosition()
        updateNowPlaying()
        if (!wasPlaying) return
        val now = nowSeconds()
        pausedAt = now
        // A sitting a stall already paused keeps when the stall began.
        sitting?.takeIf { it.isPlaying }?.let { sitting = ListeningRules.pause(it, now, percentage) }
        savePosition()
        // The session so far goes out on every pause, so it shows on the web
        // at once; resuming within five minutes extends the same session.
        persistSitting(sitting?.let { ListeningRules.finish(it) })
        requestSync()
    }

    override fun skipBack() = seek(currentPosition() - backInterval)

    override fun skipForward() = seek(currentPosition() + forwardInterval)

    override fun nextChapter() {
        val file = file ?: return
        AudioChapters.nextTarget(currentPosition(), file.chapters)?.let(::seek)
    }

    override fun previousChapter() {
        val file = file ?: return
        seek(AudioChapters.previousTarget(currentPosition(), file.chapters))
    }

    /** Moves to seconds and saves the place there. A place the listener chose plays from exactly there. */
    override fun seek(seconds: Double) {
        val file = file ?: return
        seeks++
        log("file ${file.fileId}: seek from ${currentPosition().toInt()} s to ${seconds.toInt()} s, ${if (isPlaying) "playing" else "paused"}")
        move(seconds)
        pausedAt = null
        retargetSleep()
        savePosition()
    }

    // Settings

    fun chooseSkipBack(seconds: Double) = playback.chooseSkipBack(seconds)

    fun chooseSkipForward(seconds: Double) = playback.chooseSkipForward(seconds)

    fun chooseSmartRewind(on: Boolean) = playback.chooseSmartRewind(on)

    /** Steps the speed by the web player's 0.1, as the speed buttons do. */
    fun stepRate(steps: Int) = chooseRate(rate + steps * PlaybackSpeed.STEP)

    /** Sets the open File's speed, which it keeps on this device. */
    fun chooseRate(value: Double) {
        val file = file ?: return
        val clamped = PlaybackSpeed.clamp(value)
        rate = clamped
        playback.setRate(account, file.fileId, clamped)
        if (owns) exo.setPlaybackSpeed(clamped.toFloat())
    }

    // Sleep timer

    /** Sets the sleep timer. A shake while it counts starts its length over. */
    fun chooseSleepTimer(timer: SleepTimer) {
        sleepTimer = timer
        retargetSleep()
        if (owns) exo.volume = SleepTimerRules.volume(timer)
        watchForShakes()
        log("sleep timer ${describeTimer(timer)}")
    }

    /** Sets where an end of chapter timer stops, from where playback is. */
    private fun retargetSleep() {
        val file = file
        sleepTarget = if (sleepTimer == SleepTimer.EndOfChapter && file != null) {
            SleepTimerRules.chapterEnd(currentPosition(), file.chapters, file.duration)
        } else {
            null
        }
    }

    /** A shake extends a counting timer while it plays; paused, nothing counts, so the accelerometer rests. */
    private fun watchForShakes() {
        if (sleepTimer is SleepTimer.Counting && isPlaying && owns) playback.shake.start(::extendSleepTimer) else playback.shake.stop()
    }

    /** A shake starts the timer's length over, as long as it's counting and playing. */
    fun extendSleepTimer() {
        if (sleepTimer !is SleepTimer.Counting || !isPlaying || !owns) return
        sleepTimer = SleepTimerRules.extended(sleepTimer)
        if (owns) exo.volume = SleepTimerRules.volume(sleepTimer)
        playback.shake.confirm()
        log("sleep timer extended by a shake")
    }

    /** Counts the timer down by what played since the last tick, and stops playback when it runs out or the chapter it waits for ends. */
    private fun runSleepTimer(playing: Boolean, now: Double) {
        val last = lastPlayingTick
        lastPlayingTick = if (playing) now else null
        val file = file ?: return
        if (!playing) return
        when (sleepTimer) {
            SleepTimer.Off -> Unit
            is SleepTimer.Counting -> {
                // A tick that came late counts at most a few seconds.
                val played = last?.let { minOf(3.0, now - it) } ?: 0.0
                val (next, ranOut) = SleepTimerRules.played(sleepTimer, played)
                sleepTimer = next
                if (owns) exo.volume = SleepTimerRules.volume(next)
                if (ranOut) sleepTimerStopped()
            }
            SleepTimer.EndOfChapter -> {
                val end = sleepTarget ?: return
                if (currentPosition() < end) return
                sleepTimerStopped()
                // Resuming plays the next chapter from its start.
                if (end < file.duration - 0.5) seek(end)
            }
        }
    }

    private fun sleepTimerStopped() {
        log("file ${file?.fileId ?: 0}: sleep timer stopped playback at ${currentPosition().toInt()} s")
        sleepTimer = SleepTimer.Off
        sleepTarget = null
        pause()
        if (owns) exo.volume = 1f
    }

    private fun describeTimer(timer: SleepTimer) = when (timer) {
        SleepTimer.Off -> "off"
        is SleepTimer.Counting -> "set for ${(timer.length / 60).toInt()} min"
        SleepTimer.EndOfChapter -> "set for the end of the chapter"
    }

    // Bookmarks

    /**
     * Bookmarks the open File where playback is and queues it for the
     * server, then calls done with it, for a note added after, or null when
     * it couldn't be kept.
     */
    fun addBookmark(note: String? = null, done: (Bookmark?) -> Unit = {}) {
        val file = file ?: return
        val place = currentPosition()
        writes.trySend {
            val bookmark = try {
                store.addBookmark(file.fileId, place, note, nowSeconds()).also { log("file ${file.fileId}: bookmark added at ${place.toInt()} s") }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("file ${file.fileId}: couldn't add a bookmark: ${describe(error)}")
                null
            }
            done(bookmark)
            requestSync()
        }
    }

    fun editBookmark(bookmark: Bookmark, note: String) {
        write("edit a bookmark") {
            store.editBookmarkNote(bookmark.id, note, nowSeconds())
            requestSync()
        }
    }

    fun deleteBookmark(bookmark: Bookmark) {
        write("delete a bookmark") {
            store.deleteBookmark(bookmark.id, nowSeconds())
            requestSync()
        }
    }

    /** Goes to the place offered from another device. */
    fun acceptOffer() {
        val offered = offer ?: return
        offer = null
        resolveOffer()
        seek(offered.seconds)
    }

    fun dismissOffer() {
        dismissedOffer = offer
        offer = null
        resolveOffer()
    }

    private fun resolveOffer() {
        val fileId = file?.fileId ?: return
        write("resolve the offer") { store.resolveOffer(fileId) }
    }

    /**
     * Puts a paused File away, as swiping the mini player down does: its
     * place is kept, and it isn't opened at the next launch.
     */
    fun dismiss() {
        if (isPlaying || file == null) return
        close()
    }

    /**
     * Stops playing and lets go of ExoPlayer, recording what was listened,
     * as when the account signs out or another takes over. The writes asked
     * for finish first, so the store can close after.
     */
    suspend fun stop() {
        if (started) {
            unload()
            if (sleepTimer != SleepTimer.Off) chooseSleepTimer(SleepTimer.Off)
            playback.shake.stop()
            if (owns) exo.volume = 1f
            exo.removeListener(listener)
            if (owns) {
                playback.session.show(null)
                playback.session.controls = null
            }
        }
        writes.close()
        writer.join()
        scope.cancel()
    }

    // Tracking

    private val percentage: Double
        get() {
            val file = file ?: return 0.0
            if (file.duration <= 0) return 0.0
            return (exactPosition / file.duration).coerceIn(0.0, 1.0)
        }

    private fun currentPosition(): Double {
        if (!loaded || !owns || exo.playbackState == Player.STATE_IDLE) return exactPosition
        val offset = exo.currentPosition / 1000.0
        return timeline?.fileTime(exo.currentMediaItemIndex, offset) ?: offset
    }

    /** Where ExoPlayer's place index into its playlist and positionMs into that item is in the File, in milliseconds, for the media session. */
    override fun fileTimeMs(index: Int, positionMs: Long): Long =
        timeline?.let { (it.fileTime(index, positionMs / 1000.0) * 1000).toLong() } ?: positionMs

    private fun refreshPosition() = placeAt(currentPosition())

    /** Moves the place, publishing it to screens only when its whole second changes. */
    private fun placeAt(seconds: Double) {
        exactPosition = seconds
        if (floor(seconds) != floor(position)) position = seconds
        val index = file?.let { AudioChapters.index(exactPosition, it.chapters) }
        if (index != chapterIndex) chapterIndex = index
    }

    private fun refreshBuffering() {
        val buffering = isPlaying && owns && !exo.isPlaying && exo.playbackState != Player.STATE_ENDED
        if (buffering != isBuffering) isBuffering = buffering
    }

    private fun startTicker() {
        ticker?.cancel()
        ticker = scope.launch {
            while (isActive) {
                // Paused, nothing moves: only a sitting paused long enough to
                // end needs noticing.
                delay(if (isPlaying) 500 else 5_000)
                tick()
            }
        }
    }

    private fun tick() {
        val file = file ?: return
        refreshPosition()
        val now = nowSeconds()
        runSleepTimer(isPlaying && owns && exo.isPlaying, now)
        // The sleep timer may have closed or paused it.
        if (this.file == null) return
        if (isPlaying) {
            val buffering = !owns || !exo.isPlaying
            if (!buffering && syncOncePlaying) {
                syncOncePlaying = false
                requestSync()
            }
            noteWaiting(buffering, now)
            if (buffering != isBuffering) {
                isBuffering = buffering
                updateNowPlaying()
            }
            // Only time playing counts: a stall pauses the sitting's clock.
            val current = sitting
            if (current != null) {
                when {
                    buffering && current.isPlaying -> {
                        sitting = ListeningRules.pause(current, now, percentage)
                        persistSitting()
                    }
                    // Stalled as long as a pause that ends a sitting.
                    buffering && ListeningRules.isOver(current, now) -> stopSitting(now)
                    !buffering && !current.isPlaying -> {
                        val (next, ended) = ListeningRules.play(current, current.fileId, now, percentage)
                        sitting = next
                        persistSitting(ended)
                    }
                    !buffering -> sitting = ListeningRules.tick(current, now, percentage)
                }
            } else if (!buffering) {
                // Playing again after a stall ended the last sitting.
                sitting = ListeningRules.play(null, file.fileId, now, percentage).first
                persistSitting()
            }
            if (now - lastSave >= ListeningRules.SAVE_INTERVAL) saveWhilePlaying()
        } else {
            val current = sitting
            if (current != null && ListeningRules.isOver(current, now)) {
                // Paused too long: the sitting ends where the pause began.
                stopSitting(now)
                requestSync()
            }
        }
        if (chapterIndex != nowPlayingChapter) updateNowPlaying()
    }

    /**
     * Logs a wait for the stream long enough to notice. A stream that keeps
     * waiting may have lost the server, which ExoPlayer doesn't say: a quick
     * check finds out, and if it's gone, playback stops and says so.
     */
    private fun noteWaiting(waiting: Boolean, now: Double) {
        val fileId = file?.fileId ?: return
        if (waiting) {
            val since = waitingSince ?: now
            waitingSince = since
            if (!checkedWhileWaiting && !playingDownload && now - since >= 5) {
                checkedWhileWaiting = true
                // Another address may have taken over while the stream played
                // what it had, which says nothing new to the app: the stream
                // loads again there all the same.
                scope.launch {
                    client.checkServer()
                    client.addressInUse?.let(::addressChanged)
                }
            }
            if (!waitingLogged && now - since >= 3) {
                waitingLogged = true
                log("file $fileId: waiting to play for 3 s, at ${currentPosition().toInt()} s, buffered to ${exo.bufferedPosition / 1000} s, state ${exo.playbackState}")
            }
        } else {
            val since = waitingSince ?: return
            waitingSince = null
            checkedWhileWaiting = false
            if (waitingLogged) {
                waitingLogged = false
                log("file $fileId: ${if (isPlaying) "playing" else "paused"} after waiting ${(now - since).toInt()} s")
            }
        }
    }

    /** The periodic save while playing. */
    private fun saveWhilePlaying() {
        val file = file ?: return
        val current = sitting
        if (current == null) {
            savePosition()
            persistSitting()
            return
        }
        lastSave = nowSeconds()
        val (seconds, percent, at) = Triple(exactPosition, percentage, lastSave)
        write("save the place") { store.recordListening(file.fileId, seconds, percent, at, current) }
    }

    /** Saves the place locally and queues it for the server. */
    private fun savePosition(atEnd: Boolean = false) {
        val file = file ?: return
        lastSave = nowSeconds()
        val seconds = exactPosition
        val percent = percentage
        val at = lastSave
        val current = sitting
        write("save the place") { store.recordPosition(file.fileId, seconds, percent, at, atEnd, current) }
    }

    /** Keeps the sitting, and queues the session of one that ended, which asks for a sync. */
    private fun persistSitting(ended: FinishedSession? = null) {
        val current = sitting
        write("keep the sitting") { store.saveSitting(current, ended) }
        if (ended != null) requestSync()
    }

    /** Ends the sitting, if any, recording its session. */
    private fun stopSitting(at: Double) {
        val current = sitting ?: return
        sitting = null
        persistSitting(ListeningRules.finish(current, at))
    }

    /** Playback reached the end of the File, which finishes the Read-through underway, as in the web player. */
    private fun reachedEnd() {
        val file = file ?: return
        // Tracks the server changed while they played, as by a Scan finding
        // one more, end where the old ones did, streamed or from a Download
        // whose replacement hasn't arrived: they go on from there, streaming
        // the new ones, rather than finish a Book whose audio goes on.
        val built = builtTracks
        if (built != null && built != TrackList.key(file.tracks) && !ListeningRules.isAtEnd(currentPosition(), file.duration)) {
            val at = currentPosition()
            log("file ${file.fileId}: its Tracks changed while it played, so it goes on with the new ones at ${at.toInt()} s")
            halt()
            placeAt(at)
            teardownItem()
            if (!client.reachability.allowsRequests) {
                showNeedsConnection(client.reachability.connection)
                return
            }
            streamNext = true
            play()
            return
        }
        if (owns) exo.pause()
        isPlaying = false
        isBuffering = false
        pausedAt = null
        if (sleepTimer != SleepTimer.Off) chooseSleepTimer(SleepTimer.Off)
        placeAt(file.duration)
        val now = nowSeconds()
        sitting?.let { sitting = ListeningRules.pause(it, now, 1.0) }
        savePosition(atEnd = true)
        stopSitting(now)
        updateNowPlaying()
        requestSync()
        downloads.finished(file.fileId)
    }

    /**
     * A File's Download arrived, went, or was replaced. The open File, while
     * it isn't playing, lets go of what it loaded, so it plays from the
     * Download as it is now, or streams once the Download is gone: a
     * replaced Download's old folder of Tracks is deleted. Playing on, it
     * keeps what it has: a stream already buffered, or a removed Download's
     * files, which stay readable while they're open. Paused for a call, it
     * keeps what it loaded, which hears when the call ends.
     */
    fun downloadChanged(fileId: Long) {
        if (file?.fileId != fileId || !loaded || isPlaying || interrupted) return
        placeAt(currentPosition())
        teardownItem()
    }

    /**
     * Follows the open File in the catalog: an edit, such as renamed
     * chapters, shows at once, and a File removed from the user's Libraries
     * closes the player. It also offers a place another device synced while
     * the File is open, but never jumps to it.
     */
    private fun watchCatalog(fileId: Long) {
        fileWatch?.cancel()
        placeWatch?.cancel()
        fileWatch = scope.launch {
            store.observe { listeningFile(it, fileId) }.distinctUntilChanged().collect { catalogChanged(it, fileId) }
        }
        placeWatch = scope.launch {
            // The first is what open() already read.
            var first = true
            store.observe { serverPlace(it, fileId) }.distinctUntilChanged().collect {
                if (first) first = false else serverPlaceChanged(it)
            }
        }
    }

    private fun catalogChanged(updated: ListeningFile?, fileId: Long) {
        if (file?.fileId != fileId) return
        if (updated == null) {
            // A File opening in its place, as the user chose, isn't stopped,
            // and Now Playing stays open for it.
            val replacing = loading?.isActive == true
            close(stopOpening = !replacing)
            if (!replacing) onFileGone?.invoke()
            return
        }
        if (updated != file) {
            val coverChanged = updated.coverVersion != file?.coverVersion
            // A stream of Tracks the server changed, as after a Scan gave
            // them new ids, is built again from the new ones, from the same
            // place, unless it's playing on what it has. A new path or title
            // tag alone changes nothing it plays.
            if (streamIsStale(updated.tracks) && !isPlaying && !interrupted) {
                placeAt(currentPosition())
                teardownItem()
            }
            file = updated
            placeAt(exactPosition)
            if (coverChanged) loadArtwork(updated)
            updateNowPlaying()
        }
    }

    private fun serverPlaceChanged(place: ServerPlace?) {
        if (place != null) {
            if (place.isSameMove(dismissedOffer)) return
            // A renamed Device sends its place again: the offer shown takes the new name.
            if (place.isSameMove(offer)) {
                if (place != offer) offer = place
                return
            }
        }
        // Loaded but neither listened to nor on screen, the File is as good
        // as unopened. So it is when the server's place was reset, unless
        // it's playing.
        if (place == null) {
            if (isPlaying) offer = null else applyNewestPlace()
            return
        }
        if (sitting == null && !isPlaying && !onScreen) {
            applyNewestPlace()
            return
        }
        PlaceRules.offerDuringListening(place, currentPosition(), knownServerAt, accountDeviceId)?.let { offer = it }
    }

    /** Goes to where the File opens now, or offers the other device's place. It isn't the user's move, so it saves nothing. */
    private fun applyNewestPlace() {
        val fileId = file?.fileId ?: return
        val seeksBefore = seeks
        scope.launch {
            val (local, server) = try {
                store.read { localPlace(it, fileId) to serverPlace(it, fileId) }
            } catch (error: CancellationException) {
                throw error
            } catch (_: Exception) {
                return@launch
            }
            // A move the user made while the places were read, such as
            // playing a chapter, wins over the place the File opens at.
            if (file?.fileId != fileId || seeks != seeksBefore) return@launch
            val choice = PlaceRules.open(local, server, accountDeviceId)
            knownServerAt = server?.occurredAt
            val other = choice.offer
            if (other != null && !other.isSameMove(dismissedOffer)) {
                offer = other
                return@launch
            }
            offer = null
            if (abs(choice.start - currentPosition()) > 1) {
                move(choice.start)
                retargetSleep()
            }
        }
    }

    /** Closes the File, keeping what was listened, as when it's no longer in the user's Libraries. */
    private fun close(stopOpening: Boolean = true) {
        unload(stopOpening)
        settings.remove(lastFileKey)
    }

    /**
     * Lets go of the File: records what was listened, stops the stream and
     * following the catalog, and, unless stopOpening is false, any File
     * opening.
     */
    private fun unload(stopOpening: Boolean = true) {
        if (stopOpening) opening++
        if (isPlaying) pause()
        stopSitting(nowSeconds())
        teardownItem()
        placeWatch?.cancel()
        fileWatch?.cancel()
        ticker?.cancel()
        ticker = null
        file = null
        offer = null
        chapterIndex = null
        problem = null
        updateNowPlaying()
    }

    /**
     * The File's saved place went, as when the user clears it, deletes the
     * Read-through underway, reads the Book again, or adds it to To Read: a
     * paused File goes back to its start, which isn't saved as a place until
     * it plays. One playing keeps going from where it is.
     */
    fun positionCleared(fileId: Long) {
        if (file?.fileId != fileId || isPlaying) return
        move(0.0)
    }

    /** Moves the playhead without saving a place. */
    private fun move(seconds: Double) {
        val file = file ?: return
        val target = seconds.coerceIn(0.0, maxOf(0.0, file.duration - 0.5))
        placeAt(target)
        if (loaded && owns) {
            val timeline = timeline
            if (timeline != null) {
                val (index, offset) = timeline.locate(target)
                exo.seekTo(index, (offset * 1000).toLong())
            } else {
                exo.seekTo((target * 1000).toLong())
            }
        }
        updateNowPlaying()
    }

    private fun teardownItem() {
        loaded = false
        timeline = null
        builtTracks = null
        builtStream = null
        failedPlayingAt = null
        interruption.forget()
        waitingSince = null
        waitingLogged = false
        checkedWhileWaiting = false
        if (owns) {
            exo.stop()
            exo.clearMediaItems()
        }
        isPlaying = false
        isBuffering = false
    }

    /** Tells the notification and the system's media controls what's playing: the chapter as the title. */
    private fun updateNowPlaying() {
        if (!owns) return
        val file = file
        nowPlayingChapter = chapterIndex
        if (file == null) {
            playback.session.show(null)
            return
        }
        // The chapter, its real length, and where in it, as the iOS app's lock screen shows.
        val bounds = chapterBounds
        playback.session.show(nowPlayingMetadata(file, artwork), (bounds.first * 1000).toLong() to (bounds.second * 1000).toLong())
    }

    /** What the notification and the system's controls show for file: the chapter playing, its length, and the cover. */
    private fun nowPlayingMetadata(file: ListeningFile, cover: ByteArray?): MediaMetadata {
        val bounds = chapterBounds
        return MediaMetadata.Builder()
            .setTitle(chapterTitle ?: file.book.title)
            .setDisplayTitle(chapterTitle ?: file.book.title)
            .setAlbumTitle(file.book.title)
            .setArtist(file.book.authors)
            .setSubtitle(file.book.title)
            .setDurationMs(((bounds.second - bounds.first) * 1000).toLong())
            .setIsPlayable(true)
            .setIsBrowsable(false)
            .apply { cover?.let { setArtworkData(it, MediaMetadata.PICTURE_TYPE_FRONT_COVER) } }
            .build()
    }

    /** The notification's artwork: the File's own cover, the audiobook's, never its Book's, which can be an ebook's. */
    private fun loadArtwork(loaded: ListeningFile) {
        artwork = null
        if (loaded.coverVersion.isEmpty()) return
        scope.launch {
            val bytes = covers.bytes(CoverKey(CoverOwner.File(loaded.fileId), loaded.coverVersion), CoverFiles.sizeFor(ARTWORK_SIZE))
            // Not for a File or a cover since replaced.
            if (file?.fileId != loaded.fileId || file?.coverVersion != loaded.coverVersion) return@launch
            artwork = bytes
            updateNowPlaying()
        }
    }

    private companion object {
        const val ARTWORK_SIZE = 512

        /** How many times a stream's request is tried again, a second more apart each time up to five: about 25 seconds in all. */
        const val STREAM_RETRIES = 8

        /** How long resuming from headphones waits for a cover that isn't loaded. */
        const val RESUME_COVER_WAIT_MS = 1_000L

        /** What [builtTracks] says of one file loaded for a File of several Tracks: no [TrackList.key] is. */
        const val ONE_FILE = "one file"
    }
}
