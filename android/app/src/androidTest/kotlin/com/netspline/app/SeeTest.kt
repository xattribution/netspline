package com.netspline.app

import android.graphics.Bitmap
import android.graphics.SurfaceTexture
import android.util.Log
import android.view.Surface
import androidx.lifecycle.ViewModelProvider
import androidx.media3.common.C
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import coil3.SingletonImageLoader
import coil3.request.ErrorResult
import coil3.request.ImageRequest
import coil3.request.SuccessResult
import com.netspline.app.core.Entry
import com.netspline.app.core.PairingLink
import com.netspline.app.data.Place
import com.netspline.app.media.FileImageFetcher
import com.netspline.app.media.FilmPlayer
import com.netspline.app.media.Kinds
import com.netspline.app.media.ThumbFetcher
import com.netspline.app.ui.FilmActivity
import com.netspline.app.ui.MainActivity
import com.netspline.app.ui.net.FilePane
import com.netspline.app.ui.net.Shell
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/**
 * A file of every kind, from a real server through the app's own pieces, on a real Android with
 * its decoders. The files lie in PHOTOS/See. For each there is a line in the log under SEE, which
 * ci/view/seen.py compares with what has to be. With "shots" the viewers are opened as well, and
 * their pictures come to the app's own folder.
 */
@androidx.annotation.OptIn(UnstableApi::class)
@RunWith(AndroidJUnit4::class)
class SeeTest {
    private val app = ApplicationProvider.getApplicationContext<NetsplineApp>()
    private val g get() = app.graph
    private val args = InstrumentationRegistry.getArguments()
    private fun now() = System.nanoTime() / 1_000_000

    private suspend fun all(p: String): List<Entry> = g.connection.use { it.ls(p) }.entries.flatMap { if (it.dir) all(it.path) else listOf(it) }
    private suspend fun files(): List<Entry> {
        if (g.device.current == null) g.connection.pair(PairingLink.parse(args.getString("link") ?: error("run with -e link")), "CI emulator")
        return all("PHOTOS/See")
    }

    @Test
    fun everyKindOpens(): Unit = runBlocking {
        val fs = g.places.fs(Place.HOME)
        val es = files()
        assertTrue("there are files", es.isNotEmpty())
        for (e in es) {
            val small = if (Kinds.small(e, fs)) picture(ThumbFetcher.Thumb(e.path, e.mtime)) else "no"
            val t = now()
            val what = when (val s = Kinds.show(e, fs)) {
                "image" -> picture(ThumbFetcher.Thumb(e.path, e.mtime, screen = true)).let { if (it.startsWith("yes")) "photo, ${it.drop(4)}" else picture(FileImageFetcher.Image(e.path, e.mtime)).let { o -> if (o.startsWith("yes")) "photo, the file, ${o.drop(4)}" else "says: no picture" } } +
                    " (near: ${picture(FileImageFetcher.Image(e.path, e.mtime, whole = e.ext !in Kinds.plain), 4096)})"
                "still" -> picture(ThumbFetcher.Thumb(e.path, e.mtime, screen = true)).let { if (it.startsWith("yes")) "picture, ${it.drop(4)}" else "says: no picture" }
                "video", "audio" -> film(e, s == "video")
                "page" -> if (e.ext == "svg") "page, a drawing" else g.connection.use { it.page(e.path) }?.let { "page, ${it.length}" } ?: "says: no page"
                "pdf" -> pdf(e)
                "text" -> "text"
                else -> if (Kinds.program(e)) "says: a program" else "handed over"
            }
            Log.i("SEE", "SEE ${e.path.removePrefix("PHOTOS/See/")} | small $small | $what | ${now() - t} ms")
        }
        Log.i("SEE", "SEE done")
    }

    private suspend fun picture(d: Any, side: Int = 1080): String {
        val r = SingletonImageLoader.get(app).execute(ImageRequest.Builder(app).data(d).size(side).build())
        return when (r) { is SuccessResult -> "yes ${r.image.width}x${r.image.height}"; is ErrorResult -> "no" }
    }

