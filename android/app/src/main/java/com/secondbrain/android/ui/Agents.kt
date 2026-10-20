package com.secondbrain.android.ui

import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.Lightbulb
import androidx.compose.material.icons.outlined.Sensors
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.clickable
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Card
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.secondbrain.android.brain
import com.secondbrain.android.data.Agent
import com.secondbrain.android.data.Run
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AgentsScreen(onOpen: (String) -> Unit) {
    val api = LocalContext.current.brain.api
    val live by LocalContext.current.brain.live.tick.collectAsState()
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    var agents by remember { mutableStateOf<Load<List<Agent>>>(Load.Loading) }
    var runs by remember { mutableStateOf<List<Run>>(emptyList()) }
    var refreshing by remember { mutableStateOf(false) }
    var reload by remember { mutableStateOf(0) }

    LaunchedEffect(reload, live) {
        agents = runCatching { api.agents() }.fold({ Load.Ok(it) }, { Load.Failed(it.friendly()) })
        runs = runCatching { api.runs(limit = 20) }.getOrDefault(runs)
        refreshing = false
    }
    // While anything is running, poll so the card flips back when it finishes.
    val anyRunning = (agents as? Load.Ok)?.value?.any { it.running || it.queued } == true
    LaunchedEffect(anyRunning, reload) {
        if (anyRunning) { delay(3000); reload++ }
    }

    fun run(a: Agent) = scope.launch {
        runCatching { api.runAgent(a.name) }
            .onSuccess { snackbar.showSnackbar("${a.name} started"); reload++ }
            .onFailure { snackbar.showSnackbar(it.friendly()) }
    }

    Scaffold(containerColor = androidx.compose.ui.graphics.Color.Transparent, topBar = { TopAppBar(colors = neonBarColors(), title = { Text("AGENTS") }) }, snackbarHost = { SnackbarHost(snackbar) }) { padding ->
        Column(Modifier.padding(padding)) {
            when (val s = agents) {
                Load.Loading -> LoadingBox()
                is Load.Failed -> ErrorBox(s.message) { agents = Load.Loading; reload++ }
                is Load.Ok -> PullToRefreshBox(refreshing, onRefresh = { refreshing = true; reload++ }, Modifier.fillMaxSize()) {
                    LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        if (s.value.isEmpty()) item { Text("No agents yet. Add a note to agents/ on the server.") }
                        items(s.value, key = { it.path }) { AgentCard(it, onRun = { run(it) }, onOpen = onOpen) }
                        if (runs.isNotEmpty()) {
                            item {
                                Column(Modifier.fillMaxWidth().neonPanel(Neon.Violet).padding(14.dp)) {
                                    HudLabel("Recent runs", Neon.Text)
                                    runs.take(8).forEach { RunRow(it, onOpen) }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun AgentCard(a: Agent, onRun: () -> Unit, onOpen: (String) -> Unit) {
    val color = if (a.error.isNotBlank()) Neon.Red else when (a.kind) { "research" -> Neon.Cyan; "muse" -> Neon.Amber; else -> Neon.Magenta }
    val icon = when (a.kind) {
        "research" -> androidx.compose.material.icons.Icons.Outlined.Sensors
        "muse" -> androidx.compose.material.icons.Icons.Outlined.Lightbulb
        else -> androidx.compose.material.icons.Icons.Outlined.AutoAwesome
    }
    Column(Modifier.fillMaxWidth().neonPanel(color).clickable { onOpen(a.path) }.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconTile(icon, color, 40.dp)
            Column(Modifier.weight(1f).padding(start = 12.dp)) {
                Text(a.name.uppercase(), style = MaterialTheme.typography.titleMedium, fontWeight = androidx.compose.ui.text.font.FontWeight.Black, color = Neon.Text)
                Text(
                    listOf(a.kind.uppercase(), if (a.enabled) "every ${a.every}" else "PAUSED").filter { it.isNotBlank() }.joinToString(" · "),
                    style = MaterialTheme.typography.bodySmall, color = color,
                )
            }
            if (a.running) CircularProgressIndicator(Modifier.size(26.dp), strokeWidth = 2.dp, color = Neon.Lime)
            else if (a.queued) Text("QUEUED", color = Neon.Amber, style = MaterialTheme.typography.labelLarge)
            else Box(Modifier.glow(color, 8.dp).background(color, chamfer(7.dp))
                .clickable(enabled = a.error.isEmpty(), onClick = onRun).padding(horizontal = 14.dp, vertical = 9.dp)) {
                Text("▶ RUN", color = Neon.Void, style = MaterialTheme.typography.labelLarge)
            }
        }
        val times = listOfNotNull(
            relativeTime(a.lastRun)?.let { "last $it" },
            if (a.enabled) relativeTime(a.nextRun)?.let { "next $it" } else null,
            a.output.takeIf { it.isNotBlank() }?.let { "→ $it/" },
        )
        if (times.isNotEmpty()) Text(times.joinToString("  ·  "), style = MaterialTheme.typography.bodySmall, color = Neon.Dim)
        if (a.error.isNotBlank()) Text(a.error, color = Neon.Red, style = MaterialTheme.typography.bodySmall)
    }
}
