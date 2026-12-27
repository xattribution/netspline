package com.netspline.app

import android.database.sqlite.SQLiteDatabase
import androidx.test.core.app.ApplicationProvider
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.impl.StartStopToken
import androidx.work.impl.WorkLauncherImpl
import androidx.work.impl.WorkManagerImpl
import androidx.work.impl.model.WorkGenerationalId
import androidx.work.testing.TestListenableWorkerBuilder
import com.netspline.app.core.AccountPhase
import com.netspline.app.data.KeyWrapper
import com.netspline.app.work.LaterWorker
import com.netspline.app.work.NoticeWorker
import com.netspline.app.work.SyncScheduler
import com.netspline.app.work.SyncWorker
import com.netspline.app.work.TransferWorker
import kotlinx.coroutines.runBlocking
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.BeforeClass
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.util.ReflectionHelpers
import java.io.File
import java.util.zip.ZipInputStream

/**
 * A phone with version 0.1.4 gets this one. phone-from-0.1.4.zip was written by the code of that
 * version, with its classes in their old package: "phone" is all the app had saved (paired with a
 * server, on an account, four backups, a file that waits to be sent, and what WorkManager had
 * planned for them), "server" and "lib" are the state and the files of the server.
 */
@RunWith(RobolectricTestRunner::class)
@Config(application = UpdateTest.UpdatedApp::class)
class UpdateTest {
    /** The app starting on what the old one left. WorkManager is the real one, set up by the app itself. */
    class UpdatedApp : TestApp() {
        override fun workManager() {
            // the one of the test before, which a phone that starts the app doesn't have
            for (f in listOf("sDefaultInstance", "sDelegatedInstance")) ReflectionHelpers.setStaticField(WorkManagerImpl::class.java, f, null)
            allFiles = true
            unpack("phone", dataDir)
            // the server, the folder and the app's own files are somewhere else in every run of the test
            File(dataDir, "shared_prefs/device.xml").run { writeText(readText().replace("127.0.0.1:$OLD_LAN", "127.0.0.1:${server.lanPort}").replace("127.0.0.1:$OLD_PUBLIC", "127.0.0.1:${server.publicPort}")) }
            SQLiteDatabase.openDatabase(getDatabasePath("burrow.db").path, null, SQLiteDatabase.OPEN_READWRITE).use { db ->
                db.execSQL("UPDATE pair SET local_uri = ? WHERE name = 'Trips'", arrayOf("file://$trips"))
                db.execSQL("UPDATE transfer SET local_uri = ? || substr(local_uri, instr(local_uri, '/outbox/'))", arrayOf("file://$filesDir"))
                db.rawQuery("SELECT l_mtime FROM base WHERE path = 'one.txt'", null).use { it.moveToFirst(); File(trips, "one.txt").setLastModified(it.getLong(0)) }
            }
            // The phone gets the update a moment after all this was planned, whenever the test runs. Work
            // that was for a day later would otherwise be due and have run before the test looks.
            SQLiteDatabase.openDatabase(File(noBackupFilesDir, "androidx.work.workdb").path, null, SQLiteDatabase.OPEN_READWRITE).use { db ->
                db.execSQL("UPDATE WorkSpec SET last_enqueue_time = last_enqueue_time + ? - (SELECT max(last_enqueue_time) FROM WorkSpec) WHERE last_enqueue_time > 0", arrayOf(System.currentTimeMillis()))
            }
        }

        /** Opens only with the name it was sealed under, as the Android Keystore does. */
        override fun keyWrapper(alias: String) = object : KeyWrapper {
            private val head = "$alias:".toByteArray()
            override fun wrap(plain: ByteArray) = head + plain.reversedArray()
            override fun unwrap(sealed: ByteArray): ByteArray {
                check(sealed.copyOf(head.size).contentEquals(head)) { "not sealed with $alias" }
                return sealed.copyOfRange(head.size, sealed.size).reversedArray()
            }
        }
    }

    companion object {
        private const val OLD_LAN = 34093
        private const val OLD_PUBLIC = 40089
        lateinit var server: TestServer
        lateinit var trips: File

        private fun unpack(part: String, to: File) = ZipInputStream(UpdateTest::class.java.getResourceAsStream("/phone-from-0.1.4.zip")!!).use { z ->
            generateSequence { z.nextEntry }.filter { it.name.startsWith("$part/") }.forEach { File(to, it.name.removePrefix("$part/")).apply { parentFile!!.mkdirs(); writeBytes(z.readBytes()) } }
        }

        @BeforeClass @JvmStatic
        fun up() {
            server = TestServer(from = { unpack("server", it.state); unpack("lib", it.lib) })
            trips = File(server.dir, "Trips").apply { mkdirs() }
            File(trips, "one.txt").writeText("first day")
            TestApp.connect = "https://127.0.0.1:1"
        }

        @AfterClass @JvmStatic
        fun down() { TestApp.connect = ""; server.close() }
    }

    private val app = ApplicationProvider.getApplicationContext<UpdatedApp>()
    private val g = app.graph

    private fun <T> rows(sql: String, row: (android.database.Cursor) -> T): List<T> =
        SQLiteDatabase.openDatabase(File(app.noBackupFilesDir, "androidx.work.workdb").path, null, SQLiteDatabase.OPEN_READONLY).use { db -> db.rawQuery(sql, null).use { c -> generateSequence { if (c.moveToNext()) row(c) else null }.toList() } }

