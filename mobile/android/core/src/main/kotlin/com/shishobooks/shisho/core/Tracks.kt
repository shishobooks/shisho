package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.FeedTrack
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import java.io.File

/**
 * One of an audiobook File's Tracks (ADR 0035): one audio file on the
 * server, played in order with the others as one audiobook. A time in the
 * File counts from the start of its first Track. A server speaking app
 * protocol 1 sends none, and its audiobook File is one Track at the File's
 * own routes (ADR 0037).
 */
@Serializable
data class AudioTrack(
    /**
     * The server's id for the Track, which names its routes. It changes when
     * a Scan finds the Track at a new path, even with the same audio, so
     * nothing kept on the device is keyed by it ([TrackList]).
     */
    val id: Long,
    /** Its place in its File, from 1. */
    @SerialName("sort_order") val sortOrder: Long,
    val duration: Double,
    @SerialName("size_bytes") val sizeBytes: Long,
    /**
     * Where it sits in its Book folder, which the File's page lists: its file
     * name, after its disc folder when it's in one.
     */
    @SerialName("relative_path") val relativePath: String = "",
    /** Its own title tag, null when it has none. */
    val title: String? = null,
) {
    companion object {
        fun of(track: FeedTrack) = AudioTrack(
            id = track.id, sortOrder = track.sortOrder, duration = track.durationSeconds, sizeBytes = track.sizeBytes,
            relativePath = track.relativePath, title = track.title,
        )
    }
}

/**
 * A File's Tracks on its one timeline: which Track a time in the File is in,
 * and how far into it, and back. ExoPlayer plays the Tracks as a playlist,
 * so every time the app keeps, its places, Reading Sessions, chapters,
 * Bookmarks, the sleep timer, and the media session, goes through this.
 * Each Track starts where the ones before it end, by the lengths the server
 * gave, so a time means the same place here as on the web.
 */
class TrackTimeline(tracks: List<AudioTrack>) {
    /** The Tracks in play order. */
    val tracks: List<AudioTrack> = tracks.sortedBy { it.sortOrder }

    /** The whole File's length. */
    val duration: Double get() = lengths.sum()

    /** Each Track's length, never below 0. */
    private val lengths = this.tracks.map { maxOf(0.0, it.duration) }

    /** Where each Track starts in the File. */
    private val starts = lengths.runningFold(0.0) { start, length -> start + length }.dropLast(1)

    /**
     * Which Track, counted from 0, seconds into the File falls in, and how
     * far into it, as the web's `locateTime`.
     */
    fun locate(seconds: Double): Pair<Int, Double> {
        if (tracks.isEmpty()) return 0 to maxOf(0.0, seconds)
        val index = TrackList.index(seconds, tracks)
        return index to (seconds - starts[index]).coerceIn(0.0, lengths[index])
    }

    /**
     * The time in the File offset seconds into the Track at index is. A
     * Track's audio that runs past its length runs no further than the next
     * Track's start.
     */
    fun fileTime(index: Int, offset: Double): Double {
        if (tracks.isEmpty()) return maxOf(0.0, offset)
        if (index > tracks.lastIndex) return duration
        val at = index.coerceAtLeast(0)
        return starts[at] + offset.coerceIn(0.0, lengths[at])
    }
}

/**
 * What a multi-Track Download is checked against and named by: each Track's
 * order, size, and duration, never its id, which a Scan changes when a
 * Book's folder or a Track is renamed. A Download whose Tracks still match
 * is kept, whatever their ids became. As iOS's `TrackList`.
 */
object TrackList {
    /**
     * The key of a File's Tracks: empty for a File of one Track or none,
     * which downloads as one file at the File's own route, as it always has.
     * Two Track lists with the same key hold the same audio.
     */
    fun key(tracks: List<AudioTrack>): String {
        val ordered = tracks.sortedBy { it.sortOrder }
        if (ordered.size <= 1) return ""
        return ordered.joinToString("|", transform = ::name)
    }

    /**
     * A Track's file name in its File's Download, without its extension: its
     * order, size, and duration in milliseconds, so it sorts in play order
     * and a Track that changed on the server doesn't match its old copy.
     */
    fun name(track: AudioTrack): String =
        "${track.sortOrder.toString().padStart(4, '0')}-${track.sizeBytes}-${Math.round(track.duration * 1000)}"

