package com.netspline.app

import android.content.Context
import androidx.work.ListenableWorker
import androidx.work.WorkerFactory
import androidx.work.WorkerParameters
import com.netspline.app.work.LaterWorker
import com.netspline.app.work.NoticeWorker
import com.netspline.app.work.SyncWorker
import com.netspline.app.work.TransferWorker

/**
 * What phones have saved under the name this app had before Netspline. An update finds the pairing,
 * the account and the backups under these names, so none of them change. The home screen's
 * icon is one more: see the activity-alias in AndroidManifest.xml.
 */
object Kept {
    const val DATABASE = "burrow.db"

    // Keys in the Android Keystore. What they seal can't be opened with any other.
    const val DEVICE_KEY = "burrow-device-key"
    const val ACCOUNT_KEY = "burrow-account"
    const val PLACES_KEY = "burrow-places"
    fun peerKey(id: String) = "burrow-peer-$id"

    /** Another server in the list of connections, and in the call that hands it to a server. */
    const val SERVER_KIND = "burrow"

    /** This app's entry in Android's file picker, which other apps and Android remember. */
    const val DOCUMENTS_ROOT = "burrow"

    /** The package the classes were in. */
    private const val PACKAGE = "io.github.xattribution.burrow."

    /** Android keeps scheduled work with the name of its class. What was scheduled before goes to the class of today. */
    object Workers : WorkerFactory() {
        override fun createWorker(appContext: Context, workerClassName: String, workerParameters: WorkerParameters): ListenableWorker? =
            if (!workerClassName.startsWith(PACKAGE)) null // WorkManager makes the others itself
            else when (workerClassName.removePrefix(PACKAGE)) {
                "work.SyncWorker" -> SyncWorker(appContext, workerParameters)
                "work.TransferWorker" -> TransferWorker(appContext, workerParameters)
                "work.LaterWorker" -> LaterWorker(appContext, workerParameters)
                "work.NoticeWorker" -> NoticeWorker(appContext, workerParameters)
                else -> null
            }
    }
}
