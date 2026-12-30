package com.netspline.app

import android.app.Application
import android.os.Build
import app.cash.sqldelight.driver.android.AndroidSqliteDriver
import coil3.ImageLoader
import coil3.disk.DiskCache
import coil3.gif.AnimatedImageDecoder
import coil3.memory.MemoryCache
import coil3.request.crossfade
import com.netspline.app.core.db.NetsplineDb
import com.netspline.app.core.AccountClient
import com.netspline.app.core.ConnectHttp
import com.netspline.app.core.OkHttpConnect
import com.netspline.app.data.AccountFiles
import com.netspline.app.data.Connection
import com.netspline.app.data.DeviceStore
import com.netspline.app.data.Documents
import com.netspline.app.data.KeyWrapper
import com.netspline.app.data.Place
import com.netspline.app.data.Places
import com.netspline.app.data.Tether
import com.netspline.app.media.FileImageFetcher
import com.netspline.app.media.ThumbFetcher
import com.netspline.app.work.Notifications
import com.netspline.app.work.Outbox
import com.netspline.app.work.SyncScheduler
import com.netspline.app.work.Transfers
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import okio.Path.Companion.toOkioPath

/** The app's long-lived pieces, made once per process. */
class AppGraph(val app: Application, keyWrapper: (String) -> KeyWrapper, val phoneAccess: () -> Boolean, safeStart: Boolean = false, val connectUrl: String = "", connectHttp: ConnectHttp = OkHttpConnect()) {
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    val db: NetsplineDb by lazy { NetsplineDb(AndroidSqliteDriver(NetsplineDb.Schema, app, Kept.DATABASE)) }
    val device = DeviceStore(app, keyWrapper(Kept.DEVICE_KEY))
    val tether = Tether(app.filesDir.resolve("tether"), { device.current?.info?.deviceName?.ifBlank { null } ?: Build.MODEL })
        .also { if (safeStart) it.disable() }
    val connection = Connection(app, device, tether)
    val account = AccountClient(
        AccountFiles(app, keyWrapper(Kept.ACCOUNT_KEY)), connectHttp, connectUrl, kind = "android",
        defaultName = Build.MODEL, model = "${Build.MANUFACTURER} ${Build.MODEL}".trim(), version = BuildConfig.VERSION_NAME, scope = scope, scheme = BuildConfig.SCHEME,
    )
    val places = Places(app, connection, tether, keyWrapper, phoneAccess, device, account, scope) { outbox }
    val notifications = Notifications(app)
    val scheduler = SyncScheduler(app) { db }
    private val mark = { device.current?.mark.orEmpty() }
    init {
        connection.leaving = { mark().let { if (it.isNotEmpty()) db.pairQueries.claim(it) } }
    }
    val transfers = Transfers(app, mark) { db }
    val outbox: Outbox = Outbox(app, { db }, mark) { transfers.kick() }
    val documents = Documents.of(this)

    /** What this phone is called at a place, for the names of copies made there. */
    fun nameAt(place: String): String =
        (if (place.startsWith(Place.DEVICE)) account.state.value.name else device.current?.info?.deviceName)?.ifBlank { null } ?: Build.MODEL

    fun imageLoader(): ImageLoader = ImageLoader.Builder(app)
        .components {
            add(ThumbFetcher.Factory(places), ThumbFetcher.Thumb::class)
            add(ThumbFetcher.ThumbKeyer())
            add(FileImageFetcher.Factory(places), FileImageFetcher.Image::class)
            add(FileImageFetcher.ImageKeyer())
            add(AnimatedImageDecoder.Factory())
        }
        .memoryCache { MemoryCache.Builder().maxSizePercent(app, 0.2).build() }
        .diskCache { DiskCache.Builder().directory(app.cacheDir.resolve("images").toOkioPath()).maxSizeBytes(256L shl 20).build() }
        .crossfade(true)
        .build()
}