    /** The Track a name stands for, with id 0; null for anything else. */
    fun parse(name: String): AudioTrack? {
        val parts = name.split("-")
        if (parts.size != 3) return null
        val order = parts[0].toLongOrNull() ?: return null
        val size = parts[1].toLongOrNull() ?: return null
        val ms = parts[2].toLongOrNull() ?: return null
        return AudioTrack(id = 0, sortOrder = order, duration = ms / 1000.0, sizeBytes = size)
    }

    /** A Track's file name in its File's Download. */
    fun fileName(track: AudioTrack, fileType: String): String = "${name(track)}.$fileType"

    /**
     * Which Track, counted from 0, a time in the File falls in, as the web's
     * `locateTime`. Chapters are stored in whole milliseconds, so a time
     * within one of a Track's start is in that Track.
     */
    fun index(seconds: Double, tracks: List<AudioTrack>): Int {
        val ordered = tracks.sortedBy { it.sortOrder }
        var end = 0.0
        for ((index, track) in ordered.withIndex()) {
            if (index == ordered.lastIndex) break
            end += track.duration
            if (seconds < end - 0.001) return index
        }
        return maxOf(0, ordered.lastIndex)
    }

    /**
     * What a stream of the Tracks is built from: their ids, which name their
     * routes, and their order, sizes and lengths. A Track's path and title
     * tag aren't part of it, so a rename leaves a stream as it is.
     */
    fun stream(tracks: List<AudioTrack>): String =
        tracks.sortedBy { it.sortOrder }.joinToString("|") { "${it.id}:${it.sortOrder}:${it.sizeBytes}:${it.duration}" }

    /**
     * The folder a File is in, as the web's On disk section names it. A File
     * of several Tracks is in its Book folder, above any disc folder: its
     * path is its first Track's, which sits at that Track's relative path. A
     * File of one is where its file is, which its File row names.
     */
    fun folder(filepath: String, tracks: List<AudioTrack>): String {
        val first = tracks.minByOrNull { it.sortOrder }
        val folder = if (tracks.size > 1 && first != null && first.relativePath.isNotEmpty() && filepath.endsWith("/" + first.relativePath)) {
            filepath.dropLast(first.relativePath.length + 1)
        } else {
            filepath.substringBeforeLast('/', "")
        }
        return folder.ifEmpty { "/" }
    }

    /** The Tracks a Download folder holds, read back from their names, in play order. Ids aren't kept, so each is 0. */
    fun stored(folder: File): List<Pair<AudioTrack, File>> =
        folder.listFiles().orEmpty().mapNotNull { file -> parse(file.nameWithoutExtension)?.let { it to file } }.sortedBy { it.first.sortOrder }

    /** Tracks as the catalog keeps them: JSON, in play order. */
    fun encode(tracks: List<AudioTrack>): String = ShishoJson.encodeToString(LIST, tracks.sortedBy { it.sortOrder })

    /** Tracks the catalog kept, or none for anything else. */
    fun decode(json: String?): List<AudioTrack> = try {
        json?.let { ShishoJson.decodeFromString(LIST, it) }.orEmpty()
    } catch (_: IllegalArgumentException) {
        // SerializationException is one.
        emptyList()
    }

    private val LIST = ListSerializer(AudioTrack.serializer())
}

/**
 * What a File's `requires` may name for this version to open it (ADR 0037).
 * A File that names anything else is shown as not supported, never
 * downloaded or played, and any Download of it is removed.
 */
object FileRequirements {
    /** None yet: app protocol 2's baseline covers Tracks. */
    val KNOWN: Set<String> = emptySet()

    fun supported(requires: List<String>): Boolean = requires.all { it in KNOWN }

    /** A SQL condition on a `book_files` row, aliased alias, that holds when this version knows everything its File requires. */
    fun sql(alias: String): String {
        val column = if (alias.isEmpty()) "requires" else "$alias.requires"
        val allowed = if (KNOWN.isEmpty()) "" else " WHERE value NOT IN (${KNOWN.sorted().joinToString(",") { "'$it'" }})"
        return "NOT EXISTS (SELECT 1 FROM json_each($column)$allowed)"
    }
}
