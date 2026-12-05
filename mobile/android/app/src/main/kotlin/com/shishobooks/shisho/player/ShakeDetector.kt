package com.shishobooks.shisho.player

import android.content.Context
import android.hardware.Sensor
import android.hardware.SensorEvent
import android.hardware.SensorEventListener
import android.hardware.SensorManager
import android.os.SystemClock
import android.os.VibrationEffect
import android.os.Vibrator
import kotlin.math.sqrt

/**
 * Notices the phone being shaken while a sleep timer counts, so a listener
 * drifting off can extend it without looking, as the iOS app does. The
 * accelerometer keeps reporting with the screen off while playback holds
 * its wake lock. Used on the main thread.
 */
class ShakeDetector(context: Context) {
    private val sensors = context.getSystemService(SensorManager::class.java)
    private val accelerometer: Sensor? = sensors?.getDefaultSensor(Sensor.TYPE_ACCELEROMETER)
    // The default vibrator; VibratorManager needs Android 12.
    private val vibrator: Vibrator? = context.getSystemService(Vibrator::class.java)

    private var onShake: (() -> Unit)? = null
    private var lastShake = 0L
    private var lastJolt = 0L

    private val listener = object : SensorEventListener {
        override fun onSensorChanged(event: SensorEvent) {
            val (x, y, z) = Triple(event.values[0], event.values[1], event.values[2])
            if (sqrt(x * x + y * y + z * z) / SensorManager.GRAVITY_EARTH > THRESHOLD) jolted()
        }

        override fun onAccuracyChanged(sensor: Sensor?, accuracy: Int) = Unit
    }

    fun start(onShake: () -> Unit) {
        val listening = this.onShake != null
        this.onShake = onShake
        if (listening) return
        accelerometer?.let { sensors?.registerListener(listener, it, SensorManager.SENSOR_DELAY_UI) }
    }

    fun stop() {
        if (onShake == null) return
        onShake = null
        sensors?.unregisterListener(listener)
    }

    /** Lets the listener feel that the shake took. */
    fun confirm() {
        vibrator?.takeIf { it.hasVibrator() }?.vibrate(VibrationEffect.createPredefined(VibrationEffect.EFFECT_DOUBLE_CLICK))
    }

    /** A jolt from the accelerometer. One alone, as from tossing the phone onto the bed, isn't a shake; two close together are. */
    private fun jolted() {
        val now = SystemClock.elapsedRealtime()
        val shake = now - lastJolt < JOLTS_WITHIN_MS
        lastJolt = now
        if (!shake || now - lastShake <= QUIET_AFTER_MS) return
        lastShake = now
        onShake?.invoke()
    }

    private companion object {
        /** How hard a jolt counts as a shake, in g, gravity included. */
        const val THRESHOLD = 2.3

        /** One shake jolts several times; it counts once in this long. */
        const val QUIET_AFTER_MS = 1_500L

        /** Two jolts this close together make a shake. */
        const val JOLTS_WITHIN_MS = 600L
    }
}
