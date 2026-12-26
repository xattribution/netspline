package io.github.xattribution.burrow.ui.files

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.net.Uri
import io.github.xattribution.burrow.core.Entry
import io.github.xattribution.burrow.data.Place
import io.github.xattribution.burrow.data.RemoteFileProvider

/**
 * Hands files to another app through the share sheet (a message, an email, a
 * chat). The app reads each one straight from where it is, through
 * [RemoteFileProvider], so nothing downloads first.
 */
fun sendFiles(ctx: Context, place: String, files: List<Entry>) {
    if (files.isEmpty()) return
    val uris: List<Uri> = files.map { RemoteFileProvider.uriFor(ctx, it, place) }
    val types = files.map { RemoteFileProvider.mimeOf(it.name) }.distinct()
    val type = types.singleOrNull() ?: types.map { it.substringBefore('/') }.distinct().singleOrNull()?.let { "$it/*" } ?: "*/*"
    val i = if (uris.size == 1) {
        Intent(Intent.ACTION_SEND).putExtra(Intent.EXTRA_STREAM, uris[0])
    } else {
        Intent(Intent.ACTION_SEND_MULTIPLE).putParcelableArrayListExtra(Intent.EXTRA_STREAM, ArrayList(uris))
    }
    i.type = type
    // the clip carries the read grant to whichever app is picked
    i.clipData = ClipData(files[0].name, types.toTypedArray(), ClipData.Item(uris[0])).apply { uris.drop(1).forEach { addItem(ClipData.Item(it)) } }
    i.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    try {
        ctx.startActivity(Intent.createChooser(i, if (files.size == 1) "Send ${files[0].name}" else "Send ${files.size} files").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    } catch (e: ActivityNotFoundException) {
        throw IllegalStateException("No app on this phone takes files.")
    }
}

/** What deleting does in [place], for one item or several. */
fun deleteNote(place: Place?, many: Boolean = true): String {
    val subj = if (many) "They" else "It"
    val are = if (many) "they're" else "it's"
    return when (place) {
        is Place.Home, is Place.Peer, is Place.All, null -> "$subj go${if (many) "" else "es"} to Burrow's trash and can be restored for 30 days."
        is Place.Device -> "$subj go${if (many) "" else "es"} to the trash on ${place.name} and can be restored for 30 days."
        is Place.Phone -> "$subj${if (many) "'re" else "'s"} deleted from " + (if (place.removable) "the ${place.name}" else "this phone") + " for good."
        is Place.Smb -> "This share has no trash, so $are gone for good."
        is Place.Folder -> "The app that holds ${if (many) "them" else "it"} decides; most delete for good."
    }
}
