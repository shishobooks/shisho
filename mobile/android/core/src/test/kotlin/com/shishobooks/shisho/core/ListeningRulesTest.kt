package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ListeningRulesTest {
    private val start = 1_800_000_000.0

    private fun at(seconds: Double) = start + seconds

    /** A pause of up to five minutes keeps the session going without counting the pause. */
    @Test
    fun aShortPauseKeepsTheSessionAndIsNotCounted() {
        var (sitting, ended) = ListeningRules.play(null, fileId = 5, at = at(0.0), percentage = 0.1)
        assertNull(ended)
        sitting = ListeningRules.pause(sitting, at = at(60.0), percentage = 0.2)
        ListeningRules.play(sitting, fileId = 5, at = at(60.0 + 240), percentage = 0.2).let { (next, end) ->
            sitting = next
            ended = end
        }
        assertNull(ended)
        sitting = ListeningRules.pause(sitting, at = at(400.0), percentage = 0.3)

        val session = assertNotNull(ListeningRules.finish(sitting))
        assertEquals(sitting.id, session.sittingId)
        assertEquals(at(0.0), session.startedAt)
        assertEquals(at(400.0), session.endedAt)
        assertEquals(160, session.duration)
        assertEquals(0.1, session.startPercentage)
        assertEquals(0.3, session.endPercentage)
    }

    /** A longer pause splits it: the first session ends where the pause began. */
    @Test
    fun aLongPauseSplitsTheSession() {
        var sitting = ListeningRules.play(null, fileId = 5, at = at(0.0), percentage = 0.0).first
        sitting = ListeningRules.pause(sitting, at = at(90.0), percentage = 0.1)
        assertFalse(ListeningRules.isOver(sitting, at = at(90.0 + 300)))
        assertTrue(ListeningRules.isOver(sitting, at = at(90.0 + 301)))

        val (next, ended) = ListeningRules.play(sitting, fileId = 5, at = at(1000.0), percentage = 0.1)
        val first = assertNotNull(ended)
        assertEquals(at(90.0), first.endedAt)
        assertEquals(90, first.duration)
        assertEquals(at(1000.0), next.startedAt)
        assertNotEquals(sitting.id, next.id)
        assertEquals(10.0, next.played(at(1010.0)))
    }

    @Test
    fun anotherFileEndsTheSitting() {
        var sitting = ListeningRules.play(null, fileId = 5, at = at(0.0), percentage = 0.0).first
        sitting = ListeningRules.pause(sitting, at = at(30.0), percentage = 0.1)
        val (next, ended) = ListeningRules.play(sitting, fileId = 6, at = at(40.0), percentage = 0.0)
        assertEquals(5L, ended?.fileId)
        assertEquals(6L, next.fileId)
    }

    /** A sitting the app was killed during ends at its last save. */
    @Test
    fun aSittingFoundAfterARelaunchEndsAtItsLastSave() {
        var sitting = ListeningRules.play(null, fileId = 5, at = at(0.0), percentage = 0.0).first
        sitting = ListeningRules.tick(sitting, at = at(45.0), percentage = 0.2)
        val json = ShishoJson.encodeToString(ListeningSitting.serializer(), sitting)
        val restored = ShishoJson.decodeFromString(ListeningSitting.serializer(), json)

        val session = assertNotNull(ListeningRules.finish(restored))
        assertEquals(at(45.0), session.endedAt)
        assertEquals(45, session.duration)
    }

    @Test
    fun nothingPlayedMakesNoSession() {
        val sitting = ListeningRules.play(null, fileId = 5, at = at(0.0), percentage = 0.0).first
        assertNull(ListeningRules.finish(ListeningRules.pause(sitting, at = at(0.5), percentage = 0.0)))
    }

    @Test
    fun theEndIsHalfASecondFromIt() {
        assertTrue(ListeningRules.isAtEnd(99.6, duration = 100.0))
        assertFalse(ListeningRules.isAtEnd(99.4, duration = 100.0))
        assertFalse(ListeningRules.isAtEnd(0.0, duration = 0.0))
    }
}

class PlaceRulesTest {
    private val now = 1_800_000_000.0

    private fun server(seconds: Double, at: Double, device: String? = "other") =
        ServerPlace(seconds = seconds, occurredAt = now + at, deviceId = device, source = "web_reader")

    private fun local(seconds: Double, at: Double, pending: Boolean, base: Double? = null) =
        LocalPlace(seconds = seconds, updatedAt = now + at, pending = pending, base = base?.let { now + it })

