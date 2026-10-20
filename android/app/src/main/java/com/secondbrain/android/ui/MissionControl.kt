package com.secondbrain.android.ui

import androidx.compose.foundation.clickable
import androidx.compose.ui.unit.sp
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.Psychology
import androidx.compose.foundation.shape.CutCornerShape
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import com.secondbrain.android.brain
import com.secondbrain.android.data.BrainApi
import com.secondbrain.android.data.Dashboard
import com.secondbrain.android.data.NoteSummary
import com.secondbrain.android.data.Run
import com.secondbrain.android.data.Task
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch

class DashboardViewModel(
    private val api: BrainApi,
    config: kotlinx.coroutines.flow.StateFlow<com.secondbrain.android.data.ServerConfig>,
    tick: kotlinx.coroutines.flow.StateFlow<Int>,
) : ViewModel() {
    val state = MutableStateFlow<Load<Dashboard>>(Load.Loading)
    val refreshing = MutableStateFlow(false)
    val message = MutableStateFlow<String?>(null)

    // Load now, and again whenever the server URL or token is changed in
    // Settings (on first launch the screen exists before Settings is filled).
    init {
        viewModelScope.launch { config.collect { refresh() } }
        // Live updates: reload when the server reports a change.
        viewModelScope.launch { tick.collect { if (state.value is Load.Ok) refresh() } }
    }

    fun refresh() = viewModelScope.launch {
        refreshing.value = state.value is Load.Ok
        state.value = runCatching { api.dashboard() }.fold({ Load.Ok(it) }, { Load.Failed(it.friendly()) })
        refreshing.value = false
    }

    /** Optimistically drops the task, then ticks it on the server; restores it on failure. */
    fun complete(task: Task) = viewModelScope.launch {
        val before = (state.value as? Load.Ok)?.value ?: return@launch
        state.value = Load.Ok(before.copy(tasks = before.tasks - task))
        runCatching { api.completeTask(task) }.onFailure {
            state.value = Load.Ok(before)
            message.value = "Couldn't complete task: ${it.friendly()}"
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MissionControlScreen(onOpen: (String) -> Unit, onSettings: () -> Unit, onGo: (String) -> Unit = {}) {
    val app = LocalContext.current.brain
    val api = app.api
    val vm: DashboardViewModel = viewModel { DashboardViewModel(api, app.settings.config, app.live.tick) }
    val state by vm.state.collectAsStateWithLifecycle()
    val refreshing by vm.refreshing.collectAsStateWithLifecycle()
    val message by vm.message.collectAsStateWithLifecycle()
    var capturing by remember { mutableStateOf(false) }
    val snackbar = remember { SnackbarHostState() }

    androidx.compose.runtime.LaunchedEffect(message) {
        message?.let { snackbar.showSnackbar(it); vm.message.value = null }
    }

    Scaffold(
        containerColor = androidx.compose.ui.graphics.Color.Transparent,
        topBar = {
            TopAppBar(
                colors = neonBarColors(),
                title = {
                    Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                        IconTile(Icons.Outlined.Psychology, Neon.Cyan, 30.dp)
                        Column(Modifier.padding(start = 10.dp)) {
                            Text("SECOND//BRAIN", fontFamily = Neon.Mono, fontWeight = FontWeight.Black,
                                fontSize = 16.sp, letterSpacing = 1.sp, color = Neon.Text)
                            Text("command center", fontFamily = Neon.Mono, fontSize = 10.sp, color = Neon.Dim)
                        }
                    }
                },
                actions = { IconButton(onClick = onSettings) { Icon(Icons.Outlined.Settings, "Settings") } },
            )
        },
        floatingActionButton = {
            ExtendedFloatingActionButton(
                onClick = { capturing = true },
                icon = { Icon(Icons.Outlined.Add, null) },
                text = { Text("CAPTURE", style = MaterialTheme.typography.labelLarge) },
                containerColor = Neon.Lime, contentColor = Neon.Void,
                shape = chamfer(10.dp),
                modifier = Modifier.glow(Neon.Lime, 14.dp, chamfer(10.dp)),
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(Modifier.padding(padding)) {
            when (val s = state) {
                Load.Loading -> LoadingBox()
                is Load.Failed -> ErrorBox(s.message) { vm.refresh() }
                is Load.Ok -> PullToRefreshBox(refreshing, onRefresh = { vm.refresh() }, Modifier.fillMaxSize()) {
                    DashboardList(s.value, onOpen, onComplete = { vm.complete(it) }, onGo = onGo, onCapture = { capturing = true })
                }
            }
        }
    }

    if (capturing) {
        CaptureDialog(
            initial = "",
            source = "android",
            onDismiss = { capturing = false },
            onSaved = { note ->
                capturing = false
                vm.message.value = "Captured to ${note.path}"
                vm.refresh()
            },
        )
    }
}

@Composable
private fun DashboardList(d: Dashboard, onOpen: (String) -> Unit, onComplete: (Task) -> Unit, onGo: (String) -> Unit, onCapture: () -> Unit) {
    LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp)) {
        item { Hero(d, onGo, onCapture) }
        if (!d.ai.ok) item {
            Column(Modifier.fillMaxWidth().neonPanel(Neon.Amber).padding(14.dp)) {
                Text("LOCAL AI OFFLINE", color = Neon.Amber, style = MaterialTheme.typography.labelLarge)
                Text(d.ai.error.ifBlank { "Ollama unreachable" } + " — search falls back to keywords",
                    style = MaterialTheme.typography.bodySmall, color = Neon.Dim)
            }
        }
        item { StatsGrid(d) }
        if (d.tasks.isNotEmpty()) item {
            Section("Open tasks", Neon.Amber) {
                d.tasks.take(10).forEach { task ->
                    Row(Modifier.fillMaxWidth().clickable { onOpen(task.path) }.padding(vertical = 2.dp),
                        verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                        Checkbox(checked = false, onCheckedChange = { onComplete(task) },
                            colors = androidx.compose.material3.CheckboxDefaults.colors(uncheckedColor = Neon.Amber, checkedColor = Neon.Lime))
                        Column(Modifier.weight(1f)) {
                            Text(plainLinks(task.text), color = Neon.Text, style = MaterialTheme.typography.bodyMedium)
                            Text(task.title, style = MaterialTheme.typography.bodySmall, color = Neon.Dim)
                        }
                    }
                }
            }
        }
        noteSection("Research feed", Neon.Cyan, d.feed, onOpen)
        noteSection("Ideas", Neon.Amber, d.ideas, onOpen)
        if (d.runs.isNotEmpty()) item {
            Section("Agent activity", Neon.Violet) { d.runs.take(5).forEach { RunRow(it, onOpen) } }
        }
        noteSection("Reports", Neon.Magenta, d.reports, onOpen)
        noteSection("Inbox", Neon.Lime, d.inbox, onOpen)
        item { androidx.compose.foundation.layout.Spacer(Modifier.padding(40.dp)) }
    }
}

@Composable
private fun Hero(d: Dashboard, onGo: (String) -> Unit, onCapture: () -> Unit) {
    var now by remember { mutableStateOf(java.util.Date()) }
    androidx.compose.runtime.LaunchedEffect(Unit) {
        while (true) { kotlinx.coroutines.delay(1000); now = java.util.Date() }
    }
    Column(Modifier.fillMaxWidth().neonPanel(Neon.Cyan, 18.dp).padding(18.dp)) {
        Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
            HudLabel(d.greeting.ifBlank { "Online" }, Neon.Cyan, Modifier.weight(1f))
            Text(java.text.SimpleDateFormat("HH:mm:ss", java.util.Locale.getDefault()).format(now),
                fontFamily = Neon.Mono, fontWeight = FontWeight.Bold, fontSize = 16.sp, color = Neon.Text)
        }
        Text("COMMAND CENTER", style = MaterialTheme.typography.headlineMedium.copy(
            brush = androidx.compose.ui.graphics.Brush.horizontalGradient(listOf(Neon.Text, Neon.Cyan)),
            shadow = androidx.compose.ui.graphics.Shadow(Neon.Cyan.copy(alpha = 0.7f), blurRadius = 18f),
        ), modifier = Modifier.padding(top = 6.dp))
        Text("Capture, research and act — one shared memory.", color = Neon.Dim,
            style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 2.dp, bottom = 14.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            ActionChip("Chat", Icons.Outlined.Forum, Neon.Magenta, Modifier.weight(1f)) { onGo("chat") }
            ActionChip("Search", Icons.Outlined.Search, Neon.Lime, Modifier.weight(1f)) { onGo("search") }
            ActionChip("Agents", Icons.Outlined.Memory, Neon.Violet, Modifier.weight(1f)) { onGo("agents") }
        }
    }
}

@Composable
private fun ActionChip(label: String, icon: androidx.compose.ui.graphics.vector.ImageVector, color: androidx.compose.ui.graphics.Color,
                       modifier: Modifier = Modifier, onClick: () -> Unit) {
    Row(
        modifier.glow(color, 8.dp, chamfer(8.dp)).background(color, chamfer(8.dp)).clickable(onClick = onClick)
            .padding(vertical = 11.dp),
        horizontalArrangement = Arrangement.Center, verticalAlignment = androidx.compose.ui.Alignment.CenterVertically,
    ) {
        Icon(icon, null, tint = Neon.Void, modifier = Modifier.size(16.dp))
        Text(" " + label.uppercase(), color = Neon.Void, style = MaterialTheme.typography.labelLarge)
    }
}

@Composable
private fun Section(title: String, color: androidx.compose.ui.graphics.Color, content: @Composable () -> Unit) {
    Column(Modifier.fillMaxWidth().neonPanel(color).padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        HudLabel(title, Neon.Text)
        content()
    }
}

private fun LazyListScope.noteSection(title: String, color: androidx.compose.ui.graphics.Color, notes: List<NoteSummary>, onOpen: (String) -> Unit) {
    if (notes.isEmpty()) return
    item(key = "section:$title") {
        Section(title, color) {
            notes.take(6).forEach { n ->
                Row(Modifier.fillMaxWidth().clickable { onOpen(n.path) }.padding(vertical = 7.dp),
                    verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                    Box(Modifier.size(5.dp).background(color))
                    Text(n.title.ifEmpty { n.path }, color = Neon.Text, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f).padding(start = 10.dp))
                    Text(relativeTime(n.modified).orEmpty(), style = MaterialTheme.typography.bodySmall, color = Neon.Faint)
                }
            }
        }
    }
}

