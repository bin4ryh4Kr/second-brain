package com.secondbrain.android.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.AssistChip
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.secondbrain.android.brain
import com.secondbrain.android.data.NoteResponse
import com.secondbrain.android.data.NoteSummary
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NotesScreen(onOpen: (String) -> Unit, onSettings: () -> Unit, onSearch: () -> Unit = {}) {
    val api = LocalContext.current.brain.api
    val live by LocalContext.current.brain.live.tick.collectAsState()
    var notes by remember { mutableStateOf<Load<List<NoteSummary>>>(Load.Loading) }
    var folder by rememberSaveable { mutableStateOf("") }
    var refreshing by remember { mutableStateOf(false) }
    var reload by remember { mutableStateOf(0) }

    LaunchedEffect(reload, live) {
        notes = runCatching { api.notes() }.fold({ Load.Ok(it) }, { Load.Failed(it.friendly()) })
        refreshing = false
    }

    Scaffold(containerColor = androidx.compose.ui.graphics.Color.Transparent, topBar = {
        TopAppBar(
            colors = neonBarColors(),
            title = { Text("NOTES") },
            actions = {
                IconButton(onClick = onSearch) { Icon(Icons.Outlined.Search, "Search") }
                IconButton(onClick = onSettings) { Icon(Icons.Outlined.Settings, "Settings") }
            },
        )
    }) { padding ->
        Column(Modifier.padding(padding)) {
            when (val s = notes) {
                Load.Loading -> LoadingBox()
                is Load.Failed -> ErrorBox(s.message) { notes = Load.Loading; reload++ }
                is Load.Ok -> {
                    // Filter client-side: one fetch gives every folder's counts and instant switching.
                    val folders = s.value.mapNotNull { folderOf(it.path)?.substringBefore('/') }
                        .groupingBy { it }.eachCount().toSortedMap()
                    Row(
                        Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        FilterChip(folder == "", { folder = "" }, { Text("All ${s.value.size}") })
                        folders.forEach { (f, n) -> FilterChip(folder == f, { folder = f }, { Text("$f $n") }) }
                    }
                    val shown = if (folder.isEmpty()) s.value else s.value.filter { it.path.startsWith("$folder/") }
                    PullToRefreshBox(refreshing, onRefresh = { refreshing = true; reload++ }, Modifier.fillMaxSize()) {
                        LazyColumn(Modifier.fillMaxSize()) {
                            items(shown, key = { it.path }) { NoteRow(it, onOpen) }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NoteScreen(path: String, onOpen: (String) -> Unit, onBack: () -> Unit) {
    val api = LocalContext.current.brain.api
    val live by LocalContext.current.brain.live.tick.collectAsState()
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    var state by remember(path) { mutableStateOf<Load<NoteResponse>>(Load.Loading) }
    var reload by remember { mutableStateOf(0) }

    LaunchedEffect(path, reload, live) {
        state = runCatching { api.note(path) }.fold({ Load.Ok(it) }, { Load.Failed(it.friendly()) })
    }

    val followLink: (String) -> Unit = { name ->
        scope.launch {
            runCatching { api.resolve(name) }
                .onSuccess { if (it != null) onOpen(it) else snackbar.showSnackbar("No note named “$name” yet") }
                .onFailure { snackbar.showSnackbar(it.friendly()) }
        }
    }

    Scaffold(
        containerColor = androidx.compose.ui.graphics.Color.Transparent,
        topBar = {
            TopAppBar(
                colors = neonBarColors(),
                title = {
                    Text(
                        (state as? Load.Ok)?.value?.note?.title?.ifEmpty { null } ?: path.substringAfterLast('/'),
                        maxLines = 1, overflow = TextOverflow.Ellipsis,
                    )
                },
                navigationIcon = { IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Back") } },
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(Modifier.padding(padding)) {
            when (val s = state) {
                Load.Loading -> LoadingBox()
                is Load.Failed -> ErrorBox(s.message) { state = Load.Loading; reload++ }
                is Load.Ok -> NoteBody(s.value, followLink, onOpen)
            }
        }
    }
}

@Composable
private fun NoteBody(r: NoteResponse, onWikiLink: (String) -> Unit, onOpen: (String) -> Unit) {
    val note = r.note
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp)) {
        Text(note.path, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (note.tags.isNotEmpty()) Row(
            Modifier.horizontalScroll(rememberScrollState()).padding(top = 4.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) { note.tags.forEach { AssistChip(onClick = {}, label = { Text("#$it") }) } }
        MarkdownText(note.body, onWikiLink, Modifier.padding(top = 12.dp))
        if (r.backlinks.isNotEmpty()) {
            HorizontalDivider(Modifier.padding(top = 24.dp))
            SectionHeader("Linked from ${r.backlinks.size}", Modifier.padding(start = 0.dp))
            r.backlinks.forEach { NoteRow(it, onOpen) }
        }
    }
}
