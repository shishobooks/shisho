package com.shishobooks.shisho

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.pm.ServiceInfo
import androidx.core.app.NotificationCompat
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.ForegroundInfo
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * Transfers an account's queued Downloads (DownloadManager.runTransfers),
 * in the foreground with a notification while it does. WorkManager starts
 * it again after the process is ended, and the transfer carries on from
 * what it had.
 */
class DownloadWorker(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        val accountId = inputData.getString(ACCOUNT) ?: return Result.success()
        // The model opens the current account when the process starts for
        // this. Another account's Downloads wait until it's current again.
        val downloads = withContext(Dispatchers.Main) {
            (applicationContext as ShishoApp).model.session?.takeIf { it.account.id == accountId }?.downloads
        } ?: return Result.success()
        val left = downloads.runTransfers { count ->
            try {
                setForeground(foregroundInfo(count))
            } catch (_: IllegalStateException) {
                // Not allowed from the background on newer Androids: the
                // transfer runs without the notification, as long as it may.
            }
        }
        return if (left) Result.retry() else Result.success()
    }

    override suspend fun getForegroundInfo(): ForegroundInfo = foregroundInfo(1)

    private fun foregroundInfo(count: Int): ForegroundInfo {
        val context = applicationContext
        val manager = context.getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel(CHANNEL, context.getString(R.string.downloads), NotificationManager.IMPORTANCE_LOW))
        val notification = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.lucide_download)
            .setContentTitle(context.resources.getQuantityString(R.plurals.downloading_files, count, count))
            .setOngoing(true)
            .setSilent(true)
            .setProgress(0, 0, true)
            .build()
        return ForegroundInfo(NOTIFICATION, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
    }

    companion object {
        const val ACCOUNT = "account"
        private const val CHANNEL = "downloads"
        private const val NOTIFICATION = 2
    }
}

/**
 * Sends what the journal holds once there's a network, for changes made
 * while the app was offline or went to the background before a sync could
 * send them.
 */
class SyncWorker(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        val sent = withContext(Dispatchers.Main) { (applicationContext as ShishoApp).model.syncInBackground() }
        return if (sent) Result.success() else Result.retry()
    }

    companion object {
        /** Asks for a sync once there's a network, unless one is asked for or running already. */
        fun schedule(context: Context) {
            val request = OneTimeWorkRequestBuilder<SyncWorker>()
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork("sync", ExistingWorkPolicy.KEEP, request)
        }
    }
}
