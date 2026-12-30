package com.netspline.app

import com.netspline.app.core.Entry
import com.netspline.app.data.PhoneFs
import com.netspline.app.data.Place
import com.netspline.app.data.ServerFs
import com.netspline.app.data.entryOf
import com.netspline.app.media.ChannelDataSource
import com.netspline.app.media.Kinds
import com.netspline.app.media.Stopped
import com.netspline.app.media.Words
import androidx.test.core.app.ApplicationProvider
import okio.ByteString.Companion.toByteString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import java.io.File

/** What is shown how, and the pieces the viewers are made of. */
@RunWith(RobolectricTestRunner::class)
class ViewingTest {
    private val app = ApplicationProvider.getApplicationContext<TestApp>()
    private val phone = PhoneFs(Place.PHONE, File("/")) { true }
    private val device = app.graph.places.fs(Place.HOME) as ServerFs
    private fun e(name: String, size: Long = 9) = entryOf(name, name, false, size, 0)

    @Test
    fun everyKindHasItsWay() {
        for ((name, want) in mapOf(
            "a.jpg" to "image", "a.heic" to "image", "a.cr2" to "image", "a.jxl" to "image", "a.psd" to "image", "a.svg" to "page", "a.mkv" to "video", "a.mts" to "video", "a.wmv" to "video",
            "a.flac" to "audio", "a.ac3" to "audio", "a.pdf" to "pdf", "a.docx" to "page", "a.7z" to "page", "a.tar.gz" to "page", "a.gz" to "", "a.stl" to "still", "a.pages" to "still",
            "a.log" to "text", "README" to "text", "a.exe" to "", "a.doc" to "", "a.step" to "",
        )) assertEquals(name, want, Kinds.show(e(name), device))
        // the phone itself makes no pages of documents, and reads only some pictures
        for ((name, want) in mapOf("a.jpg" to "image", "a.cr2" to "", "a.docx" to "", "a.mkv" to "video", "a.txt" to "text")) assertEquals(name, want, Kinds.show(e(name), phone))
        assertEquals("television or TypeScript is for the device to say", "text", Kinds.show(Entry("a.ts", "a.ts", kind = "code", ext = "ts", size = 9), device))
        assertTrue(Kinds.small(e("a.docx"), device) && Kinds.small(e("a.heic"), device) && !Kinds.small(e("a.docx"), phone) && !Kinds.small(e("a.txt"), device))
        for (bad in listOf("a.apk", "a.exe", "a.sh", "a.jar", "a.bat")) assertTrue(bad, Kinds.program(e(bad)))
    }

    private fun lines(vararg parts: ByteArray): List<String> { val w = Words(); return parts.flatMapIndexed { i, p -> w.read(p, i == parts.size - 1) } }

    @Test
    fun textInAnyLetters() {
        assertEquals(listOf("Käse", "", "Brot"), lines("Käse\r\n\r\nBrot\n".toByteArray()))
        assertEquals(listOf("Käse"), lines("Käse".toByteArray(Charsets.ISO_8859_1)))
        for (cs in listOf(Charsets.UTF_16LE to byteArrayOf(-1, -2), Charsets.UTF_16BE to byteArrayOf(-2, -1), Charsets.UTF_8 to byteArrayOf(0xEF.toByte(), 0xBB.toByte(), 0xBF.toByte()))) assertEquals(listOf("Käse", "Brot"), lines(cs.second + "Käse\nBrot".toByteArray(cs.first)))
        // cut anywhere, also in the middle of a letter or a line's end
        val all = ("Grün ist 緑 " + "x".repeat(2000) + "\r\n").repeat(3).toByteArray()
        val whole = lines(all)
        for (n in listOf(1, 3, 4, 10, 11, 12, 2016, 2017, 2018)) assertEquals("cut at $n", whole, Words().let { w -> w.read(all.copyOfRange(0, 2025), false) + w.read(all.copyOfRange(2025, 2025 + n), false) + w.read(all.copyOfRange(2025 + n, all.size), true) })
        assertEquals("a line without an end is cut", 5, lines(ByteArray(18_000) { 'a'.code.toByte() }).size)
        fun likely(b: ByteArray, cut: Boolean = false) = Words.likely(b.toByteString(), cut)
        assertTrue(likely("Käse".toByteArray()) && likely("Käse".toByteArray(Charsets.ISO_8859_1) + "abcdefghij".toByteArray()) && likely(byteArrayOf(-1, -2, 65, 0)))
        assertFalse(likely(byteArrayOf(80, 75, 3, 4, 0, 0)) || likely(ByteArray(0)))
    }

    @Test
    fun aLongFilmGoesOnWhereSomeoneStopped() {
        val f = e("film.mkv", 5000)
        Stopped.keep(app, "home", f, 61_000, 7_200_000)
        assertEquals(61_000, Stopped.at(app, "home", f))
        assertEquals("another device's", 0, Stopped.at(app, "dev-1", f))
        assertEquals("another film under that name", 0, Stopped.at(app, "home", f.copy(size = 1)))
        Stopped.keep(app, "home", f, 0, 7_200_000) // opened and closed again
        assertEquals(61_000, Stopped.at(app, "home", f))
        Stopped.keep(app, "home", f, 7_190_000, 7_200_000)
        assertEquals("the end", 0, Stopped.at(app, "home", f))
        Stopped.keep(app, "home", f, 30_000, 60_000)
        assertEquals("a short one", 0, Stopped.at(app, "home", f))
    }

    @Test
    fun addressesOfPieces() {
        val u = ChannelDataSource.listFor("A & B/film?.mkv", "dev-1", 1, 2, true)
        assertEquals("A & B/film?.mkv", u.getQueryParameter("path"))
        assertEquals(listOf("dev-1"), u.pathSegments)
        // as the player resolves what stands in the list
        val piece = android.net.Uri.parse(androidx.media3.common.util.UriUtil.resolve(u.toString(), "?a=2&flac=1&n=3&path=A+%26+B%2Ffilm%3F.mkv&v=1&what=piece"))
        assertEquals("media", piece.authority)
        assertEquals(listOf("dev-1"), piece.pathSegments)
        assertEquals("3", piece.getQueryParameter("n"))
        assertEquals("A & B/film?.mkv", piece.getQueryParameter("path"))
    }
}
