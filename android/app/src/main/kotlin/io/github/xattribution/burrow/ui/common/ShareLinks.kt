package io.github.xattribution.burrow.ui.common

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.widget.Toast
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import io.github.xattribution.burrow.BuildConfig
import io.github.xattribution.burrow.core.Share
import io.github.xattribution.burrow.graph
import io.github.xattribution.burrow.ui.net.net
import kotlinx.coroutines.launch

/** When a link stops working, and buttons to give it more time from then (or from now, once it has ended). */
@Composable
fun ExtendLink(s: Share, place: String, onExtended: (Share) -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        val ended = s.expires <= System.currentTimeMillis() / 1000
        Text(if (ended) "Ended ${formatWhen(s.expires)}" else "Works until ${formatDate(s.expires, ctx)}", style = MaterialTheme.typography.bodyMedium)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            listOf(30 * 60L to "+30 min", 24 * 3600L to "+1 day", 7 * 24 * 3600L to "+1 week").forEach { (secs, label) ->
                OutlinedButton(enabled = !busy, contentPadding = PaddingValues(horizontal = 12.dp), onClick = {
                    busy = true
                    scope.launch {
                        try {
                            val from = maxOf(s.expires, System.currentTimeMillis() / 1000)
                            onExtended(ctx.graph.net.on(place) { it.extendShare(s.id, from + secs) })
                        } catch (e: Exception) {
                            if (e is kotlinx.coroutines.CancellationException) throw e
                            Toast.makeText(ctx, friendly(e), Toast.LENGTH_SHORT).show()
                        } finally {
                            busy = false
                        }
                    }
                }) { Text(label) }
            }
        }
    }
}

fun copy(ctx: Context, text: String, secret: Boolean = false) {
    val clip = ClipData.newPlainText(if (secret) BuildConfig.APP_NAME else "${BuildConfig.APP_NAME} link", text)
    // the system then doesn't show it in the copy preview
    if (secret) clip.description.extras = android.os.PersistableBundle().apply { putBoolean("android.content.extra.IS_SENSITIVE", true) }
    ctx.getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
}

fun shareText(ctx: Context, text: String) {
    ctx.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text), "Share link").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
}

fun qrBitmap(text: String, size: Int): Bitmap {
    val m = QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, size, size, mapOf(EncodeHintType.MARGIN to 1))
    val px = IntArray(size * size) { i -> if (m[i % size, i / size]) android.graphics.Color.BLACK else android.graphics.Color.WHITE }
    return Bitmap.createBitmap(px, size, size, Bitmap.Config.ARGB_8888)
}