    /** Unmoved since its last sync, the device takes the newest synced place. */
    @Test
    fun anUnmovedDeviceJumpsToTheNewestPlace() {
        val choice = PlaceRules.open(local(100.0, -600.0, pending = false), server(900.0, -60.0), ownDeviceId = "me")
        assertEquals(PlaceRules.Choice(start = 900.0, offer = null), choice)
    }

    /** A feed that hasn't brought back the device's own last move yet doesn't send it back. */
    @Test
    fun anOlderServerPlaceDoesntRewind() {
        val choice = PlaceRules.open(local(300.0, -10.0, pending = false, base = -600.0), server(100.0, -600.0), ownDeviceId = "me")
        assertEquals(300.0, choice.start)
        val own = PlaceRules.open(local(300.0, -10.0, pending = false), server(290.0, -5.0, device = "me"), ownDeviceId = "me")
        assertEquals(300.0, own.start)
    }

    /** The phone's clock never decides: a phone running an hour fast still takes a newer place from the web. */
    @Test
    fun aFastPhoneClockStillTakesTheNewerPlace() {
        val choice = PlaceRules.open(local(100.0, 3600.0, pending = false, base = -7200.0), server(900.0, -60.0), ownDeviceId = "me")
        assertEquals(900.0, choice.start)
    }

    /** Both moved: the device stays and offers the other place. */
    @Test
    fun bothMovedOffersWithoutJumping() {
        val other = server(900.0, -60.0)
        val choice = PlaceRules.open(local(300.0, -30.0, pending = true, base = -3600.0), other, ownDeviceId = "me")
        assertEquals(PlaceRules.Choice(start = 300.0, offer = other), choice)
    }

    @Test
    fun onlyThisDeviceMoved() {
        val mine = server(100.0, -3600.0, device = "me")
        assertNull(PlaceRules.open(local(300.0, -30.0, pending = true, base = -3600.0), mine, ownDeviceId = "me").offer)
        val unchanged = server(100.0, -3600.0)
        assertNull(PlaceRules.open(local(300.0, -30.0, pending = true, base = -3600.0), unchanged, ownDeviceId = "me").offer)
    }

    @Test
    fun aNearbyPlaceIsntOffered() {
        assertNull(PlaceRules.open(local(300.0, -30.0, pending = true), server(303.0, -10.0), ownDeviceId = "me").offer)
    }

    @Test
    fun aPlaceArrivingWhileListeningIsOnlyOffered() {
        val known = now - 3600
        assertNotNull(PlaceRules.offerDuringListening(server(900.0, -10.0), at = 200.0, known = known, ownDeviceId = "me"))
        assertNull(PlaceRules.offerDuringListening(server(900.0, -3600.0), at = 200.0, known = known, ownDeviceId = "me"))
        assertNull(PlaceRules.offerDuringListening(server(900.0, -10.0, device = "me"), at = 200.0, known = known, ownDeviceId = "me"))
    }

    /** A place moved on the web before listening began, which the feed brings only after, is still offered. */
    @Test
    fun aPlaceFromBeforeTheSittingThatArrivesLateIsOffered() {
        val webMove = server(900.0, -120.0)
        assertEquals(webMove, PlaceRules.offerDuringListening(webMove, at = 30.0, known = now - 86400, ownDeviceId = "me"))
        assertNotNull(PlaceRules.offerDuringListening(webMove, at = 30.0, known = null, ownDeviceId = "me"))
    }

    /** Renaming or deleting a Device sends its places again, changed only in the Device. */
    @Test
    fun theSameMoveWhateverItsDeviceIsCalled() {
        val place = server(900.0, -60.0).copy(deviceName = "Pixel")
        assertTrue(place.isSameMove(place.copy(deviceName = "Robin's Pixel", deviceId = null)))
        assertFalse(place.isSameMove(place.copy(seconds = 901.0)))
        assertFalse(place.isSameMove(null))
    }
}

class AudioChaptersTest {
    private val chapters = listOf(AudioChapter("One", 0.0), AudioChapter("Two", 60.0), AudioChapter("Three", 120.0))

