package com.secondbrain.android.data

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement

// Mirrors the Go server's JSON (docs/API.md). Every field has a default so a
// missing or null value never breaks decoding.

@Serializable
data class Health(val status: String = "", val version: String = "")

@Serializable
data class NoteSummary(
    val path: String = "",
    val title: String = "",
    val tags: List<String> = emptyList(),
    val modified: Long = 0, // Unix seconds
)

@Serializable
data class Note(
    val path: String = "",
    val title: String = "",
    val tags: List<String> = emptyList(),
    val body: String = "",
    val links: List<String> = emptyList(),
    val modified: String = "", // RFC 3339
    val meta: Map<String, JsonElement> = emptyMap(),
)

@Serializable
data class NoteResponse(val note: Note = Note(), val backlinks: List<NoteSummary> = emptyList())

@Serializable
data class SearchHit(
    val path: String = "",
    val title: String = "",
    val snippet: String = "", // FTS matches are wrapped in **…**
    val score: Double = 0.0,
)

@Serializable
data class Stats(
    val notes: Int = 0,
    @SerialName("notes_this_week") val notesThisWeek: Int = 0,
    val inbox: Int = 0,
    @SerialName("feed_today") val feedToday: Int = 0,
    @SerialName("ideas_this_week") val ideasThisWeek: Int = 0,
    @SerialName("embedded_chunks") val embeddedChunks: Int = 0,
    @SerialName("pending_embeds") val pendingEmbeds: Int = 0,
)

@Serializable
data class AIStatus(
    val ok: Boolean = false,
    val error: String = "",
    val url: String = "",
    @SerialName("chat_model") val chatModel: String = "",
    @SerialName("embed_model") val embedModel: String = "",
    /** The model that will look at images; empty when none can. */
    @SerialName("vision_model") val visionModel: String = "",
    /** The server can transcribe voice memos. */
    val audio: Boolean = false,
    @SerialName("audio_error") val audioError: String = "",
)

@Serializable
data class ModelInfo(
    val name: String = "",
    val size: Long = 0,
    val family: String = "",
    @SerialName("parameter_size") val parameterSize: String = "",
    val capabilities: List<String> = emptyList(),
) {
    fun can(capability: String) = capability in capabilities
    val label: String get() = if (size > 0) "$name · ${"%.1f".format(size / 1e9)} GB" else name
}

@Serializable
data class ModelsState(
    @SerialName("chat_model") val chatModel: String = "",
    /** As chosen; empty means automatic (the chat model, if it can see). */
    @SerialName("vision_model") val visionModel: String = "",
    @SerialName("vision_active") val visionActive: String = "",
    @SerialName("embed_model") val embedModel: String = "",
    val models: List<ModelInfo> = emptyList(),
)

/** A photo or recording sent with a capture; data is base64. */
@Serializable
data class Attachment(val name: String, val type: String, val data: String) {
    val isImage get() = type.startsWith("image/")
}

@Serializable
data class Task(val path: String = "", val title: String = "", val text: String = "", val line: Int = 0)

@Serializable
data class Run(
    val id: Long = 0,
    val agent: String = "",
    val started: Long = 0,
    val finished: Long = 0,
    val status: String = "", // queued | running | ok | error
    val message: String = "",
    val outputs: List<String> = emptyList(),
)

@Serializable
data class Dashboard(
    val stats: Stats = Stats(),
    val ai: AIStatus = AIStatus(),
    val feed: List<NoteSummary> = emptyList(),
    val ideas: List<NoteSummary> = emptyList(),
    val reports: List<NoteSummary> = emptyList(),
    val inbox: List<NoteSummary> = emptyList(),
    val recent: List<NoteSummary> = emptyList(),
    val tasks: List<Task> = emptyList(),
    val runs: List<Run> = emptyList(),
    val greeting: String = "",
)

@Serializable
data class Agent(
    val name: String = "",
    val path: String = "",
    val kind: String = "",
    val enabled: Boolean = false,
    val every: String = "",
    val output: String = "",
    val error: String = "",
    @SerialName("last_run") val lastRun: Long = 0,
    @SerialName("next_run") val nextRun: Long = 0,
    val running: Boolean = false,
    /** Waiting for another agent to finish (servers ≥ 0.2.1). */
    val queued: Boolean = false,
)

@Serializable
data class ChatMessage(val role: String, val content: String, val images: List<String> = emptyList())

@Serializable
data class ChatSource(val path: String = "", val title: String = "")

/** One line of the POST /api/chat NDJSON stream. */
@Serializable
data class ChatChunk(
    val delta: String? = null,
    val done: Boolean = false,
    val answer: String = "",
    val sources: List<ChatSource> = emptyList(),
    val saved: String? = null,
    val error: String? = null,
)

// ---- 0.3: themes, inbox triage, live events

@Serializable
data class ThemeInfo(
    val id: String = "",
    val name: String = "",
    val dark: Boolean = true,
    val glow: Boolean = false,
    val shape: String = "rounded",
    val colors: Map<String, String> = emptyMap(),
)

@Serializable
data class ThemesResponse(val current: String = "neon", val themes: List<ThemeInfo> = emptyList())

@Serializable
data class Suggestion(val folder: String = "", val tags: List<String> = emptyList(), val title: String = "")

@Serializable
data class InboxItem(
    val path: String = "",
    val title: String = "",
    val preview: String = "",
    val modified: Long = 0,
    val suggestion: Suggestion? = null,
    val pending: Boolean = false,
)

@Serializable
data class InboxResponse(val items: List<InboxItem> = emptyList(), val folders: List<String> = emptyList())

@Serializable
internal data class FileBody(val path: String, val folder: String, val tags: List<String>, val title: String)

@Serializable
internal data class ThemeBody(val theme: String)

@Serializable
internal data class PathBody(val path: String = "")

@Serializable
internal data class PairBody(val code: String)

@Serializable
internal data class PairToken(val token: String = "")
