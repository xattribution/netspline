package com.netspline.app.media

import android.content.Context
import android.net.Uri
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.Tracks
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import com.netspline.app.core.Entry
import com.netspline.app.data.PhoneFs
import com.netspline.app.data.ServerFs
import com.netspline.app.graph
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import java.util.Locale

/** What a film or a sound has in it, as the device that has it says (internal/media). */
@Serializable
data class Reel(val secs: Double = 0.0, val tracks: List<Track> = emptyList(), val pieces: List<Double> = emptyList()) {
    @Serializable
    data class Track(val id: Int, val kind: String, val codec: String = "", val name: String = "", val `as`: String = "", val default: Boolean = false)

    fun of(kind: String) = tracks.filter { it.kind == kind }.let { all -> all.firstOrNull { it.default } ?: all.firstOrNull() }
}

/**
 * Plays a film or a sound from wherever it is. The phone's player opens nearly every kind of
 * file itself and gets only the parts it asks for. Where the phone has no decoder for the
 * sound, the device that has the file sends it as FLAC beside the untouched picture.
 *
 * [no]: it can't be played here, in a sentence. [told]: something about it that people should know.
 */
@UnstableApi
class FilmPlayer(private val ctx: Context, private val place: String, private val e: Entry, private val no: (String) -> Unit, private val told: (String) -> Unit = {}) {
    private val scope = CoroutineScope(Dispatchers.Main.immediate)
    private val fs = ctx.graph.places.fs(place)
    private val data = ChannelDataSource.Factory(ctx.graph.places)
    private val film = Kinds.film(e)
    private var apart = false
    private var over = false