    @Test
    fun chapterNavigation() {
        assertEquals(1, AudioChapters.index(59.9, chapters))
        assertEquals(0, AudioChapters.index(30.0, chapters))
        assertNull(AudioChapters.index(30.0, emptyList()))
        assertEquals(60.0, AudioChapters.nextTarget(30.0, chapters))
        assertNull(AudioChapters.nextTarget(130.0, chapters))
        assertEquals(60.0, AudioChapters.previousTarget(70.0, chapters))
        assertEquals(0.0, AudioChapters.previousTarget(61.0, chapters))
        assertEquals(200.0, AudioChapters.end(2, chapters, duration = 200.0))
    }

    /** A chapter is named by its title, or by its number when it has none, never a blank. */
    @Test
    fun aChapterWithoutATitleHasOnlyItsNumber() {
        val untitled = listOf(AudioChapter("Introduction", 0.0), AudioChapter("  ", 60.0), AudioChapter("\n", 120.0))
        assertEquals("Introduction", AudioChapters.title(0, untitled))
        assertNull(AudioChapters.title(1, untitled))
        assertNull(AudioChapters.title(2, untitled))
    }

    @Test
    fun speedSteps() {
        assertEquals(1.3, PlaybackSpeed.clamp(1.0 + 0.1 + 0.1 + 0.1))
        assertEquals(4.0, PlaybackSpeed.clamp(9.0))
        assertEquals(0.5, PlaybackSpeed.clamp(0.1))
        assertEquals("1.4x", PlaybackSpeed.label(1.4))
        assertEquals("1:02:05", Format.clock(3725.0))
        assertEquals("1:05", Format.clock(65.0))
        assertEquals("0:21", Format.clock(21.9))
    }

    /** The time left is at the speed playing, and never below nothing. */
    @Test
    fun timeLeftIsAtTheSpeed() {
        assertEquals(50.0, PlaybackSpeed.timeLeft(30.0, 100.0, 1.4), 0.001)
        assertEquals(70.0, PlaybackSpeed.timeLeft(30.0, 100.0, 1.0))
        assertEquals(140.0, PlaybackSpeed.timeLeft(30.0, 100.0, 0.5))
        assertEquals(0.0, PlaybackSpeed.timeLeft(120.0, 100.0, 1.4))
    }
}

class PlayerRulesTest {
    /** A short pause picks up where it stopped; a longer one goes back a little, more the longer it was. */
    @Test
    fun smartRewindGoesBackMoreAfterLongerPauses() {
        assertEquals(0.0, SmartRewind.seconds(afterPause = 20.0))
        assertEquals(0.0, SmartRewind.seconds(afterPause = 59.0))
        assertEquals(5.0, SmartRewind.seconds(afterPause = 3 * 60.0))
        assertEquals(10.0, SmartRewind.seconds(afterPause = 20 * 60.0))
        assertEquals(20.0, SmartRewind.seconds(afterPause = 3 * 3600.0))
    }

    /** Playing again after a pause goes back by the pause, never before the start; a place chosen since plays from there. */
    @Test
    fun playingAgainGoesBackByThePause() {
        assertEquals(595.0, SmartRewind.resumeAt(600.0, pausedAt = 1_800_000_000.0, now = 1_800_000_180.0))
        assertEquals(600.0, SmartRewind.resumeAt(600.0, pausedAt = 1_800_000_000.0, now = 1_800_000_002.0))
        assertEquals(0.0, SmartRewind.resumeAt(3.0, pausedAt = 1_800_000_000.0, now = 1_800_010_800.0))
        assertEquals(600.0, SmartRewind.resumeAt(600.0, pausedAt = null, now = 1_800_000_180.0))
    }

    /** A call while playing pauses, and its end plays again, as the iOS app does. Until then the session shows it held back. */
    @Test
    fun anInterruptionPausesAndItsEndPlaysAgain() {
        val interruption = AudioInterruption()
        assertTrue(interruption.began(playing = true))
        assertTrue(interruption.resumes)
        assertTrue(interruption.ended())
        assertFalse(interruption.resumes)
        // Only once: a second end, as from a later sound, leaves it be.
        assertFalse(interruption.ended())
    }

    /** One paused already stays paused through an interruption and after it. */
    @Test
    fun anInterruptionWhilePausedNeverPlays() {
        val interruption = AudioInterruption()
        assertFalse(interruption.began(playing = false))
        assertFalse(interruption.ended())
    }

    /** Audio taken for good, as by another player, pauses, and an interruption it ends doesn't play again. */
    @Test
    fun audioLostForGoodStaysPaused() {
        val interruption = AudioInterruption()
        assertTrue(interruption.lost(playing = true))
        assertFalse(interruption.lost(playing = false))
        interruption.began(playing = true)
        assertFalse(interruption.lost(playing = false))
        assertFalse(interruption.ended())
    }

