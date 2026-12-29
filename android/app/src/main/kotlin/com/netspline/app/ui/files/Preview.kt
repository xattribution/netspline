package com.netspline.app.ui.files

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.pdf.PdfRenderer
import android.net.Uri
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.annotation.OptIn as AndroidOptIn
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.PlayerView
import com.netspline.app.core.Entry
import com.netspline.app.data.Opened
import com.netspline.app.data.Place
import com.netspline.app.data.RemoteFileProvider
import com.netspline.app.data.ServerFs
import com.netspline.app.graph
import com.netspline.app.media.FilmPlayer
import com.netspline.app.media.Kinds
import com.netspline.app.media.Words
import com.netspline.app.ui.common.openPage
import com.netspline.app.ui.net.Type
import com.netspline.app.ui.net.look
import com.netspline.app.ui.net.said
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import okio.buffer
import okio.sink
import java.io.File

/** Shows a sound, a text, a PDF or a document where it stands. [no]: it can't, with the reason in a sentence. */
@Composable
internal fun Preview(e: Entry, what: String, place: String, modifier: Modifier, no: (String) -> Unit) = when (what) {
    "audio" -> SoundPlayer(e, place, modifier, no)
    "text" -> TextPreview(e, place, modifier, no)
    "pdf" -> PdfPreview(e, place, modifier, no)
    "page" -> PagePreview(e, place, modifier, no)
    else -> Unit
}

@AndroidOptIn(UnstableApi::class)
@Composable
private fun SoundPlayer(e: Entry, place: String, modifier: Modifier, no: (String) -> Unit) {
    val ctx = LocalContext.current
    val film = remember(e.path) { FilmPlayer(ctx, place, e, no).apply { start(play = false) } }
    DisposableEffect(film) { onDispose { film.release() } }
    AndroidView(
        factory = { PlayerView(it).apply { controllerShowTimeoutMs = 0; controllerHideOnTouch = false; setShowPreviousButton(false); setShowNextButton(false) } },
        update = { it.player = film.player; it.showController() }, modifier = modifier.height(240.dp),
    )
}

/** A text of any length: it is read on as one scrolls, and never all of it is in memory at once beyond [MOST]. */
@Composable
private fun TextPreview(e: Entry, place: String, modifier: Modifier, no: (String) -> Unit) {
    val fs = LocalContext.current.graph.places.fs(place)
    val lines = remember(e.path) { mutableStateListOf<String>() }
    val list = rememberLazyListState()
    var note by remember(e.path) { mutableStateOf("Loading…") }
    LaunchedEffect(e.path, e.mtime) {
        var open: Opened? = null
        try {
            withContext(Dispatchers.IO) {
                val o = fs.open(e.path).also { open = it }
                val words = Words()
                var got = 0L
                while (true) {
                    val b = okio.Buffer()
                    while (b.size < STEP && o.source.read(b, STEP - b.size) >= 0) Unit
                    val end = b.size < STEP
                    got += b.size
                    if (got == b.size && !Words.likely(b.snapshot(minOf(b.size, 8192L).toInt()), cut = b.size > 8192)) return@withContext withContext(Dispatchers.Main) { if (e.size > 0) no("This doesn’t look like text.") else note = "This file is empty." }
                    val more = words.read(b.readByteArray(), end)
                    withContext(Dispatchers.Main) { lines.addAll(more); note = if (end) "" else if (got >= MOST) "The file goes on. Download it to see all of it." else "Loading…" }
                    if (end || got >= MOST) return@withContext
                    // the next part once someone comes near the end of this one
                    snapshotFlow { list.firstVisibleItemIndex + 400 > lines.size }.first { it }
                }
            }
        } catch (x: CancellationException) {
            throw x
        } catch (x: Exception) {
            note = said(x)
        } finally {
            withContext(NonCancellable + Dispatchers.IO) { runCatching { open?.close() } }
        }
    }
    SelectionContainer(modifier) {
        LazyColumn(state = list, contentPadding = PaddingValues(12.dp)) {
            itemsIndexed(lines) { _, l -> Text(l, style = Type.s.copy(fontFamily = if (e.kind == "code" || e.ext in setOf("log", "csv", "json", "xml")) FontFamily.Monospace else Type.s.fontFamily)) }
            if (note.isNotEmpty()) item { Text(note, Modifier.padding(top = 8.dp), style = Type.s, color = look.ink2) }
        }
    }
}

