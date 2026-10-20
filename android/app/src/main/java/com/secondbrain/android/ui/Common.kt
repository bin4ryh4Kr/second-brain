package com.secondbrain.android.ui

import androidx.compose.foundation.layout.size
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.secondbrain.android.data.NoteSummary
import java.text.DateFormat
import java.util.Date

/** The common load state of a screen backed by one API call. */
sealed interface Load<out T> {
    data object Loading : Load<Nothing>
    data class Ok<T>(val value: T) : Load<T>
    data class Failed(val message: String) : Load<Nothing>
}

fun Throwable.friendly(): String = when (this) {
    is java.net.ConnectException -> "Can't reach the brain server — is it running, and is your VPN (NetBird/Tailscale) connected?"
    is java.net.SocketTimeoutException -> "The brain server timed out"
    is java.net.UnknownHostException -> "Unknown host: $message"
    else -> message ?: toString()
}

@Composable
fun LoadingBox() = Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }

@Composable
fun ErrorBox(message: String, onRetry: () -> Unit) = Box(Modifier.fillMaxSize().padding(32.dp), contentAlignment = Alignment.Center) {
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Text(message, textAlign = TextAlign.Center, color = MaterialTheme.colorScheme.error)
        Button(onClick = onRetry) { Text("Retry") }
    }
}

@Composable
fun SectionHeader(title: String, modifier: Modifier = Modifier) =
    HudLabel(title, Neon.Cyan, modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 20.dp, bottom = 4.dp))

@Composable
fun NoteRow(note: NoteSummary, onOpen: (String) -> Unit) {
    val c = Neon.accentFor(folderOf(note.path))
    androidx.compose.foundation.layout.Row(
        Modifier.fillMaxWidth().clickable { onOpen(note.path) }.padding(horizontal = 16.dp, vertical = 10.dp),
    ) {
        androidx.compose.foundation.layout.Box(Modifier.padding(top = 2.dp).size(3.dp, 36.dp).background(c))
        Column(Modifier.padding(start = 12.dp)) {
            Text(note.title.ifEmpty { note.path }, maxLines = 2, overflow = TextOverflow.Ellipsis,
                color = Neon.Text, style = MaterialTheme.typography.bodyLarge)
            Text(listOfNotNull(folderOf(note.path), relativeTime(note.modified)).joinToString(" · "),
                style = MaterialTheme.typography.bodySmall, color = Neon.Dim)
        }
    }
}

fun folderOf(path: String): String? = path.substringBeforeLast('/', "").ifEmpty { null }

/** Unix seconds → "5m ago", "3h ago", "2d ago" or a date. */
fun relativeTime(unix: Long): String? {
    if (unix <= 0) return null
    val secs = System.currentTimeMillis() / 1000 - unix
    return when {
        secs < 0 -> "in ${duration(-secs)}"
        secs < 60 -> "just now"
        secs < 7 * 86400 -> "${duration(secs)} ago"
        else -> DateFormat.getDateInstance(DateFormat.MEDIUM).format(Date(unix * 1000))
    }
}

private fun duration(secs: Long) = when {
    secs < 3600 -> "${maxOf(1, secs / 60)}m"
    secs < 86400 -> "${secs / 3600}h"
    else -> "${secs / 86400}d"
}

private val wikilink = Regex("""\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]+))?]]""")

/** "[[Note|alias]]" → "alias", "[[Note]]" → "Note", for plain-text display. */
fun plainLinks(s: String): String = wikilink.replace(s) { m -> m.groupValues[2].ifEmpty { m.groupValues[1] }.trim() }