    /** Played by the listener during the interruption, or closed, it isn't played again when it ends. */
    @Test
    fun theListenersChoiceDuringAnInterruptionWins() {
        val interruption = AudioInterruption()
        interruption.began(playing = true)
        interruption.forget()
        assertFalse(interruption.ended())
    }

    /** A stream that stops with an error gets one retry per failure. */
    @Test
    fun aStreamStopIsNewOnlyOnceListeningGotSomewhere() {
        val then = 1_800_000_000.0
        assertTrue(StreamStopRules.isNew(at = then, position = 0.0, last = null))
        assertFalse(StreamStopRules.isNew(at = then + 2, position = 40.0, last = then to 0.0))
        assertFalse(StreamStopRules.isNew(at = then + 6, position = 0.5, last = then to 0.0))
        assertTrue(StreamStopRules.isNew(at = then + 60, position = 50.0, last = then to 0.0))
    }

    @Test
    fun aSkipLengthIsOneOffered() {
        assertEquals(30.0, PlayerSettings.skip(0.0))
        assertEquals(15.0, PlayerSettings.skip(15.0))
        assertEquals(30.0, PlayerSettings.skip(17.0))
    }

    /** Skip lengths and smart rewind are the installation's; speed is each File's, on each account, 1x for a new one. */
    @Test
    fun thePlayersSettingsAreKept() {
        val settings = MemorySettings()
        val player = PlayerSettings(settings)
        assertEquals(30.0, player.skipBack)
        assertEquals(30.0, player.skipForward)
        assertTrue(player.smartRewind)
        assertFalse(player.scrubsWholeBook, "the bar spans the chapter")
        player.skipBack = 15.0
        player.skipForward = 17.0
        player.smartRewind = false
        player.scrubsWholeBook = true
        assertEquals(15.0, PlayerSettings(settings).skipBack)
        assertEquals(30.0, PlayerSettings(settings).skipForward, "a length not offered is the default")
        assertFalse(PlayerSettings(settings).smartRewind)
        assertTrue(PlayerSettings(settings).scrubsWholeBook)

        val account = AccountData(java.io.File("unused"), "a")
        assertEquals(1.0, player.rate(account, 5))
        player.setRate(account, 5, 1.4000000001)
        assertEquals(1.4, player.rate(account, 5))
        assertEquals(1.0, player.rate(account, 6))
        assertEquals(1.0, player.rate(AccountData(java.io.File("unused"), "b"), 5))
        player.setRate(account, 6, 9.0)
        assertEquals(4.0, player.rate(account, 6))
    }

    /** A timer counts down only time played, and fades the last seconds. */
    @Test
    fun aSleepTimerCountsPlayedTimeAndFades() {
        var (timer, ranOut) = SleepTimerRules.played(SleepTimer.Counting(300.0, 300.0), 290.0)
        assertEquals(SleepTimer.Counting(300.0, 10.0), timer)
        assertFalse(ranOut)
        assertEquals(1f, SleepTimerRules.volume(timer), 0.001f)
        timer = SleepTimerRules.played(timer, 5.0).first
        assertEquals(0.5f, SleepTimerRules.volume(timer), 0.001f)
        SleepTimerRules.played(timer, 6.0).let { (next, out) -> timer = next; ranOut = out }
        assertEquals(SleepTimer.Off, timer)
        assertTrue(ranOut)
        assertEquals(1f, SleepTimerRules.volume(timer), 0.001f)

        assertEquals(SleepTimer.EndOfChapter, SleepTimerRules.played(SleepTimer.EndOfChapter, 1000.0).first)
        assertEquals(SleepTimer.Off, SleepTimerRules.played(SleepTimer.Off, 1000.0).first)
    }

    /** A shake starts the timer's length over; an end of chapter timer has nothing to extend. */
    @Test
    fun aShakeStartsTheLengthOver() {
        assertEquals(SleepTimer.Counting(300.0, 300.0), SleepTimerRules.extended(SleepTimer.Counting(300.0, 4.0)))
        assertEquals(SleepTimer.EndOfChapter, SleepTimerRules.extended(SleepTimer.EndOfChapter))
        assertEquals(SleepTimer.Off, SleepTimerRules.extended(SleepTimer.Off))
    }

