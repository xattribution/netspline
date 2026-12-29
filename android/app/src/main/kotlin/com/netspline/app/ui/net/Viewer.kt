package com.netspline.app.ui.net

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.AnimationVector2D
import androidx.compose.animation.core.VectorConverter
import androidx.compose.animation.core.calculateTargetValue
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.splineBasedDecay
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroid
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.toSize
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import com.netspline.app.core.Entry
import com.netspline.app.data.ServerFs
import com.netspline.app.graph
import com.netspline.app.media.FileImageFetcher
import com.netspline.app.media.Kinds
import com.netspline.app.media.ThumbFetcher
import com.netspline.app.ui.FilmActivity
import com.netspline.app.ui.files.Preview
import com.netspline.app.ui.files.sendFiles
import kotlinx.coroutines.launch
import kotlin.math.max
import kotlin.math.sqrt

/**
 * The picture of a file about as large as the screen: made by the device that has it, so that
 * a photo of 12 MB comes as a few hundred kB. The file itself comes where that is small or
 * moves, where nobody else can make one, and when an older device sends only a small one.
 * [onShape]: how wide it is for its height.
 */
@Composable
internal fun Shown(place: String, e: Entry, modifier: Modifier, scale: ContentScale, onNo: () -> Unit = {}, onShape: (Float) -> Unit = {}) {
    val ctx = LocalContext.current
    val made = remember(place, e) { ctx.graph.places.fs(place) is ServerFs }
    val photo = Kinds.show(e, ctx.graph.places.fs(place)) == "image"
    val own = e.ext in Kinds.plain
    // the file, or one the device makes; the other when that didn't do
    var file by remember(e.path, e.mtime) { mutableStateOf(!made && photo || own && (e.size < 500_000 || e.ext in Kinds.moving && e.size < 20 shl 20)) }
    var tried by remember(e.path, e.mtime) { mutableStateOf(false) }
    val small = ThumbFetcher.Thumb(e.path, e.mtime, place)
    val other = { if (!tried && made && photo && own) { tried = true; file = !file } else onNo() }
    AsyncImage(
        ImageRequest.Builder(ctx).data(if (file) FileImageFetcher.Image(e.path, e.mtime, place) else small.copy(screen = true)).placeholderMemoryCacheKey(small.key).build(),
        e.name, modifier, contentScale = scale,
        onError = { other() },
        onSuccess = { r ->
            val s = r.painter.intrinsicSize
            if (s.width > 0 && s.height > 0) onShape(s.width / s.height)
            if (!file && !tried && own && max(s.width, s.height) in 1f..400f && e.size > 60_000) { tried = true; file = true }
        },
    )
}