@Composable
private fun StatsGrid(d: Dashboard) {
    val s = d.stats
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Stat("Notes", s.notes, "+${s.notesThisWeek} this week", Neon.Periwinkle, Modifier.weight(1f))
            Stat("Inbox", s.inbox, "to process", Neon.Lime, Modifier.weight(1f))
        }
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Stat("Researched", s.feedToday, "today", Neon.Cyan, Modifier.weight(1f))
            Stat("Idea sets", s.ideasThisWeek, "this week", Neon.Amber, Modifier.weight(1f))
        }
        if (s.pendingEmbeds > 0) Text("Indexing ${s.pendingEmbeds} notes into memory…",
            style = MaterialTheme.typography.bodySmall, color = Neon.Magenta)
    }
}

@Composable
private fun Stat(label: String, value: Int, caption: String, color: androidx.compose.ui.graphics.Color, modifier: Modifier) =
    Column(modifier.neonPanel(color, 10.dp).padding(14.dp)) {
        Text(label.uppercase(), style = MaterialTheme.typography.labelMedium, color = Neon.Dim)
        Text(value.toString(), fontFamily = Neon.Mono, fontWeight = FontWeight.Bold, fontSize = 30.sp, color = color,
            style = androidx.compose.ui.text.TextStyle(shadow = androidx.compose.ui.graphics.Shadow(color.copy(alpha = 0.8f), blurRadius = 16f)))
        Text(caption, style = MaterialTheme.typography.bodySmall, color = Neon.Faint)
    }

