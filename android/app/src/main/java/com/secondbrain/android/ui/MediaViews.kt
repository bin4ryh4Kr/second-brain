package com.secondbrain.android.ui

import android.graphics.Bitmap
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.GraphicEq
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material.icons.outlined.Stop
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.secondbrain.android.brain
import com.secondbrain.android.data.Attachment
import com.secondbrain.android.media.Media
import com.secondbrain.android.media.Player

private val imageExts = setOf("jpg", "jpeg", "png", "webp", "gif", "heic")

/** A pending attachment in a composer, with a remove button. */
@Composable
fun AttachmentChip(a: Attachment, onRemove: () -> Unit) {
    val thumb = remember(a) { if (a.isImage) Media.decodeBase64(a.data) else null }
    Row(
        Modifier.background(Neon.Void, chamfer(5.dp)).border(1.dp, Neon.Line, chamfer(5.dp)).padding(4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (thumb != null) {
            Image(thumb.asImageBitmap(), null, Modifier.size(34.dp), contentScale = ContentScale.Crop)
        } else {
            Icon(Icons.Outlined.GraphicEq, null, tint = Neon.Lime, modifier = Modifier.size(34.dp).padding(6.dp))
        }
        Text(a.name, color = Neon.Text, fontFamily = Neon.Mono, style = MaterialTheme.typography.labelSmall,
            maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = 120.dp))
        Icon(Icons.Outlined.Close, "Remove", tint = Neon.Dim, modifier = Modifier.size(20.dp).clickable(onClick = onRemove))
    }
}

/** An image or recording stored in the vault, fetched with the API token. */
@Composable
fun VaultAttachment(path: String) {
    val context = LocalContext.current
    val api = context.brain.api
    val ext = path.substringAfterLast('.', "").lowercase()
    var bytes by remember(path) { mutableStateOf<ByteArray?>(null) }
    var bitmap by remember(path) { mutableStateOf<Bitmap?>(null) }
    var failed by remember(path) { mutableStateOf(false) }
    LaunchedEffect(path) {
        runCatching { api.file(path) }
            .onSuccess { b -> bytes = b; if (ext in imageExts) bitmap = Media.decode(b) ?: run { failed = true; null } }
            .onFailure { failed = true }
    }
    if (ext in imageExts) {
        val bmp = bitmap
        if (bmp != null) {
            Image(bmp.asImageBitmap(), path.substringAfterLast('/'),
                Modifier.fillMaxWidth().heightIn(max = 360.dp).border(1.dp, Neon.Line, chamfer(6.dp)),
                contentScale = ContentScale.Fit, alignment = Alignment.CenterStart)
        } else {
            Text(if (failed) "Missing image: $path" else "Loading image…", color = Neon.Dim, fontFamily = Neon.Mono,
                style = MaterialTheme.typography.labelSmall)
        }
        return
    }
    val player = remember { Player(context) }
    var playing by remember { mutableStateOf(false) }
    DisposableEffect(Unit) { onDispose { player.stop() } }
    Row(
        Modifier.border(1.dp, Neon.Lime.copy(alpha = 0.5f), chamfer(6.dp))
            .clickable(enabled = bytes != null) {
                if (playing) { player.stop(); playing = false }
                else bytes?.let { b ->
                    runCatching { player.play(b, ext) { playing = false } }.onSuccess { playing = true }.onFailure { failed = true }
                }
            }
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(if (playing) Icons.Outlined.Stop else Icons.Outlined.PlayArrow, if (playing) "Stop" else "Play", tint = Neon.Lime)
        Box(Modifier.padding(start = 8.dp)) {
            Text(if (failed) "Can't play ${path.substringAfterLast('/')}" else path.substringAfterLast('/'),
                color = Neon.Text, fontFamily = Neon.Mono, style = MaterialTheme.typography.labelSmall)
        }
    }
}