    /** End of chapter stops where the chapter playing ends. */
    @Test
    fun endOfChapterStopsAtTheEndOfTheChapterPlaying() {
        val chapters = listOf(AudioChapter("One", 0.0), AudioChapter("Two", 3.0), AudioChapter("Three", 6.0))
        assertEquals(3.0, SleepTimerRules.chapterEnd(0.5, chapters, 9.0))
        assertEquals(6.0, SleepTimerRules.chapterEnd(4.0, chapters, 9.0))
        // Just before a boundary, which the player already shows as the next
        // chapter, the boundary is still the one to stop at.
        assertEquals(3.0, SleepTimerRules.chapterEnd(2.8, chapters, 9.0))
        // From a chapter's very start, as after going to it, its own end.
        assertEquals(6.0, SleepTimerRules.chapterEnd(3.0, chapters, 9.0))
        // In the last chapter, or without chapters, it's the end of the File.
        assertEquals(9.0, SleepTimerRules.chapterEnd(7.0, chapters, 9.0))
        assertEquals(9.0, SleepTimerRules.chapterEnd(7.0, emptyList(), 9.0))
    }

    /** At most two authors and two narrators show before "+N more", unless the user asked for everyone. */
    @Test
    fun theBylineCutsLongCasts() {
        assertEquals(PlayerPeople.Cut(2, 0, false), PlayerPeople.cut(authors = 1, narrators = 2, all = false))
        assertEquals(PlayerPeople.Cut(2, 3, false), PlayerPeople.cut(authors = 4, narrators = 3, all = false))
        assertEquals(PlayerPeople.Cut(Int.MAX_VALUE, 0, true), PlayerPeople.cut(authors = 4, narrators = 3, all = true))
        assertEquals(PlayerPeople.Cut(Int.MAX_VALUE, 0, false), PlayerPeople.cut(authors = 2, narrators = 1, all = true))
    }
}

class FileProgressTest {
    private fun listen(fileId: Long, seconds: Double) =
        ListenProgress(fileId, seconds, duration = 1000.0, underway = true, fileName = "", audiobookCount = 1, sizeBytes = 0)

    /** A File's row on the Book page says what the Listen card and the player say. */
    @Test
    fun anAudiobooksRowFollowsThePlayerThenTheListenCard() {
        val playing = PlayerPlace(fileId = 3, seconds = 500.0, duration = 1000.0)
        // The player's place, live, while it has the File.
        assertEquals(0.5, FileProgress.shown(3, audiobook = true, saved = 0.2, listen = listen(3, 300.0), player = playing))
        // Otherwise the Listen card's, when it's about the File.
        assertEquals(0.3, FileProgress.shown(3, audiobook = true, saved = 0.2, listen = listen(3, 300.0), player = null))
        assertEquals(0.3, FileProgress.shown(3, audiobook = true, saved = 0.2, listen = listen(3, 300.0), player = playing.copy(fileId = 4)))
        // A card that hasn't started says what was saved.
        assertEquals(0.2, FileProgress.shown(3, audiobook = true, saved = 0.2, listen = listen(3, 0.0), player = null))
        // Another File says what was saved with it.
        assertEquals(0.2, FileProgress.shown(3, audiobook = true, saved = 0.2, listen = listen(4, 300.0), player = null))
        assertNull(FileProgress.shown(3, audiobook = true, saved = null, listen = null, player = null))
        // An ebook's is what was saved.
        assertEquals(0.2, FileProgress.shown(3, audiobook = false, saved = 0.2, listen = listen(3, 300.0), player = playing))
    }

    /** An ebook's row on the Book page says what the Read card says when the card is about it. */
    @Test
    fun anEbooksRowFollowsTheReadCard() {
        fun read(fileId: Long, percentage: Double) = ReadProgress(fileId, percentage, underway = true)
        assertEquals(0.4, FileProgress.shown(3, audiobook = false, saved = 0.2, listen = null, player = null, read = read(3, 0.4)))
        // Another File says what was saved with it.
        assertEquals(0.2, FileProgress.shown(3, audiobook = false, saved = 0.2, listen = null, player = null, read = read(4, 0.4)))
        // A card at the start says nothing, unless a place was saved.
        assertNull(FileProgress.shown(3, audiobook = false, saved = null, listen = null, player = null, read = read(3, 0.0)))
        assertEquals(0.0, FileProgress.shown(3, audiobook = false, saved = 0.3, listen = null, player = null, read = read(3, 0.0)))
    }
}
