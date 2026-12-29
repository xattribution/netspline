package com.netspline.app.media

import android.net.Uri
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.BaseDataSource
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DataSpec
import coil3.ImageLoader
import coil3.decode.DataSource as CoilSource
import coil3.decode.ImageSource
import coil3.fetch.FetchResult
import coil3.fetch.Fetcher
import coil3.fetch.SourceFetchResult
import coil3.key.Keyer
import coil3.request.Options
import com.netspline.app.data.ServerFs
import com.netspline.app.data.Opened
import com.netspline.app.data.Place
import com.netspline.app.data.PlaceFs
import com.netspline.app.data.Places
import com.netspline.app.data.PhoneFs
import android.media.ThumbnailUtils
import android.util.Size
import coil3.asImage
import coil3.fetch.ImageFetchResult
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okio.Path.Companion.toOkioPath
import kotlinx.coroutines.runBlocking
import okio.Buffer
import okio.FileSystem
import java.io.IOException

/**
 * Pictures of files: made by the device that has them and sent through the encrypted channel,
 * or made on the phone from the file itself where that is a folder of the phone or an SMB
 * share. Those that came over a network stay on the phone, so a list has them at once.
 */
class ThumbFetcher(private val places: Places, private val t: Thumb, private val loader: ImageLoader) : Fetcher {
    /** [screen]: about as large as a screen, else small. mtime makes a changed file a new cache entry. */
    data class Thumb(val path: String, val mtime: Long, val place: String = Place.HOME, val screen: Boolean = false) {
        val key get() = "thumb:$place:$mtime:$path" + if (screen) ":screen" else ""
    }

    override suspend fun fetch(): FetchResult? {
        val fs = places.fs(t.place)
        if (fs is PhoneFs) {
            val f = fs.file(t.path)
            if (videoExt(t.path)) {
                // a frame from the video, the way the gallery shows it
                val side = if (t.screen) 1600 else 320
                val bmp = withContext(Dispatchers.IO) { ThumbnailUtils.createVideoThumbnail(f, Size(side, side), null) }
                return ImageFetchResult(bmp.asImage(), true, CoilSource.DISK)
            }
            return SourceFetchResult(ImageSource(f.toOkioPath(), FileSystem.SYSTEM), null, CoilSource.DISK)
        }
        if (fs is ServerFs) {
            val disk = loader.diskCache
            disk?.openSnapshot(t.key)?.let { return SourceFetchResult(ImageSource(it.data, disk.fileSystem, t.key, it), "image/jpeg", CoilSource.DISK) }
            val bytes = fs.conn.use { it.thumb(t.path, if (t.screen) "screen" else null) } ?: throw NoPicture()
            disk?.openEditor(t.key)?.let { e ->
                try { disk.fileSystem.write(e.data) { write(bytes) }; e.commit() } catch (x: IOException) { e.abort() }
            }
            return SourceFetchResult(ImageSource(Buffer().write(bytes), FileSystem.SYSTEM), "image/jpeg", CoilSource.NETWORK)
        }
        return SourceFetchResult(ImageSource(readCapped(fs, t.path), FileSystem.SYSTEM), null, CoilSource.NETWORK)
    }

    class Factory(private val places: Places) : Fetcher.Factory<Thumb> {
        override fun create(data: Thumb, options: Options, imageLoader: ImageLoader) = ThumbFetcher(places, data, imageLoader)
    }

    class ThumbKeyer : Keyer<Thumb> {
        override fun key(data: Thumb, options: Options) = data.key
    }
}

/** The device made none, which is another thing than that it didn't answer. */
class NoPicture : IOException("no preview")

/** Full-size images, streamed from wherever they are. [whole]: as the device can make it, of a kind the phone can't read. */
class FileImageFetcher(private val places: Places, private val img: Image) : Fetcher {
    data class Image(val path: String, val mtime: Long, val place: String = Place.HOME, val whole: Boolean = false)

    override suspend fun fetch(): FetchResult {
        val fs = places.fs(img.place)
        if (fs is PhoneFs) return SourceFetchResult(ImageSource(fs.file(img.path).toOkioPath(), FileSystem.SYSTEM), null, CoilSource.DISK)
        if (img.whole) return SourceFetchResult(ImageSource(Buffer().write((fs as? ServerFs)?.conn?.use { it.thumb(img.path, "whole") } ?: throw NoPicture()), FileSystem.SYSTEM), "image/jpeg", CoilSource.NETWORK)
        return SourceFetchResult(ImageSource(readCapped(fs, img.path), FileSystem.SYSTEM), null, CoilSource.NETWORK)
    }