    /** Android starts what WorkManager had it plan, as SystemJobService does when a job is due. */
    private fun androidStarts(sql: String) {
        val work = rows("SELECT id, generation, worker_class_name FROM WorkSpec WHERE $sql") { WorkGenerationalId(it.getString(0), it.getInt(1)) to it.getString(2) }
        assertTrue(sql, work.isNotEmpty())
        for ((id, name) in work) {
            WorkManagerImpl.getInstance(app).let { WorkLauncherImpl(it.processor, it.workTaskExecutor).startWork(StartStopToken(id)) }
            until("$name has run") { rows("SELECT state, period_count FROM WorkSpec WHERE id = '${id.workSpecId}'") { it.getInt(0) to it.getInt(1) }
                .all { (state, runs) -> state == 2 || (state == 0 && runs > 0) } } // no row: it put its successor in its place
        }
    }

    private fun until(what: String, ms: Long = 30_000, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + ms
        while (!ok()) {
            if (System.currentTimeMillis() > end) throw AssertionError("$what: ${rows("SELECT worker_class_name, state, run_attempt_count, stop_reason FROM WorkSpec") { c -> (0..3).map { c.getString(it) } }} ${g.db.pairQueries.all().executeAsList()} ${g.db.transferQueries.waiting().executeAsList()}")
            shadowOf(android.os.Looper.getMainLooper()).idle()
            Thread.sleep(50)
        }
    }

    /** Nobody has to pair, sign in or set anything up again, and what was planned runs by itself. */
    @Test
    fun aPhoneGoesOnWhereItWas() {
        val paired = g.device.current!!
        assertEquals("admin", paired.info.user)
        assertEquals("Pixel 10", paired.info.deviceName)
        runBlocking { g.account.loaded() }
        assertEquals(AccountPhase.READY to "ann@example.test", g.account.state.value.let { it.phase to it.email })
        assertEquals("dark", app.getSharedPreferences("look", 0).getString("mode", ""))
        assertEquals(listOf("Trips", "Photos", "Notes", "Music"), g.db.pairQueries.all().executeAsList().map { it.name })
        assertEquals(1L, g.db.pairQueries.countBase(1).executeAsOne())

        // the old key opens the server, and what the old version had planned is done
        File(trips, "two.txt").writeText("second day")
        val lib = server.lib
        androidStarts("id IN (SELECT work_spec_id FROM WorkName WHERE name = 'transfers') AND state = 0")
        until("the file that waited") { File(lib, "DOCS/plans.txt").let { it.exists() && it.readText() == "big plans" } }
        androidStarts("id IN (SELECT work_spec_id FROM WorkName WHERE name = 'sync-1')")
        until("the backup") { File(lib, "PHOTOS/Trips/two.txt").let { it.exists() && it.readText() == "second day" } }
        assertEquals("what was there already isn't sent again", setOf("one.txt", "two.txt"), File(lib, "PHOTOS/Trips").list()!!.toSet())
        assertTrue(rows("SELECT id FROM WorkSpec WHERE worker_class_name LIKE 'io.github.%' AND state = 0") { it.getString(0) }.size >= 4)
        androidStarts("worker_class_name LIKE 'io.github.%' AND state = 0")
        assertEquals("failed", emptyList<String>(), rows("SELECT worker_class_name FROM WorkSpec WHERE state = 3") { it.getString(0) })

        // each keeps its own time
        fun waiting(name: String) = WorkManager.getInstance(app).getWorkInfosForUniqueWork(name).get().count { it.state == WorkInfo.State.ENQUEUED }
        for (n in listOf("sync-1", "sync-2", "sync-3", SyncScheduler.PHOTOS, SyncScheduler.WIFI, "notices")) assertEquals(n, 1, waiting(n))
        assertEquals("Music waits for Wi-Fi, not for an hour", 0, waiting("sync-4"))
    }

    /** Whatever the old version had planned is made into the class that does it now. */
    @Test
    fun everyKindOfPlannedWorkIsKnown() {
        val old = File(app.cacheDir, "old").also { unpack("phone/no_backup", it) }
        val names = SQLiteDatabase.openDatabase(File(old, "androidx.work.workdb").path, null, SQLiteDatabase.OPEN_READONLY).use { db ->
            db.rawQuery("SELECT DISTINCT worker_class_name FROM WorkSpec", null).use { c -> generateSequence { if (c.moveToNext()) c.getString(0) else null }.toSet() }
        }
        assertTrue("$names", names.all { it.startsWith("io.github.xattribution.burrow.work.") })
        var params: androidx.work.WorkerParameters? = null
        TestListenableWorkerBuilder<LaterWorker>(app).setWorkerFactory(object : androidx.work.WorkerFactory() {
            override fun createWorker(appContext: android.content.Context, workerClassName: String, workerParameters: androidx.work.WorkerParameters): androidx.work.ListenableWorker? { params = workerParameters; return null }
        }).build()
        val made = names.map { app.workManagerConfiguration.workerFactory.createWorkerWithDefaultFallback(app, it, params!!)!!::class }.toSet()
        assertEquals(setOf(SyncWorker::class, TransferWorker::class, LaterWorker::class, NoticeWorker::class), made)
    }
}
