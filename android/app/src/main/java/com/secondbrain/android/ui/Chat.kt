package com.secondbrain.android.ui

import androidx.compose.material.icons.outlined.Psychology
import androidx.compose.ui.draw.drawBehind
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.border
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.DeleteSweep
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.Stop
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import com.secondbrain.android.brain
import com.secondbrain.android.data.BrainApi
import com.secondbrain.android.data.ChatMessage
import com.secondbrain.android.data.ChatSource
import com.secondbrain.android.data.Attachment
import com.secondbrain.android.media.Media
import com.secondbrain.android.media.Speaker
import com.secondbrain.android.voice.rememberVoiceInput
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.outlined.AddPhotoAlternate
import androidx.compose.material.icons.outlined.VolumeOff
import androidx.compose.material.icons.outlined.VolumeUp
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class ChatTurn(
    val role: String,
    val content: String,
    val sources: List<ChatSource> = emptyList(),
    val error: Boolean = false,
    val images: List<String> = emptyList(), // base64 JPEG
)

class ChatViewModel(private val api: BrainApi, private val speaker: Speaker, private val speak: () -> Boolean) : ViewModel() {
    val turns = MutableStateFlow<List<ChatTurn>>(emptyList())
    val input = MutableStateFlow("")
    val save = MutableStateFlow(false)
    val streaming = MutableStateFlow(false)
    val notice = MutableStateFlow<String?>(null)
    /** Photos waiting to go out with the next question. */
    val images = MutableStateFlow<List<Attachment>>(emptyList())
    private var job: Job? = null

    fun send() {
        val q = input.value.trim()
        val imgs = images.value.map { it.data }
        if ((q.isEmpty() && imgs.isEmpty()) || streaming.value) return
        input.value = ""
        images.value = emptyList()
        speaker.stop()
        val history = turns.value.filterNot { it.error }.map { ChatMessage(it.role, it.content, it.images) } +
            ChatMessage("user", q, imgs)
        turns.update { it + ChatTurn("user", q, images = imgs) + ChatTurn("assistant", "") }
        streaming.value = true
        job = viewModelScope.launch {
            try {
                api.chat(history, save.value).collect { c ->
                    when {
                        c.error != null -> replaceLast { it.copy(content = c.error, error = true) }
                        c.done -> {
                            replaceLast { it.copy(content = c.answer.ifEmpty { it.content }, sources = c.sources) }
                            c.saved?.let { notice.value = "Saved to $it" }
                            if (speak()) speaker.speak(turns.value.last().content)
                        }
                        c.delta != null -> replaceLast { it.copy(content = it.content + c.delta) }
                    }
                }
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: Throwable) {
                replaceLast { it.copy(content = e.friendly(), error = true) }
            } finally {
                streaming.value = false
            }
        }
    }

    fun stop() { job?.cancel(); speaker.stop() }
    fun clear() { stop(); turns.value = emptyList(); images.value = emptyList() }

    private fun replaceLast(f: (ChatTurn) -> ChatTurn) = turns.update { it.dropLast(1) + f(it.last()) }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChatScreen(onOpen: (String) -> Unit) {
    val context = LocalContext.current
    val app = context.brain
    val vm: ChatViewModel = viewModel { ChatViewModel(app.api, app.speaker) { app.settings.speakAnswers } }
    var speak by remember { mutableStateOf(app.settings.speakAnswers) }
    val pending by vm.images.collectAsStateWithLifecycle()
    val turns by vm.turns.collectAsStateWithLifecycle()
    val input by vm.input.collectAsStateWithLifecycle()
    val save by vm.save.collectAsStateWithLifecycle()
    val streaming by vm.streaming.collectAsStateWithLifecycle()
    val notice by vm.notice.collectAsStateWithLifecycle()
    val list = rememberLazyListState()
    val snackbar = remember { SnackbarHostState() }
    val scope = rememberCoroutineScope()
    val voice = rememberVoiceInput(
        onResult = { vm.input.value = (vm.input.value + " " + it).trim() },
        onError = { scope.launch { snackbar.showSnackbar(it) } },
    )

    val pickPhoto = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(4)) { uris ->
        scope.launch {
            for (uri in uris.take(4 - pending.size)) {
                runCatching { Media.image(context, uri) }
                    .onSuccess { a -> vm.images.update { it + a } }
                    .onFailure { snackbar.showSnackbar("Couldn't read that photo: ${it.friendly()}") }
            }
        }
    }