private const val STEP = 256L * 1024
private const val MOST = 24L shl 20

/** A drawing as a picture on a page: what it may hold of scripts isn't run there. */
private suspend fun drawing(fs: com.netspline.app.data.PlaceFs, e: Entry): String? = withContext(Dispatchers.IO) {
    if (e.size > 10 shl 20) return@withContext null
    val b = fs.open(e.path).use { it.source.readByteString() }
    "<!doctype html><meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; img-src data:; style-src 'unsafe-inline'\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><style>body{margin:0;background:#fff}img{display:block;width:100%;height:auto}</style><img src=\"data:image/svg+xml;base64,${b.base64()}\">"
}

/** What stands in a document or an archive. Nothing on that page can run or load anything. */
@Composable
private fun PagePreview(e: Entry, place: String, modifier: Modifier, no: (String) -> Unit) {
    val ctx = LocalContext.current
    val fs = ctx.graph.places.fs(place)
    val page by produceState<String?>(null, e.path, e.mtime) {
        value = try {
            (if (e.ext == "svg") drawing(fs, e) else (fs as? ServerFs)?.conn?.use { it.page(e.path) }) ?: return@produceState no("This document can’t be shown here.")
        } catch (x: CancellationException) { throw x } catch (x: Exception) { return@produceState no(said(x)) }
    }
    val p = page
    val back = look.surface.toArgb()
    if (p == null) Box(modifier, contentAlignment = Alignment.Center) { Text("Loading…", color = look.ink2) } else AndroidView(
        factory = { c ->
            WebView(c).apply {
                settings.apply { javaScriptEnabled = false; blockNetworkLoads = true; allowFileAccess = false; allowContentAccess = false; builtInZoomControls = true; displayZoomControls = false }
                setBackgroundColor(back)
                webViewClient = object : WebViewClient() {
                    override fun shouldOverrideUrlLoading(v: WebView, r: WebResourceRequest): Boolean {
                        if (r.isForMainFrame && r.hasGesture() && r.url.scheme in setOf("http", "https")) runCatching { openPage(c, r.url.toString()) }
                        return true
                    }
                }
                loadDataWithBaseURL(null, p, "text/html", "utf-8", null)
            }
        },
        onRelease = { it.destroy() }, modifier = modifier,
    )
}

/** Pages are drawn when they come into view, from the parts of the file they need. */
private class Pdf(ctx: Context, uri: Uri) : AutoCloseable {
    private val fd = ctx.contentResolver.openFileDescriptor(uri, "r")!!
    private val r = try { PdfRenderer(fd) } catch (x: Exception) { fd.close(); throw x }
    private val one = Mutex() // it takes one page at a time
    private var shut = false
    val count = r.pageCount
    val shapes = arrayOfNulls<Float>(count)

    suspend fun page(i: Int, width: Int): Bitmap? = withContext(Dispatchers.IO) {
        one.withLock {
            if (shut) return@withLock null
            r.openPage(i).use { p ->
                shapes[i] = p.width.toFloat() / p.height
                var w = width
                var h = (width.toFloat() * p.height / p.width).toInt().coerceAtLeast(1)
                if (w.toLong() * h > MOST_POINTS) { val k = kotlin.math.sqrt(MOST_POINTS.toDouble() / (w.toLong() * h)); w = (w * k).toInt().coerceAtLeast(1); h = (h * k).toInt().coerceAtLeast(1) }
                Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888).also { it.eraseColor(android.graphics.Color.WHITE); p.render(it, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY) }
            }
        }
    }

    suspend fun shut() = withContext(NonCancellable + Dispatchers.IO) { one.withLock { close() } }
    override fun close() { if (!shut) { shut = true; r.close(); fd.close() } }

    companion object { private const val MOST_POINTS = 12_000_000L }
}

