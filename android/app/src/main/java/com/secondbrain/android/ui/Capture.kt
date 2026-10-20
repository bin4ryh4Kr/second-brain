package com.secondbrain.android.ui

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AddPhotoAlternate
import androidx.compose.material.icons.outlined.AudioFile
import androidx.compose.material.icons.outlined.FiberManualRecord
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.Stop
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import com.secondbrain.android.brain
import com.secondbrain.android.data.Attachment
import com.secondbrain.android.data.Note
import com.secondbrain.android.media.Media
import com.secondbrain.android.media.MemoRecorder
import com.secondbrain.android.voice.rememberVoiceInput
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Quick capture into inbox/: text, photos and voice memos. Used by the Mission
 * Control FAB and the share-sheet activity. The server describes photos and
 * transcribes recordings after saving, so this returns right away.
 */
@Composable
fun CaptureDialog(
    initial: String,
    source: String,
    onDismiss: () -> Unit,
    onSaved: (Note) -> Unit,
    initialAttachments: List<Attachment> = emptyList(),
    autoRecord: Boolean = false,
) {
    val context = LocalContext.current
    val api = context.brain.api
    val scope = rememberCoroutineScope()
    var text by remember { mutableStateOf(initial) }
    var attachments by remember { mutableStateOf(initialAttachments) }
    var saving by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var src by remember { mutableStateOf(source) }
    val recorder = remember { MemoRecorder(context) }
    var recording by remember { mutableStateOf(false) }
    var elapsed by remember { mutableLongStateOf(0L) }
    DisposableEffect(Unit) { onDispose { recorder.cancel() } }
    LaunchedEffect(recording) {
        while (recording) { elapsed = (System.currentTimeMillis() - recorder.startedAt) / 1000; delay(500) }
    }

    val voice = rememberVoiceInput(
        onResult = {
            text = if (text.isBlank()) it else text.trimEnd() + "\n" + it
            if (source == "android") src = "android-voice"
        },
        onError = { error = it },
    )
    fun add(uris: List<android.net.Uri>) = scope.launch {
        for (uri in uris) {
            runCatching { Media.attachment(context, uri) }
                .onSuccess { attachments = attachments + it }
                .onFailure { error = it.message ?: it.friendly() }
        }
    }
    val pickPhotos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(8)) { add(it) }
    val pickAudio = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { add(it) }
    fun startRecording() = runCatching { recorder.start(); recording = true; error = null }
        .onFailure { error = "Couldn't start recording: ${it.message}" }
    val micPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) startRecording() else error = "Microphone permission is needed to record a voice memo"
    }
    fun toggleRecording() {
        if (recording) {
            recording = false
            recorder.stop()?.let { attachments = attachments + it } ?: run { error = "Recording too short" }
        } else if (ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
            startRecording()
        } else {
            micPermission.launch(Manifest.permission.RECORD_AUDIO)
        }
    }

    // The home-screen widget's "Voice" button starts a memo straight away.
    LaunchedEffect(Unit) { if (autoRecord) toggleRecording() }

    AlertDialog(
        onDismissRequest = { if (!saving && !recording) onDismiss() },
        title = { Text("Capture") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(
                    value = if (voice.listening) listOf(text, voice.partial).filter { it.isNotBlank() }.joinToString("\n") else text,
                    onValueChange = { text = it; error = null },
                    placeholder = { Text(if (voice.listening) "Listening…" else "A thought, link, or task (- [ ] …)") },
                    trailingIcon = {
                        IconButton(onClick = { if (voice.listening) voice.stop() else voice.start() }) {
                            Icon(
                                Icons.Outlined.Mic, "Dictate",
                                tint = if (voice.listening) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    },
                    modifier = Modifier.fillMaxWidth().heightIn(min = 120.dp),
                )
                if (attachments.isNotEmpty()) {
                    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        attachments.forEach { a -> AttachmentChip(a) { attachments = attachments - a } }
                    }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    IconButton(onClick = { pickPhotos.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) },
                        enabled = !recording) { Icon(Icons.Outlined.AddPhotoAlternate, "Add photo", tint = Neon.Cyan) }
                    IconButton(onClick = { pickAudio.launch("audio/*") }, enabled = !recording) {
                        Icon(Icons.Outlined.AudioFile, "Add audio file", tint = Neon.Lime)
                    }
                    TextButton(onClick = ::toggleRecording) {
                        Icon(if (recording) Icons.Outlined.Stop else Icons.Outlined.FiberManualRecord, null,
                            tint = if (recording) MaterialTheme.colorScheme.error else Neon.Magenta)
                        Text(if (recording) "  Stop %d:%02d".format(elapsed / 60, elapsed % 60) else "  Voice memo",
                            color = if (recording) MaterialTheme.colorScheme.error else Neon.Magenta)
                    }
                }
                if (attachments.isNotEmpty()) {
                    Text("Photos get a description and recordings a transcript, added on the server in a minute or two.",
                        style = MaterialTheme.typography.bodySmall, color = Neon.Dim)
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
            }
        },
        confirmButton = {
            TextButton(
                enabled = (text.isNotBlank() || attachments.isNotEmpty()) && !saving && !recording,
                onClick = {
                    saving = true
                    scope.launch {
                        runCatching { api.capture(text, src, attachments) }
                            .onSuccess(onSaved)
                            .onFailure { error = it.friendly(); saving = false }
                    }
                },
            ) { Text(if (saving) "Saving…" else if (isLink(text) && attachments.isEmpty()) "Clip page" else "Save to inbox") }
        },
        dismissButton = { TextButton(onClick = onDismiss, enabled = !saving && !recording) { Text("Cancel") } },
    )
}

/** A capture that is only a web address is saved by the server as a web clip. */
fun isLink(text: String): Boolean = text.trim().let { t -> (t.startsWith("http://") || t.startsWith("https://")) && t.none { it.isWhitespace() } }
