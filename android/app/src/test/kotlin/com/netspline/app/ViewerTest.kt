package com.netspline.app

import android.content.Intent
import android.net.Uri
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import com.netspline.app.media.Kinds
import com.netspline.app.ui.FilmActivity
import com.netspline.app.ui.MainActivity
import org.junit.After
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.BeforeClass
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.GraphicsMode
import java.io.File

/** Files opened as a person does it, from a real server. Films need a real decoder: SeeTest. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ViewerTest {
    companion object {
        lateinit var server: TestServer

        @BeforeClass @JvmStatic
        fun up() {
            server = TestServer()
            val from = File(System.getProperty("netspline.repo"), "internal")
            fun put(what: String, name: String, to: String = name) = File(from, "$what/testdata/$name").copyTo(File(server.lib, "DOCS/See/$to"))
            put("picture", "phone-turned.heic"); put("picture", "wide-color.jpg"); put("media", "film.mkv"); put("paper", "plan.docx")
            File(server.lib, "DOCS/See/README").writeBytes("K\u00e4se\nBrot\n".toByteArray(Charsets.ISO_8859_1))
            File(server.lib, "DOCS/See/broken.jpg").writeBytes(ByteArray(3000) { (it * 7).toByte() })
            File(server.lib, "DOCS/See/drawing.dwg").writeBytes(byteArrayOf(0, 1, 2, 3))
            File(server.lib, "DOCS/See/setup.apk").writeBytes(byteArrayOf(80, 75, 3, 4))
            TestApp.connect = "https://127.0.0.1:1"
        }

        @AfterClass @JvmStatic
        fun down() { TestApp.connect = ""; server.close() }
    }

    @get:Rule
    val compose = createEmptyComposeRule()
    private val s by lazy { Screens(compose, "viewer") }

    @Before
    fun pair() {
        s.launch(Intent(Intent.ACTION_VIEW, Uri.parse(server.pairingLink()), s.app, MainActivity::class.java))
        s.waitFor("Connect to this server?")
        s.press("Connect")
        s.waitFor("DOCS")
        s.press("DOCS")
        s.waitFor("See")
        s.press("See")
        s.waitFor("film.mkv")
    }

    @After
    fun close() = s.close()

    private fun started(): Intent? = shadowOf(s.app).nextStartedActivity

    @Test
    fun picturesOnTheWholeScreen() {
        s.press("phone-turned.heic") // one Android's own decoder isn't needed for: the device sends a JPEG
        s.press(hasContentDescription("phone-turned.heic"))
        compose.waitUntil(20_000) { s.settle(); compose.onAllNodesWithContentDescription("Close").fetchSemanticsNodes().size > 1 }
        s.shot("photo")
        s.back()
        s.press("broken.jpg")
        s.waitFor("This picture can’t be shown. The file may be damaged.")
        s.noSlop()
    }

    @Test
    fun textAndFilms() {
        s.press("README")
        s.waitFor("Käse")
        s.press("Full screen")
        compose.waitUntil(20_000) { s.settle(); s.texts().count { "Käse" in it } > 1 }
        s.back()
        s.press("film.mkv")
        s.waitFor("Changed")
        while (started() != null) Unit
        s.pressIcon("Play")
        assertEquals(FilmActivity::class.java.name, started()!!.component!!.className)
    }

    @Test
    fun whatIsntShownGoesToItsApp() {
        while (started() != null) Unit
        s.press("drawing.dwg")
        var i: Intent? = null
        compose.waitUntil(10_000) { s.settle(); i = started(); i != null }
        assertEquals(Intent.ACTION_VIEW, i!!.action)
        assertEquals("drawing.dwg", i!!.data!!.lastPathSegment!!.substringAfterLast('/'))
        // a program is shown for what it is, and nothing is asked to open it
        s.press("setup.apk")
        s.waitFor("Changed")
        assertNull(started())
        assertEquals(true, s.texts().none { it == "Open with" })
        assertEquals("", Kinds.show(com.netspline.app.data.entryOf("setup.apk", "setup.apk", false, 4, 0), s.app.graph.places.fs("home")))
    }
}