    private fun pdf(e: Entry): String = runCatching {
        app.contentResolver.openFileDescriptor(com.netspline.app.data.RemoteFileProvider.uriFor(app, e), "r")!!.use { fd -> android.graphics.pdf.PdfRenderer(fd).use { "pdf, ${it.pageCount} pages" } }
    }.getOrElse { "handed over (${it.javaClass.simpleName})" }

    private suspend fun film(e: Entry, picture: Boolean): String = withContext(Dispatchers.Main) {
        var why: String? = null
        var told: String? = null
        var first = false
        val f = FilmPlayer(app, Place.HOME, e, no = { why = it }, told = { told = it })
        val p = f.player
        val texture = SurfaceTexture(1).apply { setDefaultBufferSize(640, 360) } // held on to: a decoder fails when it is collected
        val s = Surface(texture)
        if (picture) p.setVideoSurface(s)
        p.addListener(object : Player.Listener { override fun onRenderedFirstFrame() { first = true } })
        val t = now()
        f.start(play = true)
        while (why == null && now() - t < 15_000 && !(p.currentPosition > 600 && (first || !picture))) delay(20)
        val sound = p.currentTracks.groups.any { it.type == C.TRACK_TYPE_AUDIO && it.isSelected && it.isSupported }
        val out = why?.let { "says: $it" } ?: if (picture && !first) "nothing, at ${p.currentPosition}" else buildString {
            append(if (picture) "plays ${p.videoSize.width}x${p.videoSize.height}" else "plays sound")
            append(told?.let { ", silent" } ?: if (!sound) ", no sound" else "")
            if (p.duration > 4000) {
                val j = now()
                first = false
                val to = p.duration * 7 / 10
                p.seekTo(to)
                while (why == null && now() - j < 8000 && !(p.currentPosition > to + 40 && (first || !picture))) delay(10)
                append(if (why == null && now() - j < 8000) ", jump ${now() - j} ms" else ", no jump")
            }
        }
        f.release()
        s.release()
        texture.release()
        out
    }

    /** The viewers themselves, for looking at them. */
    @Test
    fun pictures() {
        if (args.getString("shots") == null) return
        val es = runBlocking { files() }.associateBy { it.name }
        val out = File(app.getExternalFilesDir(null), "see").apply { mkdirs() }
        fun shot(name: String, after: Long = 2500) {
            Thread.sleep(after)
            InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()?.let { b -> File(out, "$name.png").outputStream().use { b.compress(Bitmap.CompressFormat.PNG, 90, it) } }
        }
        fun tap(x: Float, y: Float) {
            val t = android.os.SystemClock.uptimeMillis()
            for ((what, at) in listOf(android.view.MotionEvent.ACTION_DOWN to t, android.view.MotionEvent.ACTION_UP to t + 40)) {
                val m = android.view.MotionEvent.obtain(t, at, what, x, y, 0).apply { source = android.view.InputDevice.SOURCE_TOUCHSCREEN }
                InstrumentationRegistry.getInstrumentation().uiAutomation.injectInputEvent(m, true)
                m.recycle()
            }
        }
        fun back() { InstrumentationRegistry.getInstrumentation().uiAutomation.performGlobalAction(android.accessibilityservice.AccessibilityService.GLOBAL_ACTION_BACK); Thread.sleep(900) }
        ActivityScenario.launch(MainActivity::class.java).use { a ->
            for (n in args.getString("shots")!!.split(',')) {
                val e = es[n] ?: continue
                val kind = Kinds.show(e, g.places.fs(Place.HOME))
                a.onActivity { ViewModelProvider(it)[Shell::class.java].open(FilePane(Place.HOME, e, es.values.toList())) }
                shot("$n-pane", if (kind == "page") 6000 else 2500)
                if (kind == "video") {
                    a.onActivity { FilmActivity.open(it, Place.HOME, e) }
                    shot("$n-film", 6000)
                    back()
                } else if (kind == "image") {
                    val m = app.resources.displayMetrics
                    tap(m.widthPixels / 2f, m.heightPixels * .3f)
                    shot("$n-full")
                    val c = m.heightPixels / 2f
                    repeat(2) { tap(m.widthPixels / 2f, c) }
                    shot("$n-near")
                    back()
                    back()
                }
            }
        }
    }
}
