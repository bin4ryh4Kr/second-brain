package com.secondbrain.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MenuAnchorType
import androidx.compose.material3.Switch
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import com.secondbrain.android.data.AIStatus
import com.secondbrain.android.data.ModelsState
import com.secondbrain.android.voice.onDeviceRecognitionAvailable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.secondbrain.android.brain
import com.secondbrain.android.data.BrainApi
import com.secondbrain.android.data.HostPolicy
import com.secondbrain.android.data.ServerConfig
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(onBack: () -> Unit) {
    val app = LocalContext.current.brain
    val saved = app.settings.config.value
    var url by remember { mutableStateOf(saved.url.ifEmpty { "http://" }) }
    var token by remember { mutableStateOf(saved.token) }
    var result by remember { mutableStateOf<Pair<Boolean, String>?>(null) }
    var testing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val urlError = HostPolicy.check(url).exceptionOrNull()?.message?.takeIf { url.length > "http://".length }

    fun test() = scope.launch {
        testing = true
        // Test the values on screen, not the saved ones.
        val probe = BrainApi({ ServerConfig(url.trim().trimEnd('/'), token.trim()) })
        result = runCatching {
            val h = probe.health()
            probe.status() // needs the token, so this checks auth too
            "Connected — brain ${h.version}"
        }.fold({ true to it }, { false to it.friendly() })
        testing = false
    }

    Scaffold(containerColor = androidx.compose.ui.graphics.Color.Transparent, topBar = {
        TopAppBar(
            colors = neonBarColors(),
            title = { Text("SETTINGS") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Back") } },
        )
    }) { padding ->
        Column(
            Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text("Brain server", style = MaterialTheme.typography.titleMedium)
            OutlinedTextField(
                url, { url = it; result = null },
                label = { Text("Server URL") },
                placeholder = { Text("http://my-server:7777") },
                isError = urlError != null,
                supportingText = {
                    Text(urlError ?: "Your Ubuntu server's Tailscale name or IP, port 7777. Emulator → Mac: http://10.0.2.2:7777")
                },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(
                token, { token = it; result = null },
                label = { Text("API token") },
                supportingText = { Text("BRAIN_TOKEN from /etc/brain/brain.env. Leave empty if the server has none.") },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                modifier = Modifier.fillMaxWidth(),
            )
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                OutlinedButton(onClick = { test() }, enabled = !testing && urlError == null) { Text(if (testing) "Testing…" else "Test connection") }
                Button(
                    onClick = { app.settings.save(ServerConfig(url, token)); onBack() },
                    enabled = urlError == null && url.length > "http://".length,
                ) { Text("Save") }
            }
            result?.let { (ok, msg) ->
                Text(msg, color = if (ok) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error)
            }
            Text(
                "The token is stored encrypted with a key in the Android Keystore. Plain http:// is only allowed to " +
                    "private addresses (Tailscale, NetBird, LAN); anything public needs https://.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (saved.isConfigured) {
                HorizontalDivider(Modifier.padding(vertical = 8.dp))
                ModelsSettings()
            }
            HorizontalDivider(Modifier.padding(vertical = 8.dp))
            VoiceSettings()
        }
    }
}

/** Chat and vision model, chosen from what Ollama has on the server. Applies to every app at once. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ModelsSettings() {
    val api = LocalContext.current.brain.api
    val scope = rememberCoroutineScope()
    var state by remember { mutableStateOf<ModelsState?>(null) }
    var chat by remember { mutableStateOf("") }
    var vision by remember { mutableStateOf("") }
    var message by remember { mutableStateOf<Pair<Boolean, String>?>(null) }
    var busy by remember { mutableStateOf(false) }
    fun show(m: ModelsState) { state = m; chat = m.chatModel; vision = m.visionModel }
    LaunchedEffect(Unit) {
        runCatching { api.models() }.onSuccess(::show).onFailure { message = false to it.friendly() }
    }

    Text("AI models", style = MaterialTheme.typography.titleMedium)
    val m = state
    if (m == null) {
        Text(message?.second ?: "Loading models…", style = MaterialTheme.typography.bodySmall,
            color = if (message?.first == false) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        return
    }
    val chatModels = m.models.filter { it.can("completion") }
    val visionModels = m.models.filter { it.can("vision") }
    val chatCanSee = m.models.firstOrNull { it.name == chat }?.can("vision") == true
    ModelPicker("Chat model", chat, chatModels.map { it.name to it.label }) { chat = it; message = null }
    ModelPicker("Vision model", vision,
        listOf("" to if (chatCanSee) "Automatic ($chat can see)" else "Automatic (none: chat model can't see)") +
            visionModels.map { it.name to it.label }) { vision = it; message = null }
    Text("Embedding model: ${m.embedModel} (set in brain.env)", style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant)
    Button(
        enabled = !busy && (chat != m.chatModel || vision != m.visionModel),
        onClick = {
            busy = true
            scope.launch {
                runCatching { api.setModels(chat, vision) }
                    .onSuccess { show(it); message = true to "Now using ${it.chatModel}" }
                    .onFailure { message = false to it.friendly() }
                busy = false
            }
        },
    ) { Text(if (busy) "Switching…" else "Use these models") }
    message?.let { (ok, msg) -> Text(msg, color = if (ok) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error) }
    Text("Install more with `ollama pull <model>` on the server. Vision models such as qwen3-vl:4b describe photos " +
        "and answer questions about images.", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ModelPicker(label: String, selected: String, options: List<Pair<String, String>>, onPick: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    ExposedDropdownMenuBox(expanded = open, onExpandedChange = { open = it }) {
        OutlinedTextField(
            value = options.firstOrNull { it.first == selected }?.second ?: selected,
            onValueChange = {}, readOnly = true, singleLine = true,
            label = { Text(label) },
            trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(open) },
            modifier = Modifier.fillMaxWidth().menuAnchor(MenuAnchorType.PrimaryNotEditable),
        )
        ExposedDropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            options.forEach { (value, text) ->
                DropdownMenuItem(text = { Text(text) }, onClick = { onPick(value); open = false })
            }
        }
    }
}

@Composable
private fun VoiceSettings() {
    val context = LocalContext.current
    val app = context.brain
    var speak by remember { mutableStateOf(app.settings.speakAnswers) }
    var onDevice by remember { mutableStateOf(app.settings.onDeviceDictation) }
    var audio by remember { mutableStateOf<AIStatus?>(null) }
    LaunchedEffect(Unit) { if (app.settings.config.value.isConfigured) audio = runCatching { app.api.dashboard().ai }.getOrNull() }

    Text("Voice", style = MaterialTheme.typography.titleMedium)
    SwitchRow("Read chat answers aloud", speak) { speak = it; app.settings.speakAnswers = it }
    SwitchRow("On-device dictation only", onDevice) { onDevice = it; app.settings.onDeviceDictation = it }
    Text(
        when {
            !onDevice -> "Dictation may use your phone's online speech service (e.g. Google)."
            onDeviceRecognitionAvailable(context) -> "Dictation runs on this phone; audio isn't sent anywhere."
            else -> "This phone has no dedicated on-device recognizer, so dictation asks the speech service to work " +
                "offline. Download your language under Settings › System › Languages › Speech for that to work."
        },
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    audio?.let {
        Text(
            if (it.audio) "Voice memos are transcribed on your brain server." else "Voice memos aren't transcribed: ${it.audioError.ifEmpty { "audio is off on the server" }}",
            style = MaterialTheme.typography.bodySmall,
            color = if (it.audio) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error,
        )
    }
}

@Composable
private fun SwitchRow(label: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(label, Modifier.weight(1f), style = MaterialTheme.typography.bodyLarge)
        Switch(checked, onChange)
    }
}