@Composable
fun RunRow(run: Run, onOpen: (String) -> Unit) {
    val color = when (run.status) {
        "error" -> Neon.Red
        "running" -> Neon.Cyan
        "queued" -> Neon.Amber
        else -> Neon.Lime
    }
    Row(Modifier.fillMaxWidth().clickable { run.outputs.firstOrNull()?.let(onOpen) }.padding(vertical = 6.dp),
        verticalAlignment = androidx.compose.ui.Alignment.Top) {
        Box(Modifier.padding(top = 5.dp).size(7.dp).glow(color, 4.dp, CutCornerShape(50)).background(color, CutCornerShape(50)))
        Column(Modifier.weight(1f).padding(start = 10.dp)) {
            Row {
                Text(run.agent.removePrefix("agents/").removeSuffix(".md").uppercase(), fontFamily = Neon.Mono,
                    fontWeight = FontWeight.Bold, fontSize = 12.sp, color = Neon.Text)
                Text("  " + run.status.uppercase(), fontFamily = Neon.Mono, fontSize = 10.sp, color = color)
            }
            Text(run.message.ifBlank { "working…" }, maxLines = 2, overflow = TextOverflow.Ellipsis,
                style = MaterialTheme.typography.bodySmall, color = Neon.Dim)
        }
        Text(relativeTime(run.started).orEmpty(), style = MaterialTheme.typography.bodySmall, color = Neon.Faint)
    }
}
