package io.github.xattribution.burrow.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import io.github.xattribution.burrow.core.AccountPhase
import io.github.xattribution.burrow.graph
import io.github.xattribution.burrow.ui.account.WelcomeScreen
import io.github.xattribution.burrow.ui.net.Allow
import io.github.xattribution.burrow.ui.net.AllowStep
import io.github.xattribution.burrow.ui.net.ChoosePane
import io.github.xattribution.burrow.ui.net.Ic
import io.github.xattribution.burrow.ui.net.IconBtn
import io.github.xattribution.burrow.ui.net.LocalShell
import io.github.xattribution.burrow.ui.net.NetApp
import io.github.xattribution.burrow.ui.net.OpenedWith
import io.github.xattribution.burrow.ui.net.Shell
import io.github.xattribution.burrow.ui.net.Type
import io.github.xattribution.burrow.ui.net.look
import io.github.xattribution.burrow.ui.net.net

/** Where a file is shown that is only on this phone still, as a message says it. */
const val KEPT_IN = "Transfers"

/** The paired server: its place among the others, and what sentences call it. */
const val HOME_NAME = "My server"
const val SERVER = "your server"

/** Not on an account and not paired: the first screen. Otherwise the app. */
@Composable
fun App(link: String?, onLinkUsed: () -> Unit, ask: String?, onAsked: () -> Unit) {
    val g = LocalContext.current.graph
    val paired by g.device.state.collectAsState()
    val account by g.account.state.collectAsState()
    if (account.loading) return // a moment: the saved account is being checked
    if (paired == null && account.phase != AccountPhase.READY) {
        val shell: Shell = viewModel()
        LaunchedEffect(Unit) { shell.reset() }
        WelcomeScreen(link, onLinkUsed)
    }
    else {
        val ctx = LocalContext.current
        var allow by remember { mutableStateOf(Allow.due(ctx)) }
        if (allow) { AllowStep { allow = false }; return }
        OpenedWith(link, onLinkUsed)
        NetApp(ask, onAsked)
    }
}

/** Where in the app's places something is saved, for the share popup. */
@Composable
fun FolderPicker(title: String, action: String, onCancel: () -> Unit, onPick: (place: String, dir: String) -> Unit) {
    val g = LocalContext.current.graph
    val shell: Shell = viewModel()
    val pane = remember { ChoosePane(title, "Save in", g.net.usedLast().firstOrNull()) { g.net.used(it); onPick(it.place, it.path) } }
    BackHandler { onCancel() }
    CompositionLocalProvider(LocalShell provides shell) {
        Column(Modifier.fillMaxSize().background(look.surface).safeDrawingPadding(), horizontalAlignment = Alignment.CenterHorizontally) {
            Row(Modifier.widthIn(max = 560.dp).fillMaxWidth().padding(start = 16.dp, end = 8.dp, top = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(title, Modifier.weight(1f), style = Type.xl)
                IconBtn(Ic.x, "Cancel", onCancel)
            }
            Box(Modifier.widthIn(max = 560.dp).weight(1f)) { pane.Body() }
        }
    }
}
