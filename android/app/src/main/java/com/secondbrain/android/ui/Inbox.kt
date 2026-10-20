package com.secondbrain.android.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.secondbrain.android.brain
import com.secondbrain.android.data.InboxItem
import com.secondbrain.android.data.InboxResponse
import com.secondbrain.android.data.Suggestion
import kotlinx.coroutines.launch

/**
 * Captures waiting to be sorted. The server's AI suggests a folder and tags
 * for each one; "File" accepts it with one tap, or it can be changed first.
 */
@OptIn(ExperimentalMaterial3Api::class, androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
fun InboxScreen(onOpen: (String) -> Unit) {
    val app = LocalContext.current.brain
    val live by app.live.tick.collectAsState()
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    var state by remember { mutableStateOf<Load<InboxResponse>>(Load.Loading) }
    var refreshing by remember { mutableStateOf(false) }
    var reload by remember { mutableStateOf(0) }
    var editing by remember { mutableStateOf<InboxItem?>(null) }

    LaunchedEffect(reload, live) {
        state = runCatching { app.api.inbox() }.fold({ Load.Ok(it) }, { Load.Failed(it.friendly()) })
        refreshing = false
    }

    fun file(it: InboxItem, s: Suggestion) = scope.launch {
        val before = state
        (state as? Load.Ok)?.let { ok -> state = Load.Ok(ok.value.copy(items = ok.value.items - it)) }
        runCatching { app.api.fileNote(it.path, s) }
            .onSuccess { snackbar.showSnackbar("Filed in ${s.folder}") }
            .onFailure { e -> state = before; snackbar.showSnackbar(e.friendly()) }
    }

    Scaffold(
        containerColor = androidx.compose.ui.graphics.Color.Transparent,
        snackbarHost = { SnackbarHost(snackbar) },
        topBar = {
            TopAppBar(colors = neonBarColors(), title = { Text("INBOX") }, actions = {
                val waiting = (state as? Load.Ok)?.value?.items?.count { it.suggestion == null && !it.pending } ?: 0
                if (waiting > 0) IconButton(onClick = {
                    scope.launch { runCatching { app.api.suggestAll() }; snackbar.showSnackbar("Thinking about $waiting note(s)…") }
                }) { Icon(Icons.Outlined.AutoAwesome, "Suggest folders") }
            })
        },
    ) { padding ->
        when (val s = state) {
            Load.Loading -> LoadingBox()
            is Load.Failed -> ErrorBox(s.message) { reload++ }
            is Load.Ok -> PullToRefreshBox(refreshing, onRefresh = { refreshing = true; reload++ }, Modifier.padding(padding).fillMaxSize()) {
                if (s.value.items.isEmpty()) {
                    Column(Modifier.fillMaxSize().padding(32.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
                        Text("Inbox zero", style = MaterialTheme.typography.headlineSmall, color = Neon.Lime)
                        Text("Everything is sorted.", color = Neon.Dim)
                    }
                }
                LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    items(s.value.items, key = { it.path }) { it ->
                        Column(Modifier.fillMaxWidth().neonPanel(if (it.suggestion == null) Neon.Amber else Neon.Lime).padding(14.dp)) {
                            Row(Modifier.clickable { onOpen(it.path) }, verticalAlignment = Alignment.CenterVertically) {
                                Text(it.title, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium, color = Neon.Text,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                                relativeTime(it.modified)?.let { t -> Text(t, style = MaterialTheme.typography.labelSmall, color = Neon.Faint) }
                            }
                            if (it.preview.isNotBlank()) Text(it.preview, color = Neon.Dim, maxLines = 2, overflow = TextOverflow.Ellipsis,
                                style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(top = 4.dp))
                            Spacer(Modifier.width(8.dp))
                            val sug = it.suggestion
                            FlowRow(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.Center) {
                                if (sug != null) {
                                    Button(onClick = { file(it, sug) }) {
                                        Icon(Icons.Outlined.Folder, null, Modifier.size(16.dp)); Spacer(Modifier.width(6.dp)); Text("File in ${sug.folder}")
                                    }
                                    sug.tags.forEach { t -> AssistChip(onClick = {}, label = { Text("#$t") }) }
                                } else {
                                    CircularProgressIndicator(Modifier.size(18.dp).align(Alignment.CenterVertically), strokeWidth = 2.dp)
                                    Text(if (it.pending) "Reading attachments…" else "Waiting for a suggestion", color = Neon.Amber,
                                        style = MaterialTheme.typography.labelMedium, modifier = Modifier.align(Alignment.CenterVertically))
                                }
                                TextButton(onClick = { editing = it }) { Text(if (sug == null) "File…" else "Change") }
                            }
                        }
                    }
                }
            }
        }
    }

    editing?.let { it ->
        val folders = (state as? Load.Ok)?.value?.folders.orEmpty()
        var folder by remember(it) { mutableStateOf(it.suggestion?.folder.orEmpty()) }
        var tags by remember(it) { mutableStateOf(it.suggestion?.tags.orEmpty().joinToString(", ")) }
        var title by remember(it) { mutableStateOf(it.suggestion?.title?.ifBlank { null } ?: it.title) }
        AlertDialog(
            onDismissRequest = { editing = null },
            title = { Text("File note") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(folder, { folder = it }, label = { Text("Folder") }, singleLine = true)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        folders.take(10).forEach { f -> AssistChip(onClick = { folder = f }, label = { Text(f) }) }
                    }
                    OutlinedTextField(tags, { tags = it }, label = { Text("Tags (comma separated)") }, singleLine = true)
                    OutlinedTextField(title, { title = it }, label = { Text("Title") }, singleLine = true)
                }
            },
            confirmButton = {
                TextButton(enabled = folder.isNotBlank(), onClick = {
                    file(it, Suggestion(folder.trim(), tags.split(',').map { t -> t.trim() }.filter { t -> t.isNotEmpty() }, title.trim()))
                    editing = null
                }) { Text("File") }
            },
            dismissButton = { TextButton(onClick = { editing = null }) { Text("Cancel") } },
        )
    }
}
