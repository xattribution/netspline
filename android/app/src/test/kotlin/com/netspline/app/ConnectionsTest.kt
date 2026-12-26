package com.netspline.app

import android.content.Intent
import android.net.Uri
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.work.testing.TestListenableWorkerBuilder
import com.netspline.app.core.Entry
import com.netspline.app.core.PairingLink
import com.netspline.app.data.Place
import com.netspline.app.data.RemoteFileProvider
import com.netspline.app.data.SmbSettings
import com.netspline.app.ui.MainActivity
import com.netspline.app.ui.files.DragDrop
import com.netspline.app.ui.net.Appearance
import com.netspline.app.work.TransferWorker
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.BeforeClass
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.GraphicsMode
import java.io.File

/** What a paired phone does with files beyond its own screens: into other apps, and between this server, another one and an SMB share. */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ConnectionsTest {
    companion object {
        lateinit var server: TestServer

        @BeforeClass @JvmStatic
        fun up() {
            server = TestServer()
            File(server.lib, "DOCS/Manuals").mkdirs()
            File(server.lib, "DOCS/recipes.md").writeText("# Pancakes\n\n2 eggs, 1 cup flour, milk.")
            TestApp.connect = "https://127.0.0.1:1"
        }

        @AfterClass @JvmStatic
        fun down() { TestApp.connect = ""; server.close() }
    }

    @get:Rule
    val compose = createEmptyComposeRule()
    private val s by lazy { Screens(compose, "connections") }
    private val ctx get() = s.app
    private val g get() = s.app.graph

    @Before
    fun pair() {
        org.robolectric.shadows.ShadowBuild.setModel("Pixel 10")
        s.launch(Intent(Intent.ACTION_VIEW, Uri.parse(server.pairingLink()), s.app, MainActivity::class.java))
        s.waitFor("Connect to this server?")
        s.press("Connect")
        s.waitFor("DOCS")
    }

    @After
    fun close() { s.close(); Appearance.forget(); s.app.allFiles = false }

    private fun work() = runBlocking { TestListenableWorkerBuilder<TransferWorker>(s.app).build().doWork() }

    @Test
    fun anotherAppReadsAFileStraightFromTheServer() {
        val body = File(server.lib, "DOCS/recipes.md").readBytes()
        val e = Entry(path = "DOCS/recipes.md", name = "recipes.md", size = body.size.toLong())
        // the address another app gets, and what it learns from it without a download
        val uri = RemoteFileProvider.uriFor(ctx, e)
        val f = RemoteFileProvider.parse(uri)!!
        assertEquals(e.path, f.path)
        val provider = org.robolectric.Robolectric.buildContentProvider(RemoteFileProvider::class.java).create(RemoteFileProvider.authority(ctx)).get()
        provider.query(uri, null, null, null, null).use { c ->
            assertTrue(c.moveToFirst())
            assertEquals("recipes.md", c.getString(c.getColumnIndexOrThrow(android.provider.OpenableColumns.DISPLAY_NAME)))
            assertEquals(body.size.toLong(), c.getLong(c.getColumnIndexOrThrow(android.provider.OpenableColumns.SIZE)))
        }
        // reading streams from the server: in order, then a jump back, then past the end
        assertEquals("home", f.place)
        val r = RemoteFileProvider.Reader(ctx.graph.places.fs(f.place), f)
        val buf = ByteArray(8)
        assertEquals(8, r.onRead(0, 8, buf)); assertEquals(String(body, 0, 8), String(buf))
        assertEquals(8, r.onRead(8, 8, buf)); assertEquals(String(body, 8, 8), String(buf))
        assertEquals(6, r.onRead(2, 6, buf)); assertEquals(String(body, 2, 6), String(buf, 0, 6))
        assertEquals(0, r.onRead(body.size.toLong(), 8, buf))
        r.onRelease()
        // drops that would do nothing or loop are refused
        assertTrue(DragDrop.canMove("DOCS/recipes.md", "DOCS/Manuals"))
        assertTrue(!DragDrop.canMove("DOCS/recipes.md", "DOCS"))
        assertTrue(!DragDrop.canMove("DOCS/Manuals", "DOCS/Manuals"))
        assertTrue(!DragDrop.canMove("DOCS/Manuals", "DOCS/Manuals/old"))
    }

    /** Another server, and (when a test SMB server runs) an SMB share. */
    @Test
    fun otherPlaces() {
        TestServer(listOf("DOCS", "SHARED")).use { peer ->
            File(peer.lib, "SHARED/Trip/beach.txt").apply { parentFile!!.mkdirs(); writeText("sand and sun") }
            val alex = runBlocking { g.places.pairPeer(PairingLink.parse(peer.pairingLink()), "Alex's server", "Test phone") }
            // its keys are its own, and this phone's server never hears of it
            assertTrue(alex.store.current!!.keys.deviceId.contentEquals(g.device.current!!.keys.deviceId).not())
            assertTrue(!server.web("GET", "/api/remotes").contains("Alex"))

            s.waitFor("Alex's server")
            s.press("Alex's server")
            s.waitFor("SHARED")
            s.press("SHARED")
            s.waitFor("Trip")

            // copy a folder from it to this phone's server, through the phone
            val trip = runBlocking { g.places.fs(alex.id).stat("SHARED/Trip") }
            g.transfers.copy(alex.id, trip, Place.HOME, "DOCS", move = false)
            work()
            assertEquals("sand and sun", File(server.lib, "DOCS/Trip/beach.txt").readText())
            assertTrue("a copy leaves the original", File(peer.lib, "SHARED/Trip/beach.txt").exists())

            // a drag-out address for a file there reads from there
            val beach = runBlocking { g.places.fs(alex.id).stat("SHARED/Trip/beach.txt") }
            val f = RemoteFileProvider.parse(RemoteFileProvider.uriFor(ctx, beach, alex.id))!!
            val buf = ByteArray(4)
            RemoteFileProvider.Reader(g.places.fs(f.place), f).run { assertEquals(4, onRead(0, 4, buf)); onRelease() }
            assertEquals("sand", String(buf))

            // Link to my NAS: this phone's server (the phone is its admin) now reaches Alex's itself
            val msg = runBlocking { g.places.linkToHome(alex.id, homeIsAdmin = true) }
            assertTrue(msg, msg.contains("library"))
            assertTrue(server.web("GET", "/api/remotes").contains("Alex's server"))
            assertTrue(server.web("GET", "/api/ls?path=" + java.net.URLEncoder.encode("Alex's server/SHARED/Trip", "UTF-8")).contains("beach.txt"))

            smbPlace()

            // removing it unpairs this phone from Alex's server
            runBlocking { g.places.remove(alex.id) }
            assertTrue(g.places.get(alex.id) == null)
            assertTrue(!peer.web("GET", "/api/devices").contains("Test phone"))
        }
    }

    /** A copy sent to a folder the server can't write to fails at once with the reason on screen, instead of trying again out of sight. */
    @Test
    fun aCopyThatCantLandSaysWhy() {
        val locked = File(server.lib, "DOCS/Locked").apply { mkdirs(); setWritable(false) }
        // permissions don't stop root, which is who runs this in a container
        fun fixed(on: String) = ProcessBuilder("chattr", on, locked.path).start().waitFor()
        val root = locked.canWrite()
        if (root) assertEquals(0, fixed("+i"))
        val top = android.os.Environment.getExternalStorageDirectory()
        File(top, "Download/trip.txt").apply { parentFile!!.mkdirs(); writeText("tickets") }
        ctx.allFiles = true
        try {
            g.transfers.copy(Place.PHONE, Entry(path = "Download/trip.txt", name = "trip.txt", size = 7), Place.HOME, "DOCS/Locked", move = false)
            work()
            s.waitFor("Couldn’t copy trip.txt: that folder on the NAS is read-only")
            assertTrue(locked.list().isNullOrEmpty())
        } finally {
            if (root) fixed("-i")
            locked.setWritable(true)
            locked.deleteRecursively()
            File(top, "Download").deleteRecursively()
        }
    }

    @Test
    fun aPhoneTheServerRemovedStartsOver() {
        server.web("DELETE", "/api/devices/${g.device.current!!.info.deviceId}")
        s.press("DOCS")
        s.waitFor("Use my own server")
        assertEquals(null, g.device.current)
    }

    /** The same against a real Samba server, when ci/smb-server.sh is running (NETSPLINE_TEST_SMB). */
    private fun smbPlace() {
        val env = System.getenv("NETSPLINE_TEST_SMB") ?: return
        val (host, port, share, user, pass, dir) = env.split(":", limit = 6).let { Six(it[0], it[1].toInt(), it[2], it[3], it[4], it[5]) }
        val sub = "app-${System.nanoTime()}"
        File(dir, "$sub/Scans").mkdirs()
        File(dir, "$sub/Scans/receipt.txt").writeText("paid in full")
        File(dir, sub).walk().forEach { it.setWritable(true, false); it.setReadable(true, false) }
        val bad = runCatching { runBlocking { g.places.addSmb("Bad", SmbSettings(host, port, share, user, "wrong", folder = sub)) } }
        assertTrue("wrong password: ${bad.exceptionOrNull()}", bad.exceptionOrNull()?.message.orEmpty().contains("turned down"))
        val office = runBlocking { g.places.addSmb("Office", SmbSettings(host, port, share, user, pass, folder = sub)) }
        val fs = g.places.fs(office.id)
        runBlocking {
            assertEquals(listOf("Scans"), fs.ls("").entries.map { it.name })
            fs.open("Scans/receipt.txt", from = 5).use { assertEquals("in full", it.source.readUtf8()) }
            assertEquals("Scans/receipt (2).txt", fs.put("Scans", "receipt.txt", 3, 1_700_000_000_000, open = { okio.Buffer().writeUtf8("two") }))
            fs.mkdir("Old")
            assertEquals("Old/receipt.txt", fs.move("Scans/receipt.txt", "Old/receipt.txt"))
            assertTrue("a move doesn't replace", runCatching { fs.move("Scans/receipt (2).txt", "Old/receipt.txt") }.isFailure)
            fs.delete("Scans/receipt (2).txt")
        }
        assertEquals("paid in full", File(dir, "$sub/Old/receipt.txt").readText())
        val top = runBlocking { fs.ls("").entries.map { it.name } }
        assertTrue("the share's top lists $top; the server sends ${rawSmbList(host, port, share, user, pass, sub)}", "Old" in top)
        assertTrue(!File(dir, "$sub/Scans/receipt (2).txt").exists())

        // move a file from this phone's server onto the share
        val notes = runBlocking { g.places.fs("home").stat("DOCS/notes.txt") }
        g.transfers.copy("home", notes, office.id, "Scans", move = true)
        work()
        assertEquals("hello notes", File(dir, "$sub/Scans/notes.txt").readText())
        assertTrue("the move took the original to the server's trash", !File(server.lib, "DOCS/notes.txt").exists())
        File(server.lib, "DOCS/notes.txt").writeText("hello notes") // other tests read it

        // link it to this phone's server
        runBlocking { g.places.linkToHome(office.id, homeIsAdmin = true) }
        assertTrue(server.web("GET", "/api/ls?path=Office%2FOld").contains("receipt.txt"))
    }

    /** Names and attributes exactly as the SMB server lists them. */
    private fun rawSmbList(host: String, port: Int, share: String, user: String, pass: String, dir: String): String =
        com.hierynomus.smbj.SMBClient(com.hierynomus.smbj.SmbConfig.builder().withSecurityProvider(com.hierynomus.security.bc.BCSecurityProvider()).build()).use { c ->
            val session = c.connect(host, port).authenticate(com.hierynomus.smbj.auth.AuthenticationContext(user, pass.toCharArray(), null))
            (session.connectShare(share) as com.hierynomus.smbj.share.DiskShare).use { d ->
                d.list(dir.replace('/', '\\')).joinToString { "${it.fileName}=0x${it.fileAttributes.toString(16)}" }
            }
        }

    private data class Six(val a: String, val b: Int, val c: String, val d: String, val e: String, val f: String)
}
