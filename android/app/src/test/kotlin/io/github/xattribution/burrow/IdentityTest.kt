package io.github.xattribution.burrow

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import androidx.test.core.app.ApplicationProvider
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/** What Android knows the app by. A phone that has it only takes an update that says the same. */
@RunWith(RobolectricTestRunner::class)
class IdentityTest {
    private val app = ApplicationProvider.getApplicationContext<BurrowApp>()

    private fun opens(link: String) =
        app.packageManager.queryIntentActivities(Intent(Intent.ACTION_VIEW, Uri.parse(link)).addCategory(Intent.CATEGORY_BROWSABLE), PackageManager.MATCH_DEFAULT_ONLY).isNotEmpty()

    @Test
    fun whatItIs() {
        assertEquals("com.netspline.app", app.packageName)
        assertEquals("Netspline", app.applicationInfo.loadLabel(app.packageManager).toString())
        assertTrue(BuildConfig.CONNECT_URL.isNotEmpty())
        for (l in listOf("netspline://join?code=x", "netspline://signin?code=x", "burrow://pair?v=1")) assertTrue(l, opens(l))
        for (l in listOf("burrow://join?code=x", "burrow://signin?code=x")) assertFalse(l, opens(l))
    }

    /** Folders and files that other apps remember are under these addresses. */
    @Test
    fun itsAddressesAreItsOwn() {
        val p = app.packageManager.getPackageInfo(app.packageName, PackageManager.GET_PROVIDERS or PackageManager.GET_PERMISSIONS)
        val own = p.providers!!.flatMap { it.authority.split(';') } + p.permissions.orEmpty().map { it.name }
        assertEquals(emptyList<String>(), own.filter { !it.startsWith(app.packageName + ".") })
        for (a in listOf("remote", "documents")) assertTrue(a, "com.netspline.app.$a" in own)
        assertEquals(false, Manifest.permission.REQUEST_INSTALL_PACKAGES in p.requestedPermissions!!)
    }
}
