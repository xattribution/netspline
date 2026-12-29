package com.netspline.app.ui

import android.app.PictureInPictureParams
import android.content.Context
import android.content.Intent
import android.content.res.Configuration
import android.os.Build
import android.os.Bundle
import android.util.Rational
import android.view.View
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.media3.common.Player
import androidx.media3.common.VideoSize
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.PlayerView
import com.netspline.app.core.Entry
import com.netspline.app.media.FilmPlayer
import com.netspline.app.ui.files.openWith
import com.netspline.app.ui.net.Ic
import com.netspline.app.ui.net.IconBtn
import com.netspline.app.ui.net.NetTheme
import com.netspline.app.ui.net.Round
import com.netspline.app.ui.net.Type
import com.netspline.app.ui.net.said

/** A film on the whole screen. It goes on in a small window when one leaves the app while it plays. */
@androidx.annotation.OptIn(UnstableApi::class)
class FilmActivity : ComponentActivity() {
    private var film: FilmPlayer? = null
    private var bars by mutableStateOf(true)
    private var small by mutableStateOf(false)
    private var words by mutableStateOf<String?>(null)
    private var title by mutableStateOf("")

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge(SystemBarStyle.dark(0), SystemBarStyle.dark(0))
        super.onCreate(savedInstanceState)
        begin()
        setContent {
            NetTheme {
                Box(Modifier.fillMaxSize().background(Color.Black), contentAlignment = Alignment.Center) {
                    AndroidView(
                        factory = { c ->
                            PlayerView(c).apply {
                                setShowSubtitleButton(true)
                                setShowBuffering(PlayerView.SHOW_BUFFERING_WHEN_PLAYING)
                                setShowPreviousButton(false); setShowNextButton(false)
                                controllerAutoShow = true
                                setControllerVisibilityListener(PlayerView.ControllerVisibilityListener { v -> bars = v == View.VISIBLE; system(bars) })
                            }
                        },
                        update = { it.player = film?.player; it.useController = !small },
                        modifier = Modifier.fillMaxSize(),
                    )
                    if (!small) {
                        if (bars) Row(Modifier.align(Alignment.TopStart).fillMaxWidth().safeDrawingPadding().padding(4.dp), verticalAlignment = Alignment.CenterVertically) {
                            IconBtn(Ic.back, "Back", { finish() }, tint = Color.White)
                            Text(title, Modifier.weight(1f).padding(horizontal = 8.dp), color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        words?.let { Text(it, Modifier.align(Alignment.TopCenter).safeDrawingPadding().padding(top = 60.dp, start = 24.dp, end = 24.dp).clip(Round.notice).background(Color(0xB3000000)).padding(horizontal = 16.dp, vertical = 10.dp), color = Color.White, style = Type.s) }
                    }
                }
            }
        }
    }

    private fun begin() {
        film?.release()
        val place = intent.getStringExtra("place") ?: return finish()
        val e = Entry(path = intent.getStringExtra("path") ?: return finish(), name = intent.getStringExtra("name").orEmpty(), size = intent.getLongExtra("size", 0), mtime = intent.getLongExtra("mtime", 0), kind = intent.getStringExtra("kind").orEmpty(), ext = intent.getStringExtra("ext").orEmpty())
        title = e.name
        words = null
        film = FilmPlayer(applicationContext, place, e, no = { why ->
            // another app may have what this phone's own player lacks
            val sentence = runCatching { openWith(this, place, e, direct = true) }.exceptionOrNull()?.let { "$why ${said(it)}" }
            if (sentence == null) finish() else words = sentence
        }, told = { t -> words = t; window.decorView.postDelayed({ if (words == t) words = null }, 6000) }).also { f ->
            f.player.addListener(object : Player.Listener {
                override fun onIsPlayingChanged(isPlaying: Boolean) {
                    if (isPlaying) window.addFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) else window.clearFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                    floating(isPlaying, f.player.videoSize)
                }
                override fun onVideoSizeChanged(s: VideoSize) = floating(f.player.isPlaying, s)
            })
            f.start(play = true)
        }
    }

    private fun system(on: Boolean) = WindowCompat.getInsetsController(window, window.decorView).run {
        systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        if (on) show(WindowInsetsCompat.Type.systemBars()) else hide(WindowInsetsCompat.Type.systemBars())
    }

    private fun floating(playing: Boolean, s: VideoSize): Unit = runCatching {
        val p = PictureInPictureParams.Builder()
        if (s.width > 0 && s.height > 0) p.setAspectRatio(Rational(s.width, s.height).let { r -> if (r.toFloat() > 2.35f) Rational(235, 100) else if (r.toFloat() < .43f) Rational(43, 100) else r })
        if (Build.VERSION.SDK_INT >= 31) p.setAutoEnterEnabled(playing)
        setPictureInPictureParams(p.build())
    }.let {}

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        if (Build.VERSION.SDK_INT < 31 && film?.player?.isPlaying == true) runCatching { enterPictureInPictureMode(PictureInPictureParams.Builder().build()) }
    }

    override fun onPictureInPictureModeChanged(on: Boolean, c: Configuration) {
        super.onPictureInPictureModeChanged(on, c)
        small = on
        if (!on && lifecycle.currentState == androidx.lifecycle.Lifecycle.State.CREATED) finish() // the small window was closed
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        begin()
    }

    override fun onStop() {
        super.onStop()
        film?.player?.pause()
    }

    override fun onDestroy() {
        film?.release()
        film = null
        super.onDestroy()
    }

    companion object {
        fun open(ctx: Context, place: String, e: Entry) = ctx.startActivity(
            Intent(ctx, FilmActivity::class.java).putExtra("place", place).putExtra("path", e.path).putExtra("name", e.name).putExtra("size", e.size).putExtra("mtime", e.mtime).putExtra("kind", e.kind).putExtra("ext", e.ext),
        )
    }
}