    val player: ExoPlayer = ExoPlayer.Builder(ctx, DefaultRenderersFactory(ctx).setEnableDecoderFallback(true))
        .setMediaSourceFactory(DefaultMediaSourceFactory(data))
        .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(if (film) C.AUDIO_CONTENT_TYPE_MOVIE else C.AUDIO_CONTENT_TYPE_MUSIC).build(), true)
        .setHandleAudioBecomingNoisy(true)
        .setSeekBackIncrementMs(10_000).setSeekForwardIncrementMs(10_000)
        .build()

    init {
        player.addListener(object : Player.Listener {
            override fun onTracksChanged(tracks: Tracks) { if (!tracks.isEmpty) look(tracks) }
            override fun onPlayerError(error: PlaybackException) {
                android.util.Log.w("Film", "${error.errorCodeName}: ${error.cause}")
                if (generateSequence<Throwable>(error) { it.cause }.any { it is com.netspline.app.core.UnreachableException || it is com.netspline.app.core.ApiException && it.status >= 500 }) return stop("The connection broke off, or the device is off.")
                takeApart(null)
            }
        })
    }

    fun start(play: Boolean) {
        if (e.size == 0L) return stop("This file is empty.")
        scope.launch {
            val item = MediaItem.Builder().setUri(ChannelDataSource.uriFor(e.path, place)).setSubtitleConfigurations(if (film) beside() else emptyList())
            if (over) return@launch
            player.setMediaItem(item.build(), Stopped.at(ctx, place, e))
            player.prepare()
            player.playWhenReady = play
        }
    }

    /** Subtitles in files that lie next to the film and have its name. */
    private suspend fun beside(): List<MediaItem.SubtitleConfiguration> {
        val base = e.name.substringBeforeLast('.') + "."
        val all = try { fs.ls(e.path.substringBeforeLast('/', "")).entries } catch (x: CancellationException) { throw x } catch (x: Exception) { return emptyList() }
        return all.filter { !it.dir && it.ext in SUBTITLES && it.name.startsWith(base) && it.size < 5 shl 20 }.take(8).map {
            val mark = it.name.removePrefix(base).substringBeforeLast('.', "")
            val lang = mark.takeIf { m -> m.length in 2..3 }
            MediaItem.SubtitleConfiguration.Builder(ChannelDataSource.uriFor(it.path, place)).setMimeType(SUBTITLES[it.ext]).setLanguage(lang)
                .setLabel(lang?.let { l -> Locale.forLanguageTag(l).getDisplayLanguage(Locale.ENGLISH) } ?: mark.ifEmpty { "Subtitles" }).build()
        }
    }

    /** What the phone has no decoder for shows only here: the player goes on without it. */
    private fun look(t: Tracks) {
        if (apart) return
        val video = t.groups.filter { it.type == C.TRACK_TYPE_VIDEO }
        val audio = t.groups.filter { it.type == C.TRACK_TYPE_AUDIO }
        if (film && video.isNotEmpty() && video.none { it.isSupported }) return stop("This video is in ${word(video[0].getTrackFormat(0).sampleMimeType)}, which this phone can’t show.")
        if (film && video.isEmpty() && !asked) { asked = true; return ask() } // a picture the player doesn't even know, or none
        if (audio.isNotEmpty() && audio.none { it.isSupported }) takeApart(word(audio[0].getTrackFormat(0).sampleMimeType))
    }

    private var asked = false

    /** Only the sound would play: the device knows whether a picture is missing. */
    private fun ask() {
        val from = fs as? ServerFs ?: return
        scope.launch {
            val r = runCatching { withContext(Dispatchers.IO) { from.conn.use { it.media(e.path, "what=info") }.use { if (it.ok) JSON.decodeFromString<Reel>(it.body.readUtf8()) else null } } }.getOrNull()
            r?.of("video")?.let { v -> if (!apart) stop("This video is in ${v.name}, which this phone can’t show.") }
        }
    }

    /** Has the device send it in pieces. [silent]: the picture plays already, and only its sound is missing. */
    private fun takeApart(silent: String?) {
        if (over) return
        fun give() {
            if (silent != null && film) told("The sound is in $silent, which can’t be played here.")
            else stop(if (silent != null) "This sound is in $silent, which this phone can’t play." else if (film) "This kind of video can’t be played here." else "This kind of sound can’t be played here.")
        }
        val from = fs as? ServerFs
        if (apart || from == null || e.ext !in Kinds.reels) return give()
        apart = true
        scope.launch {
            val r = try {
                withContext(Dispatchers.IO) { from.conn.use { it.media(e.path, "what=info") }.use { if (it.ok) JSON.decodeFromString<Reel>(it.body.readUtf8()) else if ("\"cut\"" in it.body.readUtf8()) return@withContext null else Reel() } }
            } catch (x: CancellationException) { throw x } catch (x: Exception) { Reel() }
            if (over) return@launch
            if (r == null) return@launch stop("This file is incomplete. The end is missing, and with it the part that says how to play it.")
            val v = if (film) r.of("video") else null
            val a = r.tracks.filter { it.kind == "audio" }.let { all -> all.firstOrNull { it.default && it.`as` == "flac" } ?: all.firstOrNull { it.`as` == "flac" } }
            if (film && v?.codec.isNullOrEmpty() || a == null && silent != null || a == null && v == null) return@launch give()
            val at = player.currentPosition
            val going = player.playWhenReady
            player.setMediaItem(MediaItem.Builder().setUri(ChannelDataSource.listFor(e.path, place, v?.id, a?.id, a != null)).setMimeType(MimeTypes.APPLICATION_M3U8).build(), at)
            player.prepare()
            player.playWhenReady = going
        }
    }

    private fun stop(why: String) {
        if (over) return
        over = true
        player.stop()
        no(why)
    }

    fun release() {
        Stopped.keep(ctx, place, e, player.currentPosition, player.duration)
        over = true
        scope.cancel()
        player.release()
    }

    companion object {
        private val JSON = Json { ignoreUnknownKeys = true }
        private val SUBTITLES = mapOf("srt" to MimeTypes.APPLICATION_SUBRIP, "vtt" to MimeTypes.TEXT_VTT, "ass" to MimeTypes.TEXT_SSA, "ssa" to MimeTypes.TEXT_SSA)

        fun word(mime: String?): String = when (mime) {
            MimeTypes.VIDEO_H265 -> "HEVC"; MimeTypes.VIDEO_H264 -> "H.264"; MimeTypes.VIDEO_AV1 -> "AV1"; MimeTypes.VIDEO_VP9 -> "VP9"; MimeTypes.VIDEO_MPEG2 -> "MPEG-2"; MimeTypes.VIDEO_MP4V -> "MPEG-4 Visual"
            MimeTypes.VIDEO_MJPEG -> "Motion JPEG"; MimeTypes.VIDEO_VC1 -> "VC-1"; MimeTypes.VIDEO_H263 -> "H.263"; MimeTypes.VIDEO_DOLBY_VISION -> "Dolby Vision"
            MimeTypes.AUDIO_AC3 -> "AC-3"; MimeTypes.AUDIO_E_AC3, MimeTypes.AUDIO_E_AC3_JOC -> "E-AC-3"; MimeTypes.AUDIO_DTS, MimeTypes.AUDIO_DTS_HD, MimeTypes.AUDIO_DTS_EXPRESS -> "DTS"; MimeTypes.AUDIO_TRUEHD -> "TrueHD"; MimeTypes.AUDIO_ALAC -> "Apple Lossless"
            else -> mime?.substringAfter('/')?.uppercase() ?: "a kind"
        }
    }
}

/** Where someone stopped in long films, for the next time. */
object Stopped {
    private fun prefs(ctx: Context) = ctx.getSharedPreferences("stopped", Context.MODE_PRIVATE)
    private fun key(place: String, e: Entry) = "$place/${e.path}/${e.size}"

    fun at(ctx: Context, place: String, e: Entry): Long = prefs(ctx).getString(key(place, e), null)?.substringBefore(' ')?.toLongOrNull() ?: 0

    /** Not for short ones, and not at the beginning or the end. */
    fun keep(ctx: Context, place: String, e: Entry, at: Long, all: Long) {
        if (all < 120_000 || at < 1000) return
        val p = prefs(ctx)
        p.edit().apply {
            if (at in 20_000..(all - maxOf(20_000, all * 3 / 100))) putString(key(place, e), "$at ${System.currentTimeMillis()}") else remove(key(place, e))
            if (p.all.size > 200) p.all.entries.sortedBy { (it.value as? String)?.substringAfter(' ')?.toLongOrNull() ?: 0 }.take(60).forEach { remove(it.key) }
        }.apply()
    }
}
