package com.shishobooks.shisho.player

import android.content.Context
import android.content.Intent
import androidx.annotation.OptIn
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.MediaButtonReceiver
import com.shishobooks.shisho.ShishoApp

/**
 * Media3's media button receiver, for a headphone's or car's play after the
 * app was closed, which starts the playback service to resume the last File
 * (PlaybackService.onPlaybackResumption). It starts it only when there's a
 * File to resume: started with nothing to play, the service never shows its
 * notification, and Android ends the app for that.
 */
@OptIn(UnstableApi::class)
class MediaButtons : MediaButtonReceiver() {
    override fun shouldStartForegroundService(context: Context, intent: Intent): Boolean =
        (context.applicationContext as ShishoApp).model.session?.player?.canResume == true
}
