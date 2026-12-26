package io.github.xattribution.burrow.ui.files

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.pdf.PdfRenderer
import android.os.ParcelFileDescriptor
import androidx.annotation.OptIn as AndroidOptIn
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.rememberTransformableState
import androidx.compose.foundation.gestures.transformable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.MediaItem
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.ui.PlayerView
import coil3.compose.AsyncImage
import io.github.xattribution.burrow.core.Entry
import io.github.xattribution.burrow.core.Info
import io.github.xattribution.burrow.data.Place
import io.github.xattribution.burrow.data.RemoteFileProvider
import io.github.xattribution.burrow.graph
import io.github.xattribution.burrow.media.ChannelDataSource
import io.github.xattribution.burrow.media.FileImageFetcher
import io.github.xattribution.burrow.ui.common.friendly
import io.github.xattribution.burrow.ui.common.kindIcon
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okio.buffer
import okio.sink

@Composable
internal fun Preview(d: Info, place: String, modifier: Modifier) {
    val e = d.entry
    when (d.preview) {
        "image" -> ZoomableImage(e.path, e.mtime, place, modifier)
        "video", "audio" -> MediaPlayer(e.path, place, modifier)
        "text" -> TextPreview(e.path, place, modifier)
        "pdf" -> PdfPreview(e.path, e.size, place, modifier)
        else -> Box(modifier.heightIn(min = 160.dp), contentAlignment = Alignment.Center) {
            Icon(kindIcon(e.kind, e.dir), null, Modifier.size(72.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
private fun ZoomableImage(path: String, mtime: Long, place: String, modifier: Modifier) {
    var scale by remember { mutableFloatStateOf(1f) }
    var offset by remember { mutableStateOf(androidx.compose.ui.geometry.Offset.Zero) }
    val state = rememberTransformableState { zoom, pan, _ ->
        scale = (scale * zoom).coerceIn(1f, 6f)
        offset = if (scale == 1f) androidx.compose.ui.geometry.Offset.Zero else offset + pan
    }
    Box(modifier.background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.3f)).transformable(state), contentAlignment = Alignment.Center) {
        AsyncImage(
            model = FileImageFetcher.Image(path, mtime, place), contentDescription = null, contentScale = ContentScale.Fit,
            modifier = Modifier.fillMaxWidth().graphicsLayer(scaleX = scale, scaleY = scale, translationX = offset.x, translationY = offset.y),
        )
    }
}

@AndroidOptIn(UnstableApi::class)
@Composable
private fun MediaPlayer(path: String, place: String, modifier: Modifier) {
    val ctx = LocalContext.current
    val player = remember(path) {
        ExoPlayer.Builder(ctx).setMediaSourceFactory(DefaultMediaSourceFactory(ChannelDataSource.Factory(ctx.graph.places))).build().apply {
            setMediaItem(MediaItem.fromUri(ChannelDataSource.uriFor(path, place)))
            prepare()
        }
    }
    DisposableEffect(player) { onDispose { player.release() } }
    AndroidView(factory = { PlayerView(it).apply { this.player = player } }, modifier = modifier.heightIn(min = 220.dp))
}

@Composable
private fun TextPreview(path: String, place: String, modifier: Modifier) {
    val fs = LocalContext.current.graph.places.fs(place)
    var text by remember(path) { mutableStateOf<String?>(null) }
    LaunchedEffect(path) {
        text = runCatching { fs.open(path).use { o -> withContext(Dispatchers.IO) { val b = okio.Buffer(); o.source.read(b, 256 * 1024); b.readUtf8() } } }.getOrElse { friendly(it) }
    }
    SelectionContainer {
        Text(
            text ?: "Loading…", style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
            modifier = modifier.background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.3f)).padding(12.dp).verticalScroll(rememberScrollState()),
        )
    }
}

@Composable
private fun PdfPreview(path: String, size: Long, place: String, modifier: Modifier) {
    val ctx = LocalContext.current
    var pages by remember(path) { mutableStateOf<List<Bitmap>?>(null) }
    var progress by remember { mutableStateOf<Float?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val p = pages
    if (p == null) {
        Column(modifier.padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (progress != null) LinearProgressIndicator(progress = { progress!! }, modifier = Modifier.fillMaxWidth())
            else Button(onClick = {
                scope.launch {
                    progress = 0f
                    try {
                        val f = fetchToCache(ctx, path, size, place) { progress = it }
                        pages = withContext(Dispatchers.IO) { try { renderPdf(f, ctx.resources.displayMetrics.widthPixels) } finally { f.delete() } }
                    } catch (e: Exception) {
                        err = friendly(e)
                    } finally {
                        progress = null
                    }
                }
            }) { Text("Show the PDF") }
            err?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        }
    } else {
        LazyColumn(modifier.heightIn(max = 900.dp)) {
            items(p) { bmp -> Image(bmp.asImageBitmap(), null, Modifier.fillMaxWidth().padding(vertical = 4.dp), contentScale = ContentScale.FillWidth) }
        }
    }
}

/** Renders up to 50 pages at screen width. */
private fun renderPdf(f: File, width: Int): List<Bitmap> {
    ParcelFileDescriptor.open(f, ParcelFileDescriptor.MODE_READ_ONLY).use { fd ->
        PdfRenderer(fd).use { r ->
            return (0 until minOf(r.pageCount, 50)).map { i ->
                r.openPage(i).use { page ->
                    val h = (width.toFloat() * page.height / page.width).toInt().coerceAtLeast(1)
                    Bitmap.createBitmap(width, h, Bitmap.Config.ARGB_8888).also {
                        it.eraseColor(android.graphics.Color.WHITE)
                        page.render(it, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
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
fun openWith(ctx: Context, place: String, e: Entry) {
    val uri = RemoteFileProvider.uriFor(ctx, e, place)
    val i = Intent(Intent.ACTION_VIEW).setDataAndType(uri, RemoteFileProvider.mimeOf(e.name)).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
    try {
        ctx.startActivity(Intent.createChooser(i, "Open ${e.name} with").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    } catch (x: ActivityNotFoundException) {
        throw IllegalStateException("No app on this phone opens .${e.ext} files.")
    }
}

/** What Burrow would preview a file as; for places other than a Burrow. */
fun previewOf(e: Entry): String = when {
    e.dir -> ""
    e.ext in setOf("jpg", "jpeg", "png", "gif", "webp", "bmp", "heic", "heif", "avif") -> "image"
    e.kind == "video" -> "video"
    e.kind == "audio" -> "audio"
    e.ext == "pdf" -> "pdf"
    e.ext in setOf("txt", "md", "csv", "log", "json", "yaml", "yml", "toml", "ini", "conf", "xml", "sh", "py", "go", "kt", "js") && e.size < 2 shl 20 -> "text"
    else -> ""
}