    LaunchedEffect(turns.size, turns.lastOrNull()?.content?.length) {
        if (turns.isNotEmpty()) list.animateScrollToItem(turns.size - 1)
    }
    LaunchedEffect(notice) { notice?.let { snackbar.showSnackbar(it); vm.notice.value = null } }

    Scaffold(
        containerColor = androidx.compose.ui.graphics.Color.Transparent,
        topBar = {
            TopAppBar(
                colors = neonBarColors(),
                title = { Text("CHAT") },
                actions = {
                    IconButton(onClick = {
                        speak = !speak
                        app.settings.speakAnswers = speak
                        if (!speak) app.speaker.stop()
                    }) { Icon(if (speak) Icons.Outlined.VolumeUp else Icons.Outlined.VolumeOff, if (speak) "Stop reading answers aloud" else "Read answers aloud") }
                    IconButton(onClick = vm::clear, enabled = turns.isNotEmpty()) { Icon(Icons.Outlined.DeleteSweep, "New chat") }
                },
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            LazyColumn(
                Modifier.weight(1f).fillMaxWidth(),
                state = list,
                contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (turns.isEmpty()) item {
                    Column(Modifier.fillMaxWidth().neonPanel(Neon.Magenta, 16.dp).padding(18.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            IconTile(Icons.Outlined.Psychology, Neon.Magenta, 40.dp)
                            Column(Modifier.padding(start = 12.dp)) {
                                HudLabel("Neural link ready", Neon.Magenta)
                                Text("ASK YOUR BRAIN", style = MaterialTheme.typography.headlineSmall, color = Neon.Text)
                            }
                        }
                        Text("Answers come from your own notes via the local model on your server, with sources.",
                            color = Neon.Dim, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(vertical = 12.dp))
                        listOf("What did my research agents find this week?" to Neon.Cyan,
                            "Summarize my open tasks and what to do first" to Neon.Amber,
                            "What content should I make next?" to Neon.Lime).forEach { (q, c) ->
                            Row(Modifier.fillMaxWidth().padding(vertical = 3.dp)
                                .border(1.dp, c.copy(alpha = 0.35f), chamfer(6.dp))
                                .clickable { vm.input.value = q; vm.send() }.padding(12.dp),
                                verticalAlignment = Alignment.CenterVertically) {
                                Text("→ ", color = c, fontFamily = Neon.Mono)
                                Text(q, color = Neon.Text, style = MaterialTheme.typography.bodyMedium)
                            }
                        }
                    }
                }
                itemsIndexed(turns) { i, t -> Bubble(t, typing = streaming && i == turns.lastIndex, onOpen) }
            }
            Column(Modifier.background(Neon.Void.copy(alpha = 0.92f)).drawBehind {
                drawLine(Neon.Line, androidx.compose.ui.geometry.Offset(0f, 0f), androidx.compose.ui.geometry.Offset(size.width, 0f), 2f)
            }) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(start = 4.dp)) {
                    Checkbox(save, { vm.save.value = it },
                        colors = androidx.compose.material3.CheckboxDefaults.colors(checkedColor = Neon.Magenta, uncheckedColor = Neon.Faint))
                    Text("SAVE ANSWER AS NOTE", style = MaterialTheme.typography.labelSmall, color = Neon.Dim)
                }
                if (pending.isNotEmpty()) {
                    Row(Modifier.horizontalScroll(rememberScrollState()).padding(start = 12.dp, end = 12.dp, bottom = 8.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        pending.forEach { a -> AttachmentChip(a) { vm.images.update { list -> list - a } } }
                    }
                }
                Row(Modifier.padding(start = 12.dp, end = 12.dp, bottom = 10.dp), verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Box(Modifier.size(46.dp)
                        .background(Neon.Cyan.copy(alpha = 0.12f), chamfer(8.dp))
                        .border(1.dp, Neon.Cyan.copy(alpha = 0.6f), chamfer(8.dp))
                        .clickable(enabled = !streaming && pending.size < 4) {
                            pickPhoto.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                        },
                        contentAlignment = Alignment.Center) {
                        Icon(Icons.Outlined.AddPhotoAlternate, "Attach a photo", tint = Neon.Cyan)
                    }
                    Box(Modifier.size(46.dp)
                        .then(if (voice.listening) Modifier.glow(Neon.Red, 12.dp) else Modifier)
                        .background(if (voice.listening) Neon.Red else Neon.Magenta.copy(alpha = 0.12f), chamfer(8.dp))
                        .border(1.dp, if (voice.listening) Neon.Red else Neon.Magenta.copy(alpha = 0.6f), chamfer(8.dp))
                        .clickable { if (voice.listening) voice.stop() else voice.start() },
                        contentAlignment = Alignment.Center) {
                        Icon(Icons.Outlined.Mic, "Dictate", tint = if (voice.listening) Neon.Void else Neon.Magenta)
                    }
                    OutlinedTextField(
                        value = if (voice.listening && voice.partial.isNotEmpty()) voice.partial else input,
                        onValueChange = { vm.input.value = it },
                        placeholder = { Text(if (voice.listening) "Listening…" else "> ask anything", fontFamily = Neon.Mono) },
                        modifier = Modifier.weight(1f),
                        shape = chamfer(8.dp),
                        maxLines = 5,
                        colors = androidx.compose.material3.OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = Neon.Cyan, unfocusedBorderColor = Neon.Line,
                            focusedContainerColor = Neon.Void, unfocusedContainerColor = Neon.Void, cursorColor = Neon.Cyan),
                    )
                    val sendColor = if (streaming) Neon.Red else Neon.Cyan
                    Box(Modifier.size(46.dp).glow(sendColor, 8.dp).background(sendColor, chamfer(8.dp))
                        .clickable(enabled = streaming || input.isNotBlank() || pending.isNotEmpty()) { if (streaming) vm.stop() else vm.send() },
                        contentAlignment = Alignment.Center) {
                        if (streaming) Icon(Icons.Outlined.Stop, "Stop", tint = Neon.Void)
                        else Icon(Icons.AutoMirrored.Outlined.Send, "Send", tint = Neon.Void)
                    }
                }
            }
        }
    }
}