    class Factory(private val places: Places) : Fetcher.Factory<Image> {
        override fun create(data: Image, options: Options, imageLoader: ImageLoader) = FileImageFetcher(places, data)
    }

    class ImageKeyer : Keyer<Image> {
        override fun key(data: Image, options: Options) = "file:${data.place}:${data.mtime}:${data.path}:${data.whole}"
    }
}

private fun videoExt(path: String) = path.substringAfterLast('.', "").lowercase() in setOf("mp4", "mov", "mkv", "webm", "m4v", "3gp", "avi")

/** A picture's bytes, up to 60 MB (bigger isn't worth decoding on a phone). */
private suspend fun readCapped(fs: PlaceFs, path: String): Buffer {
    val buf = Buffer()
    fs.open(path).use { o ->
        while (buf.size < 60L shl 20) {
            if (o.source.read(buf, 256 * 1024) < 0) return buf
        }
    }
    throw IOException("too big to preview")
}

/**
 * Video and audio for Media3, streamed through the channel with range requests,
 * so playback starts at once and seeking works without downloading everything.
 */
@UnstableApi
class ChannelDataSource(private val places: Places) : BaseDataSource(true) {
    private var opened: Opened? = null
    private var uri: Uri? = null
    private var left = C.LENGTH_UNSET.toLong()

    override fun open(dataSpec: DataSpec): Long {
        transferInitializing(dataSpec)
        uri = dataSpec.uri
        val path = dataSpec.uri.getQueryParameter("path") ?: throw IOException("no path")
        if (dataSpec.uri.authority == MEDIA) return openMedia(dataSpec, path)
        val place = dataSpec.uri.getQueryParameter("place") ?: Place.HOME
        val o = runBlocking { places.fs(place).open(path, from = dataSpec.position) }
        opened = o
        val rest = if (o.size >= 0) o.size - dataSpec.position else C.LENGTH_UNSET.toLong()
        left = if (dataSpec.length != C.LENGTH_UNSET.toLong()) dataSpec.length else rest
        transferStarted(dataSpec)
        return left
    }

    /** A list or a piece of what the device takes apart for the player. */
    private fun openMedia(dataSpec: DataSpec, path: String): Long {
        val fs = places.fs(dataSpec.uri.pathSegments.first()) as? ServerFs ?: throw IOException("not a device")
        val q = dataSpec.uri.queryParameterNames.filter { it != "path" }.joinToString("&") { "$it=${Uri.encode(dataSpec.uri.getQueryParameter(it))}" }
        val r = runBlocking { fs.conn.use { it.media(path, q) } }
        if (r.status == 204 || !r.ok) { r.close(); throw IOException("no such piece (${r.status})") }
        opened = Opened(r.header("Content-Length")?.toLongOrNull() ?: -1, r.body, r::close)
        if (dataSpec.position > 0) r.body.skip(dataSpec.position)
        left = if (dataSpec.length != C.LENGTH_UNSET.toLong()) dataSpec.length else C.LENGTH_UNSET.toLong()
        transferStarted(dataSpec)
        return left
    }

    override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
        if (length == 0) return 0
        if (left == 0L) return C.RESULT_END_OF_INPUT
        val want = if (left > 0) minOf(left, length.toLong()).toInt() else length
        val n = opened?.source?.read(buffer, offset, want) ?: return C.RESULT_END_OF_INPUT
        if (n < 0) return C.RESULT_END_OF_INPUT
        if (left > 0) left -= n
        bytesTransferred(n)
        return n
    }

    override fun getUri(): Uri? = uri

    override fun close() {
        if (opened != null) {
            opened?.close()
            opened = null
            transferEnded()
        }
        uri = null
    }

    class Factory(private val places: Places) : DataSource.Factory {
        override fun createDataSource(): DataSource = ChannelDataSource(places)
    }

    companion object {
        private const val MEDIA = "media"

        /** The film as a list of pieces (HLS); addresses in the list are relative to this one. */
        fun listFor(path: String, place: String, video: Int?, sound: Int?, flac: Boolean): Uri =
            Uri.Builder().scheme("netspline").authority(MEDIA).appendPath(place).appendQueryParameter("what", "list").appendQueryParameter("path", path)
                .apply { video?.let { appendQueryParameter("v", "$it") }; sound?.let { appendQueryParameter("a", "$it") }; if (flac) appendQueryParameter("flac", "1") }.build()

        fun uriFor(path: String, place: String = Place.HOME): Uri =
            Uri.Builder().scheme("netspline").authority("file").appendQueryParameter("path", path).appendQueryParameter("place", place).build()
    }
}