@Composable
private fun PdfPreview(e: Entry, place: String, modifier: Modifier, no: (String) -> Unit) {
    val ctx = LocalContext.current
    val pdf by produceState<Pdf?>(null, e.path, e.mtime) {
        val p = try {
            withContext(Dispatchers.IO) { Pdf(ctx, RemoteFileProvider.uriFor(ctx, e, place)) }
        } catch (x: CancellationException) { throw x } catch (x: SecurityException) { return@produceState no("This PDF is protected with a password.") } catch (x: Exception) { return@produceState no("This PDF can’t be shown. The file may be damaged.") }
        value = p
        try { kotlinx.coroutines.awaitCancellation() } finally { p.shut() }
    }
    var zoom by remember(e.path) { mutableFloatStateOf(1f) }
    val p = pdf
    BoxWithConstraints(modifier.background(look.fill).pointerInput(Unit) {
        awaitEachGesture {
            awaitFirstDown(requireUnconsumed = false, pass = androidx.compose.ui.input.pointer.PointerEventPass.Initial)
            do {
                val ev = awaitPointerEvent(androidx.compose.ui.input.pointer.PointerEventPass.Initial)
                if (ev.changes.count { it.pressed } > 1) { zoom = (zoom * ev.calculateZoom()).coerceIn(1f, 4f); ev.changes.forEach { it.consume() } }
            } while (ev.changes.any { it.pressed })
        }
    }, contentAlignment = Alignment.Center) {
        if (p == null) Text("Loading…", color = look.ink2) else {
            val wide = maxWidth
            val points = with(LocalDensity.current) { wide.roundToPx() }
            LazyColumn(Modifier.fillMaxSize().horizontalScroll(rememberScrollState()), contentPadding = PaddingValues(vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                items(p.count) { i ->
                    val sharp = kotlin.math.ceil(zoom).toInt().coerceAtMost(3)
                    val page by produceState<Bitmap?>(null, i, sharp, points) { p.page(i, points * sharp)?.let { value = it } }
                    val shape = page?.let { it.width.toFloat() / it.height } ?: p.shapes[i] ?: p.shapes.firstNotNullOfOrNull { it } ?: .707f
                    Box(Modifier.width(wide * zoom).aspectRatio(shape).background(Color.White)) {
                        page?.let { Image(it.asImageBitmap(), "Page ${i + 1}", Modifier.fillMaxSize(), contentScale = ContentScale.FillBounds) }
                    }
                }
            }
        }
    }
}

/** Downloads a file into the app's cache (cleared by the system as needed), under a name of its own: the file's comes from elsewhere. */
suspend fun fetchToCache(ctx: Context, path: String, size: Long, place: String = Place.HOME, progress: (Float) -> Unit): File = withContext(Dispatchers.IO) {
    val dir = File(ctx.cacheDir, "open").apply { mkdirs() }
    val out = File(dir, java.util.UUID.randomUUID().toString())
    ctx.graph.places.fs(place).open(path).use { r ->
        out.sink().buffer().use { sink ->
            var got = 0L
            val buf = okio.Buffer()
            while (true) {
                val n = r.source.read(buf, 256 * 1024)
                if (n < 0) break
                sink.write(buf, n)
                got += n
                if (size > 0) progress(got.toFloat() / size)
            }
        }
    }
    out
}

/**
 * Hands the file to another app (a PDF reader, a 3D viewer, a video player).
 * It reads the file straight from where it is, through [RemoteFileProvider],
 * so nothing has to download first.
 */
fun openWith(ctx: Context, place: String, e: Entry, direct: Boolean = false) {
    val uri = RemoteFileProvider.uriFor(ctx, e, place)
    val i = Intent(Intent.ACTION_VIEW).setDataAndType(uri, RemoteFileProvider.mimeOf(e.name)).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
    try {
        // direct: the app chosen for that kind, and only where there are several and none is chosen does the phone ask
        ctx.startActivity(if (direct) i else Intent.createChooser(i, "Open ${e.name} with").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    } catch (x: ActivityNotFoundException) {
        throw IllegalStateException("No app on this phone opens .${e.ext} files.")
    }
}