@Composable
private fun Bubble(t: ChatTurn, typing: Boolean, onOpen: (String) -> Unit) {
    val mine = t.role == "user"
    val accent = when { t.error -> Neon.Red; mine -> Neon.Cyan; else -> Neon.Magenta }
    val api = androidx.compose.ui.platform.LocalContext.current.brain.api
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    val body = Modifier.fillMaxWidth().let {
        if (mine) it.drawBehind { drawRect(accent.copy(alpha = 0.7f), size = androidx.compose.ui.geometry.Size(2.dp.toPx(), size.height)) }
            .padding(start = 12.dp, top = 4.dp, bottom = 4.dp)
        else it.neonPanel(accent, 12.dp).padding(14.dp)
    }
    Column(body) {
        Text(if (mine) "◆ YOU" else "◆ BRAIN", color = accent, fontFamily = Neon.Mono,
            style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(bottom = 6.dp))
        when {
            t.error -> Text(t.content, color = Neon.Red)
            mine -> Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (t.images.isNotEmpty()) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        t.images.forEach { b64 ->
                            val bmp = remember(b64) { Media.decodeBase64(b64) }
                            if (bmp != null) Image(bmp.asImageBitmap(), "Attached photo",
                                Modifier.size(110.dp).border(1.dp, Neon.Line, chamfer(5.dp)), contentScale = ContentScale.Crop)
                        }
                    }
                }
                if (t.content.isNotEmpty()) Text(t.content, color = Neon.Text, style = MaterialTheme.typography.bodyLarge)
            }
            t.content.isEmpty() && typing -> Text("thinking…", color = Neon.Dim, fontFamily = Neon.Mono)
            // Tapping a [[link]] in an answer opens that note.
            else -> MarkdownText(t.content, onWikiLink = { name -> scope.launch { api.resolve(name)?.let(onOpen) } })
        }
        if (t.sources.isNotEmpty()) {
            HudLabel("Sources · ${t.sources.size}", Neon.Faint, Modifier.padding(top = 10.dp, bottom = 2.dp))
            t.sources.forEach { s ->
                val c = Neon.accentFor(folderOf(s.path))
                Row(Modifier.fillMaxWidth().clickable { onOpen(s.path) }.padding(vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.size(5.dp).background(c))
                    Text(s.title.ifEmpty { s.path }, color = Neon.Text, style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(start = 8.dp))
                }
            }
        }
    }
}
