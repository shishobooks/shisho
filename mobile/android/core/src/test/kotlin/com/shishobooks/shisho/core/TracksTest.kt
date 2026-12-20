package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertTrue

/**
 * An audiobook File's Tracks (ADR 0035): where each lies on the File's one
 * timeline, what a Download of them is checked against, and what a File may
 * require (ADR 0037).
 */
class TracksTest {
    private val tracks = listOf(
        AudioTrack(id = 7, sortOrder = 1, duration = 600.0, sizeBytes = 1000),
        AudioTrack(id = 8, sortOrder = 2, duration = 300.0, sizeBytes = 2000),
        AudioTrack(id = 9, sortOrder = 3, duration = 900.0, sizeBytes = 3000),
    )

    @Test
    fun aTimeInTheFileIsATrackAndHowFarIntoIt() {
        // Given out of order, as nothing promises the order they're stored in.
        val timeline = TrackTimeline(tracks.reversed())
        assertEquals(1800.0, timeline.duration)
        assertEquals(0 to 0.0, timeline.locate(0.0))
        assertEquals(0 to 599.0, timeline.locate(599.0))
        assertEquals(1 to 0.0, timeline.locate(600.0))
        assertEquals(1 to 0.0, timeline.locate(599.9995), "within a millisecond of a Track's start is in that Track")
        assertEquals(2 to 100.0, timeline.locate(1000.0))
        assertEquals(2 to 900.0, timeline.locate(5000.0), "past the end is the last Track's end")
        assertEquals(0 to 0.0, timeline.locate(-3.0))
    }

    @Test
    fun aTrackAndHowFarIntoItIsATimeInTheFile() {
        val timeline = TrackTimeline(tracks)
        assertEquals(0.0, timeline.fileTime(0, 0.0))
        assertEquals(650.0, timeline.fileTime(1, 50.0))
        assertEquals(1000.0, timeline.fileTime(2, 100.0))
        // A Track's audio longer than the server says runs into the next
        // Track's time no further than its start.
        assertEquals(900.0, timeline.fileTime(1, 340.0))
        assertEquals(1800.0, timeline.fileTime(5, 0.0), "an index past the last is the end")
        for (seconds in listOf(0.0, 12.5, 600.0, 899.0, 1799.0)) {
            val (index, offset) = timeline.locate(seconds)
            assertEquals(seconds, timeline.fileTime(index, offset), 0.000001)
        }
    }

    @Test
    fun aTrackListsKeyIgnoresIds() {
        val renamed = tracks.map { it.copy(id = it.id + 100, relativePath = "CD1/${it.sortOrder}.mp3", title = "Part ${it.sortOrder}") }
        assertEquals(TrackList.key(tracks), TrackList.key(renamed.shuffled()), "a Scan's new ids, paths and titles hold the same audio")
        assertEquals("0001-1000-600000|0002-2000-300000|0003-3000-900000", TrackList.key(tracks))
        assertNotEquals(TrackList.key(tracks), TrackList.key(tracks.map { if (it.sortOrder == 2L) it.copy(sizeBytes = 2001) else it }))
        assertNotEquals(TrackList.key(tracks), TrackList.key(tracks + AudioTrack(10, 4, 1.0, 1)))
        assertEquals("", TrackList.key(tracks.take(1)), "a File of one Track downloads at the File's own route")
        assertEquals("", TrackList.key(emptyList()))
    }

    @Test
    fun aTracksNameIsReadBack() {
        val track = AudioTrack(id = 4, sortOrder = 12, duration = 61.25, sizeBytes = 98765)
        assertEquals("0012-98765-61250", TrackList.name(track))
        assertEquals("0012-98765-61250.mp3", TrackList.fileName(track, "mp3"))
        assertEquals(AudioTrack(id = 0, sortOrder = 12, duration = 61.25, sizeBytes = 98765), TrackList.parse("0012-98765-61250"))
        assertEquals(null, TrackList.parse("cover"))
        assertEquals(null, TrackList.parse("1-2"))
    }

    @Test
    fun aFolderOfTracksIsReadBack() {
        val folder = TempFiles.folder("tracks")
        for (track in tracks.reversed()) folder.resolve(TrackList.fileName(track, "mp3")).writeText("audio")
        folder.resolve("stray.txt").writeText("not a Track")
        val stored = TrackList.stored(folder)
        assertEquals(listOf(1L, 2L, 3L), stored.map { it.first.sortOrder }, "in play order")
        assertEquals(tracks.map { it.copy(id = 0) }, stored.map { it.first })
        assertEquals(folder.resolve(TrackList.fileName(tracks[1], "mp3")), stored[1].second)
    }

