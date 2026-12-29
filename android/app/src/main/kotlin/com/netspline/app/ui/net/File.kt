@file:OptIn(ExperimentalLayoutApi::class)

package com.netspline.app.ui.net

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import com.netspline.app.core.Entry
import com.netspline.app.core.Info
import com.netspline.app.data.ServerFs
import com.netspline.app.data.Place
import com.netspline.app.graph
import com.netspline.app.media.Kinds
import com.netspline.app.ui.FilmActivity
import com.netspline.app.ui.common.Load
import com.netspline.app.ui.files.FilesViewModel
import com.netspline.app.ui.files.Preview
import com.netspline.app.ui.files.openWith
import com.netspline.app.ui.files.sendFiles
import kotlinx.coroutines.CancellationException

/** A file beside its list, or a folder's details: what it is, and what can be done with it. */
class FilePane(val place: String, val entry: Entry, private val among: List<Entry> = emptyList()) : Pane(entry.name) {
    @Composable
    override fun Body() {
        val ctx = LocalContext.current
        val g = ctx.graph
        val shell = LocalShell.current
        val e = entry
        var info by remember { mutableStateOf<Load<Info>>(Load.Loading) }
        var tick by remember { mutableStateOf(0) }
        var full by remember { mutableStateOf(false) }
        // why it isn't shown here, and whether another app was asked to
        var cant by remember { mutableStateOf<String?>(null) }
        var asked by remember { mutableStateOf(false) }
        LaunchedEffect(tick) {
            val fs = g.places.fs(place)
            info = try {
                Load.Ready((fs as? ServerFs)?.conn?.use { it.info(e.path) } ?: fs.stat(e.path).let { Info(entry = it, canRead = true, canChange = true) })
            } catch (x: Exception) {
                if (x is CancellationException) throw x
                Load.Failed(said(x, g.places.nameOf(place)))
            }
        }
        LaunchedEffect(Unit) { g.transfers.landed.collect { (p, dir) -> if (p == place && dir == e.path.parent()) tick++ } }
        val i = (info as? Load.Ready)?.value
        val preview = Kinds.show(e, g.places.fs(place))
        Form {
            // its room is there from the start, so nothing under it moves
            when {
                e.dir -> Box(Modifier.fillMaxWidth().heightIn(min = 120.dp), contentAlignment = Alignment.Center) { FolderIcon(84.dp) }
                preview in setOf("image", "video", "still") -> Box(Modifier.fillMaxWidth().aspectRatio(3 / 2f).clip(Round.notice).background(look.fill).clickable(role = Role.Button, onClickLabel = if (preview == "video") "Play" else "Open full screen") { if (preview == "video") FilmActivity.open(ctx, place, e) else full = true }, contentAlignment = Alignment.Center) {
                    // most photos fill the room that was held for them; tall and very wide ones are shown whole
                    var fills by remember { mutableStateOf(true) }
                    Shown(place, e, Modifier.fillMaxSize(), if (fills) ContentScale.Crop else ContentScale.Fit, onNo = { if (preview == "still") { if (!asked) { asked = true; cant = hand(ctx, place, e) ?: "" } } else if (preview != "video") cant = "This picture can’t be shown. The file may be damaged." }) { r -> fills = r in 1.2f..1.6f }
                    if (preview == "video") Box(Modifier.size(60.dp).clip(Round.full).background(Color(0x99000000)), contentAlignment = Alignment.Center) { Icon(Ic.play, "Play", Modifier.size(30.dp), tint = Color.White) }
                }
                preview in setOf("audio", "text", "pdf", "page") && cant == null -> Box(Modifier.fillMaxWidth().clip(Round.notice).background(look.fill)) {
                    Preview(e, preview, place, Modifier.fillMaxWidth().let { m -> if (preview == "audio") m else m.height(460.dp) }) { why -> cant = why; if (!asked) { asked = true; hand(ctx, place, e)?.let { cant = "$why $it" } } }
                }
                else -> Pic(place, e, Modifier.fillMaxWidth().aspectRatio(16 / 8f).clip(Round.notice), 52.dp)
            }
            cant?.takeIf { it.isNotEmpty() }?.let { Text(it, Modifier.padding(top = 12.dp), color = look.ink2) }
            FlowRow(Modifier.padding(top = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                val own = g.places.get(place) is Place.Phone
                val shares = if (own) g.places.server() != null else g.places.conn(place) != null && g.places.get(place) !is Place.Peer
                if (shares) Button("Share link", { shell.open(SharePane(place, e), on = true) }, kind = Btn.PRIMARY, icon = Ic.link, enabled = own || i?.canShare != false)
                if (e.dir) Button("Open", { shell.folder(place, e.path) }, icon = Ic.files)
                else if (preview in setOf("text", "pdf", "page") && cant == null) Button("Full screen", { full = true }, icon = Ic.grid)
                else if ((preview.isEmpty() || cant != null) && !Kinds.program(e)) Button("Open with", { runCatching { openWith(ctx, place, e) }.onFailure { shell.say(said(it)) } }, icon = Ic.open)
                else if (g.places.get(place) !is Place.Phone) Button("Download", { download(g, shell, place, e) }, icon = Ic.download)
                else Button("Send", { runCatching { sendFiles(ctx, place, listOf(e)) }.onFailure { shell.say(said(it)) } }, icon = Ic.send)
                FileMenu(place, e, null, filled = true, onGone = { shell.close(this@FilePane) })
            }
            Trouble((info as? Load.Failed)?.message, Modifier.padding(top = 16.dp))
            Column(Modifier.padding(top = 20.dp)) {
                val at = listOf(e.path.parent().replace("/", " / "), g.places.nameOf(place)).filter { it.isNotEmpty() }
                Detail("Folder", at.joinToString(" on "))
                if (e.mtime > 0) Detail("Changed", whenAt(ctx, e.mtime).cap())
                Detail(if (e.dir) "Holds" else "Size", if (e.dir) i?.let { "${plural(it.items, "item")}, ${size(it.totalSize)}" }.orEmpty() else size(i?.entry?.size ?: e.size))
            }
            val links = i?.shares.orEmpty().filter { it.state == "active" }
            if (links.isNotEmpty() && g.places.conn(place) != null) {
                Head("Links", Modifier.padding(top = 24.dp))
                Column(Modifier.outsetLines()) { Lines(links) { s -> Line(s.url.substringAfter("://"), note = endsWords(ctx, s), lines = 1, go = true) { shell.open(LinkPane(place, s, "Links"), on = true) } } }
            }
        }
        if (full) Viewer(place, e, among.filter { Kinds.show(it, g.places.fs(place)) in setOf("image", "video") }) { full = false }
    }
}

@Composable
private fun Detail(label: String, value: String) = Row(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
    Text(label, Modifier.width(88.dp), color = look.ink2)
    SelectionContainer(Modifier.weight(1f)) { Text(value) }
}

/** Hands a file to the app the phone has for it. Null when that went well, else why not, in a sentence. A program is never opened. */
fun hand(ctx: android.content.Context, place: String, e: Entry): String? =
    if (Kinds.program(e)) "Netspline doesn’t open programs. You can download it." else runCatching { openWith(ctx, place, e, direct = true) }.exceptionOrNull()?.let { said(it) }

/** Opens a file from a list: here where it can be shown, else in the app for it. */
fun Shell.file(ctx: android.content.Context, place: String, e: Entry, among: List<Entry> = emptyList()) {
    if (Kinds.show(e, ctx.graph.places.fs(place)).isNotEmpty() || Kinds.program(e)) return open(FilePane(place, e, among))
    hand(ctx, place, e)?.let { open(FilePane(place, e, among)); say(it) }
}

fun download(g: com.netspline.app.AppGraph, shell: Shell, place: String, e: Entry) {
    g.transfers.download(e.path, e.size, place)
    shell.say("Downloading ${e.name}", "Show") { shell.go(Dest.TRANSFERS) }
}

/** The three dots of a file or folder. */
@Composable
fun FileMenu(place: String, e: Entry, vm: FilesViewModel?, filled: Boolean = false, onGone: () -> Unit = {}) {
    val ctx = LocalContext.current
    val g = ctx.graph
    val shell = LocalShell.current
    val menu = rememberMenu()
    val run = rememberRun()
    var renaming by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    val p = g.places.get(place)
    val conn = g.places.conn(place)
    val root = !e.path.contains('/') && g.places.fs(place).isServer
    val away = p !is Place.Phone
    LaunchedEffect(run.error) { run.error?.let { shell.say(it); run.error = null } }
    Box {
        IconBtn(Ic.more, "More for ${e.name}", { menu.open = true }, filled = filled, tint = if (filled) look.ink else look.ink2)
        Menu(menu) {
            if (!filled && (if (p is Place.Phone) g.places.server() != null else conn != null && p !is Place.Peer)) Item("Share link", Ic.link) { shell.open(SharePane(place, e)) }
            if (e.dir && conn != null && p !is Place.Peer) Item("Receive files here", Ic.inbox) { shell.open(ReceivePane(Spot(place, e.path))) }
            if (!e.dir && away && (!filled || Kinds.show(e, g.places.fs(place)).let { it.isEmpty() || it in setOf("text", "pdf", "page") })) Item("Download", Ic.download) { download(g, shell, place, e) }
            if (!e.dir && (!filled || away)) Item("Send", Ic.send) { runCatching { sendFiles(ctx, place, listOf(e)) }.onFailure { shell.say(said(it)) } }
            if (!e.dir && !Kinds.program(e) && (!filled || Kinds.show(e, g.places.fs(place)).isNotEmpty())) Item("Open with", Ic.open) { runCatching { openWith(ctx, place, e) }.onFailure { shell.say(said(it)) } }
            if (conn != null) Item(if (e.fav) "Remove from favorites" else "Add to favorites", Ic.star) { run.go(p?.name) { conn.use { it.setFavorite(e.path, !e.fav) }; g.transfers.landed.tryEmit(place to e.path.parent()); shell.say(if (e.fav) "${e.name} isn’t a favorite any more" else "${e.name} is a favorite") } }
            if (filled || vm == null) Item("Show in its folder", Ic.files) { shell.show(place, e.path) }
            if (e.dir && LocalRoom.current.two) Item("Open beside", Ic.open) { shell.open(BesidePane(Spot(place, e.path))) }
            Rule()
            Item("Copy to", Ic.copy) { shell.open(moveTo(g, shell, place, listOf(e), false, vm), on = filled) }
            if (!root) {
                Item("Move to", Ic.move) { shell.open(moveTo(g, shell, place, listOf(e), true, vm), on = filled) }
                Item("Rename", Ic.edit) { renaming = true }
            }
            if (!filled) Item("Details", if (e.dir) Ic.files else Ic.file) { shell.open(FilePane(place, e)) }
            if (!root) { Rule(); Item("Delete", Ic.trash, danger = true) { deleting = true } }
        }
    }
    val own = vm ?: if (renaming || deleting) androidx.lifecycle.viewmodel.compose.viewModel(key = "net:$place") { FilesViewModel(g.places.fs(place)) } else null
    if (renaming) NameAsk("Rename", "Rename", e.name, { renaming = false }) { n ->
        try {
            g.places.fs(place).move(e.path, join(e.path.parent(), n))
            g.transfers.landed.tryEmit(place to e.path.parent())
            onGone()
            null
        } catch (x: Exception) {
            if (x is CancellationException) throw x
            said(x, p?.name)
        }
    }
    if (deleting && own != null) DeleteAsk(own, place, listOf(e)) { deleting = false; onGone() }
}
