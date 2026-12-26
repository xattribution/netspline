package com.netspline.app.data

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Build
import com.netspline.app.BuildConfig
import com.netspline.app.core.AccountDisabledException
import com.netspline.app.core.ServerApi
import com.netspline.app.core.ServerChannel
import com.netspline.app.core.ServerTls
import com.netspline.app.core.DeviceInfo
import com.netspline.app.core.DeviceKeys
import com.netspline.app.core.NotPairedException
import com.netspline.app.core.OkHttpTransport
import com.netspline.app.core.PairResult
import com.netspline.app.core.PairingLink
import com.netspline.app.core.Routes
import com.netspline.app.core.UnreachableException
import com.netspline.app.core.Way
import com.netspline.app.ui.SERVER
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.coroutines.cancellation.CancellationException

/** How the app is reaching the server right now. */
sealed interface Link {
    data object Unknown : Link
    /** [tethered]: through the server's tethersys bridge rather than one of its addresses. */
    data class Online(val atHome: Boolean, val base: String, val tethered: Boolean = false, val way: Way = if (atHome) Way.HOME else Way.RELAY) : Link
    data class Offline(val message: String) : Link
    data class Disabled(val message: String) : Link
    data object Removed : Link
}

/**
 * Picks the address for the network the phone is on: the home address first on
 * Wi-Fi or Ethernet, the public one first elsewhere. Trying the home address
 * on a stranger's Wi-Fi is harmless: nothing reusable is ever sent, and a server
 * that isn't the server can't answer the handshake. The tethersys forward, when
 * The server offers one, comes last everywhere: it works from any network, but an
 * address of the server's own is the shorter way when one answers.
 */
class NetworkRoutes(
    context: Context,
    private val paired: () -> Paired?,
    private val tether: () -> String? = { null },
    private val openTether: suspend () -> Unit = {},
    onChange: () -> Unit,
) : Routes {
    private val cm = context.getSystemService(ConnectivityManager::class.java)

    init {
        runCatching {
            cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) = onChange()
                override fun onLost(network: Network) = onChange()
            })
        }
    }

    fun onHomeNetwork(): Boolean {
        val caps = cm.getNetworkCapabilities(cm.activeNetwork) ?: return false
        return caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
    }

    fun unmetered(): Boolean {
        val caps = cm.getNetworkCapabilities(cm.activeNetwork) ?: return false
        return caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
    }

    override suspend fun prepare() {
        if (paired()?.preference != RoutePreference.HOME) openTether()
    }

    override fun candidates(): List<String> {
        val p = paired() ?: return emptyList()
        val home = p.home
        val away = p.away
        val t = tether()
        return when (p.preference) {
            RoutePreference.HOME -> listOfNotNull(home)
            RoutePreference.AWAY -> listOfNotNull(away, t)
            RoutePreference.AUTO -> {
                val caps = cm.getNetworkCapabilities(cm.activeNetwork)
                val vpn = caps?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == true
                when {
                    onHomeNetwork() -> listOfNotNull(home, away, t)
                    vpn -> listOfNotNull(away, home, t)
                    else -> listOfNotNull(away ?: home, t)
                }
            }
        }.distinct()
    }
}

/** The server this phone is paired with by a QR code, or another one paired the same way. */
class Connection(context: Context, private val device: DeviceStore, private val tether: Tether? = null) : ServerConn {
    /** Called while the pairing that is about to go is still known. */
    var leaving: () -> Unit = {}
    private val transport = OkHttpTransport(ServerTls.client({ device.current?.info?.pins?.toSet().orEmpty() }))
    private val _status = MutableStateFlow<Link>(Link.Unknown)
    override val status: StateFlow<Link> = _status
    private var cached: Pair<DeviceKeys, ServerApi>? = null
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val enrolling = AtomicBoolean(false)
    @Volatile private var lastEnroll = 0L

    /** The server's tethersys bridge, while "Reach from anywhere" is on there. */
    private fun bridge(): String? = device.current?.info?.tether?.takeIf { it.isNotEmpty() }

    val routes = NetworkRoutes(
        context,
        paired = { device.current },
        tether = { bridge()?.let { tether?.openBase(it) } },
        openTether = { bridge()?.let { tether?.base(it) } },
    ) { synchronized(this) { cached?.second?.channel?.forgetRoute() } }

    /** The API for the paired server, or null when this phone isn't paired. */
    fun api(): ServerApi? = synchronized(this) {
        val p = device.current ?: return null
        cached?.takeIf { it.first === p.keys }?.second
            ?: ServerApi(ServerChannel(transport, routes, p.keys, onServerInfo = { device.updateInfo(it) })).also { cached = p.keys to it }
    }

    /** Runs [block] against the server, keeping [status] current. */
    override suspend fun <T> use(block: suspend (ServerApi) -> T): T {
        val api = api() ?: throw NotPairedException("This phone isn't paired with $SERVER.")
        try {
            val r = block(api)
            val base = api.channel.activeBase.orEmpty()
            _status.value = Link.Online(base.isNotEmpty() && base == device.current?.home, base, tether?.carries(base) == true)
            enroll(api)
            return r
        } catch (e: NotPairedException) {
            forget()
            throw e
        } catch (e: AccountDisabledException) {
            _status.value = Link.Disabled(e.message.orEmpty())
            throw e
        } catch (e: UnreachableException) {
            _status.value = Link.Offline(if (routes.candidates().isEmpty()) "No address to reach $SERVER from this network." else "Can't reach $SERVER right now.")
            throw e
        }
    }

    /**
     * Pairs with the server's tethersys bridge in the background, once the server says it
     * has one: an invite comes through the channel and is used right away. Tried
     * again at most every ten minutes if it fails.
     */
    private fun enroll(api: ServerApi) {
        val t = tether ?: return
        val id = bridge() ?: return
        if (!t.usable || t.openBase(id) != null) return
        val now = System.currentTimeMillis()
        if (now - lastEnroll < 600_000 || !enrolling.compareAndSet(false, true)) return
        lastEnroll = now
        scope.launch {
            try {
                if (!t.knows(id)) {
                    val inv = api.tetherInvite()
                    if (inv.id == id) t.join(inv.invite)
                }
                if (t.base(id) != null) lastEnroll = 0
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                // never the invite itself: it is a credential
                android.util.Log.w(Tether.TAG, "joining the bridge failed: ${e.javaClass.simpleName}: ${e.message}")
            } finally {
                enrolling.set(false)
            }
        }
    }

    suspend fun pair(link: PairingLink, name: String): PairResult {
        val tr = OkHttpTransport(ServerTls.client({ setOfNotNull(link.pin) }))
        val res = ServerChannel.pair(tr, link, DeviceInfo(name.ifBlank { Build.MODEL }, "android", "${Build.MANUFACTURER} ${Build.MODEL}".trim(), BuildConfig.VERSION_NAME))
        synchronized(this) { cached = null }
        leaving()
        device.save(res)
        _status.value = Link.Unknown
        return res
    }

    /** Removes this phone from the server (best effort) and forgets the keys. */
    suspend fun unpair() {
        runCatching { api()?.unpair() }
        forget()
    }

    private fun forget() {
        synchronized(this) { cached = null }
        bridge()?.let { id -> tether?.let { t -> scope.launch { t.forget(id) } } }
        leaving()
        device.clear()
        _status.value = Link.Removed
    }
}