    @Test
    fun aChapterIsInTheTrackItStartsIn() {
        assertEquals(0, TrackList.index(0.0, tracks))
        assertEquals(0, TrackList.index(599.0, tracks))
        assertEquals(1, TrackList.index(600.0, tracks))
        assertEquals(1, TrackList.index(599.9995, tracks), "chapters are kept in whole milliseconds")
        assertEquals(2, TrackList.index(900.0, tracks))
        assertEquals(2, TrackList.index(99999.0, tracks))
        assertEquals(0, TrackList.index(10.0, emptyList()))
    }

    @Test
    fun aFileOfTracksIsInItsBookFolder() {
        val inDisc = tracks.mapIndexed { i, t -> t.copy(relativePath = if (i == 0) "CD1/01 Opening.mp3" else "CD1/0${i + 1}.mp3") }
        assertEquals("/library/[Isaac Asimov] I, Robot", TrackList.folder("/library/[Isaac Asimov] I, Robot/CD1/01 Opening.mp3", inDisc))
        assertEquals("/library/Book", TrackList.folder("/library/Book/01.mp3", tracks.map { it.copy(relativePath = "${it.sortOrder}.mp3") }.let { list ->
            list.mapIndexed { i, t -> if (i == 0) t.copy(relativePath = "01.mp3") else t }
        }))
        assertEquals("/library/Book", TrackList.folder("/library/Book/one.m4b", emptyList()), "a File of one is where its file is")
        assertEquals("/library/Book", TrackList.folder("/library/Book/01.mp3", tracks), "a catalog kept before paths names the file's folder")
        assertEquals("/", TrackList.folder("one.m4b", emptyList()))
    }

    @Test
    fun aStreamIsBuiltFromWhatItPlays() {
        val renamed = tracks.map { it.copy(relativePath = "new/${it.sortOrder}.mp3", title = "New") }
        assertEquals(TrackList.stream(tracks), TrackList.stream(renamed), "a path or title tag alone changes nothing it plays")
        assertNotEquals(TrackList.stream(tracks), TrackList.stream(tracks.map { it.copy(id = it.id + 1) }), "new ids name new routes")
        assertNotEquals(TrackList.stream(tracks), TrackList.stream(tracks.map { if (it.sortOrder == 1L) it.copy(duration = 601.0) else it }))
    }

    @Test
    fun tracksKeptBeforeTheirPathsStillRead() {
        val kept = """[{"id":7,"sort_order":1,"duration":600,"size_bytes":1000}]"""
        assertEquals(listOf(AudioTrack(7, 1, 600.0, 1000)), TrackList.decode(kept))
        assertEquals(emptyList(), TrackList.decode("not json"))
        assertEquals(emptyList(), TrackList.decode(null))
        val written = TrackList.encode(tracks.reversed())
        assertEquals(tracks, TrackList.decode(written), "kept in play order")
        assertTrue(ShishoJson.parseToJsonElement(written).toString().contains("\"sort_order\":1"))
    }

    @Test
    fun aFileRequiringSomethingUnknownIsntSupported() {
        assertTrue(FileRequirements.supported(emptyList()))
        assertFalse(FileRequirements.supported(listOf("chapters_v9")))
        assertEquals("NOT EXISTS (SELECT 1 FROM json_each(requires))", FileRequirements.sql(""))
        assertEquals("NOT EXISTS (SELECT 1 FROM json_each(f.requires))", FileRequirements.sql("f"))
    }

    @Test
    fun mp3IsAnAudiobook() {
        assertTrue(FileTypes.isKnown("mp3"))
        assertEquals("MP3", FileTypes.label("mp3"))
        assertTrue(FileTypes.isAudiobook("mp3"))
        assertTrue(FileTypes.isAudiobook("m4b"))
        assertFalse(FileTypes.isAudiobook("epub"))
        assertEquals("'m4b','mp3'", FileTypes.audiobookSql)
        assertTrue("mp3" in FileTypes.openable)
        assertEquals(listOf("m4b", "mp3", "cbz"), FileTypes.sorted(listOf("cbz", "mp3", "m4b")))
    }
}