/** What there is to see, on the whole screen: photos and films to swipe through, or one text or document. */
@Composable
internal fun Viewer(place: String, first: Entry, among: List<Entry>, onClose: () -> Unit) = Dialog(onClose, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
    val ctx = LocalContext.current
    val shell = LocalShell.current
    val g = ctx.graph
    val what = Kinds.show(first, g.places.fs(place))
    val paper = what in setOf("text", "pdf", "page")
    var bars by rememberSaveable { mutableStateOf(true) }
    val window = (LocalView.current.parent as? DialogWindowProvider)?.window
    SideEffect {
        window?.let {
            WindowCompat.getInsetsController(it, it.decorView).run {
                systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                if (!paper) { isAppearanceLightStatusBars = false; isAppearanceLightNavigationBars = false }
                if (bars) show(WindowInsetsCompat.Type.systemBars()) else hide(WindowInsetsCompat.Type.systemBars())
            }
        }
    }
    if (paper) return@Dialog Box(Modifier.fillMaxSize().background(look.surface).safeDrawingPadding()) {
        var why by remember { mutableStateOf<String?>(null) }
        Box(Modifier.fillMaxSize().padding(top = 52.dp)) { if (why == null) Preview(first, what, place, Modifier.fillMaxSize()) { why = it } else Text(why.orEmpty(), Modifier.align(Alignment.Center).padding(32.dp), textAlign = TextAlign.Center) }
        Bar(first, look.ink, onClose, null)
    }
    val all = remember { if (among.any { it.path == first.path }) among else listOf(first) }
    val pages = rememberPagerState(all.indexOfFirst { it.path == first.path }) { all.size }
    var close by remember { mutableStateOf(false) } // someone went close to it, so a finger moves the picture
    val scope = rememberCoroutineScope()
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Box(
        Modifier.fillMaxSize().background(Color.Black).focusRequester(focus).focusable().onKeyEvent { k ->
            val step = when (k.key) { Key.DirectionLeft -> -1; Key.DirectionRight -> 1; else -> 0 }
            if (step != 0 && k.type == KeyEventType.KeyDown) scope.launch { pages.animateScrollToPage((pages.currentPage + step).coerceIn(all.indices)) }
            step != 0
        },
    ) {
        HorizontalPager(pages, Modifier.fillMaxSize(), pageSpacing = 24.dp, beyondViewportPageCount = 1, userScrollEnabled = !close, key = { all[it].path }) { i ->
            val e = all[i]
            if (Kinds.film(e)) Box(Modifier.fillMaxSize().pointerInput(Unit) { detectTapGestures { bars = !bars } }, contentAlignment = Alignment.Center) {
                Shown(place, e, Modifier.fillMaxSize(), ContentScale.Fit)
                Box(Modifier.size(72.dp).clip(Round.full).background(Color(0x99000000)).pointerInput(Unit) { detectTapGestures { FilmActivity.open(ctx, place, e) } }.semantics { role = Role.Button }, contentAlignment = Alignment.Center) { Icon(Ic.play, "Play", Modifier.size(34.dp), tint = Color.White) }
            } else Close(place, e, here = pages.settledPage == i, onTap = { bars = !bars }, onClose = { c -> if (pages.currentPage == i) { close = c; if (c) bars = false } })
        }
        AnimatedVisibility(bars, enter = fadeIn(), exit = fadeOut()) {
            Box(Modifier.background(Color(0x73000000))) { Bar(all[pages.currentPage], Color.White, onClose) { e -> runCatching { sendFiles(ctx, place, listOf(e)) }.onFailure { shell.say(said(it)); onClose() } } }
        }
    }
}

@Composable
private fun Bar(e: Entry, ink: Color, onClose: () -> Unit, onSend: ((Entry) -> Unit)?) = Row(Modifier.fillMaxWidth().then(if (onSend != null) Modifier.safeDrawingPadding() else Modifier).padding(4.dp), verticalAlignment = Alignment.CenterVertically) {
    IconBtn(Ic.x, "Close", onClose, tint = ink)
    Text(e.name, Modifier.weight(1f).padding(horizontal = 8.dp), color = ink, maxLines = 1, overflow = TextOverflow.Ellipsis)
    if (onSend != null) IconBtn(Ic.send, "Send", { onSend(e) }, tint = ink)
}

/** A picture one can go close to: with two fingers, or by tapping twice. It never leaves the screen, and it is sharp where someone goes close. */
@Composable
private fun Close(place: String, e: Entry, here: Boolean, onTap: () -> Unit, onClose: (Boolean) -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var room by remember { mutableStateOf(Size.Zero) }
    var shape by remember { mutableFloatStateOf(0f) }
    var bad by remember { mutableStateOf(false) }
    val zoom = remember { Animatable(1f) }
    val at = remember { Animatable<Offset, AnimationVector2D>(Offset.Zero, Offset.VectorConverter) }
    // how far the picture may be moved before its edge comes in
    fun held(o: Offset, z: Float): Offset {
        if (room.isEmpty()) return Offset.Zero
        val r = room.width / room.height
        val pic = if (shape <= 0) room else if (shape > r) Size(room.width, room.width / shape) else Size(room.height * shape, room.height)
        val x = max(0f, (pic.width * z - room.width) / 2)
        val y = max(0f, (pic.height * z - room.height) / 2)
        return Offset(o.x.coerceIn(-x, x), o.y.coerceIn(-y, y))
    }
    suspend fun go(z: Float, o: Offset) { at.updateBounds(null, null); zoom.snapTo(z); at.snapTo(held(o, z)) }
    LaunchedEffect(here) { if (!here && zoom.value > 1f) { zoom.snapTo(1f); at.snapTo(Offset.Zero) } }
    LaunchedEffect(here, zoom.value > 1.01f) { if (here) onClose(zoom.value > 1.01f) }
    BackHandler(here && zoom.value > 1.01f) { scope.launch { zoom.animateTo(1f) }; scope.launch { at.animateTo(Offset.Zero) } }
    Box(
        Modifier.fillMaxSize().clipToBounds().onSizeChanged { room = it.toSize() }
            .pointerInput(Unit) {
                detectTapGestures(onTap = { onTap() }, onDoubleTap = { p ->
                    scope.launch {
                        val far = zoom.value > 1.01f
                        val fill = if (shape > 0) max(shape / (room.width / room.height), (room.width / room.height) / shape) else 1f
                        val z = if (far) 1f else fill.coerceIn(2.5f, 6f)
                        val c = Offset(room.width / 2, room.height / 2)
                        val o = if (far) Offset.Zero else held((c - p) * (z - 1), z)
                        launch { at.animateTo(o) }
                        zoom.animateTo(z)
                    }
                })
            }
            .pointerInput(Unit) {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    val speed = VelocityTracker()
                    var moved = false
                    do {
                        val ev = awaitPointerEvent()
                        val n = ev.changes.count { it.pressed }
                        if (n > 1 || zoom.value > 1.01f) {
                            val z = (zoom.value * ev.calculateZoom()).coerceIn(1f, 12f)
                            val c = ev.calculateCentroid() - Offset(size.width / 2f, size.height / 2f)
                            val pan = ev.calculatePan()
                            if (n > 0 && (z != zoom.value || pan != Offset.Zero) && c.x.isFinite()) {
                                val o = c + pan - (c - at.value) * (z / zoom.value) // the point under the fingers stays there
                                scope.launch(start = kotlinx.coroutines.CoroutineStart.UNDISPATCHED) { go(z, o) }
                                moved = true
                            }
                            if (n == 1) ev.changes.first { it.pressed }.let { speed.addPosition(it.uptimeMillis, it.position) } else speed.resetTracking()
                            if (moved) ev.changes.forEach { it.consume() }
                        }
                    } while (ev.changes.any { it.pressed })
                    if (moved && zoom.value > 1.01f) {
                        val v = speed.calculateVelocity()
                        val end = splineBasedDecay<Offset>(this@pointerInput).calculateTargetValue(Offset.VectorConverter, at.value, Offset(v.x, v.y))
                        scope.launch { at.animateTo(held(end, zoom.value), initialVelocity = Offset(v.x, v.y)) }
                    }
                }
            },
        contentAlignment = Alignment.Center,
    ) {
        val m = Modifier.fillMaxSize().graphicsLayer { scaleX = zoom.value; scaleY = zoom.value; translationX = at.value.x; translationY = at.value.y }
        if (bad) Text("This picture can’t be shown. The file may be damaged.", Modifier.padding(32.dp), color = Color.White, textAlign = TextAlign.Center)
        else Shown(place, e, m, ContentScale.Fit, onNo = { bad = true }) { shape = it }
        // the file itself, over the one the size of the screen
        var sharp by remember { mutableStateOf(false) }
        if (here && zoom.value > 1.4f) sharp = true
        if (sharp && !bad && e.ext !in Kinds.moving && shape > 0) {
            var whole by remember { mutableStateOf(e.ext !in Kinds.plain) }
            // no more points than a phone can draw at once
            val side = sqrt(20_000_000f * max(shape, 1 / shape)).toInt().coerceIn(2048, 8192)
            AsyncImage(ImageRequest.Builder(ctx).data(FileImageFetcher.Image(e.path, e.mtime, place, whole)).size(side).build(), null, m, contentScale = ContentScale.Fit, onError = { if (!whole && ctx.graph.places.fs(place) is ServerFs) whole = true })
        }
    }
}

