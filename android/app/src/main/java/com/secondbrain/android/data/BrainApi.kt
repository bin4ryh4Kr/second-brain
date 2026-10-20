package com.secondbrain.android.data

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resumeWithException

class ApiException(val status: Int, message: String) : IOException(message)

/** Client for the brain server's HTTP API. Reads the current server config on every call. */
class BrainApi(private val config: () -> ServerConfig, client: OkHttpClient? = null) {

    private val http = client ?: OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(30, TimeUnit.SECONDS)
        .build()

    // Chat answers come from a local model and can pause for a long time between tokens.
    // The event stream sends a ping every 25 s; a minute of silence means it's dead.
    private val events = http.newBuilder().readTimeout(70, TimeUnit.SECONDS).build()

    private val streaming = http.newBuilder().readTimeout(10, TimeUnit.MINUTES).writeTimeout(5, TimeUnit.MINUTES).build()

    // ---- Endpoints -------------------------------------------------------

    suspend fun health(): Health = get(url("health"))
    suspend fun status(): Map<String, kotlinx.serialization.json.JsonElement> = get(url("status"))
    suspend fun dashboard(): Dashboard = get(url("dashboard"))

    suspend fun notes(prefix: String = "", limit: Int = 500): List<NoteSummary> = get(
        url("notes").newBuilder().apply {
            if (prefix.isNotEmpty()) addQueryParameter("prefix", prefix)
            addQueryParameter("limit", limit.toString())
        }.build()
    )

    suspend fun note(path: String): NoteResponse = get(notePath(path))

    suspend fun search(q: String, limit: Int = 30): List<SearchHit> = get(
        url("search").newBuilder().addQueryParameter("q", q).addQueryParameter("limit", limit.toString()).build()
    )

    /** Resolves a `[[wikilink]]` name to a note path, or null if no note has that name. */
    suspend fun resolve(name: String): String? = try {
        get<Resolved>(url("resolve").newBuilder().addQueryParameter("name", name).build()).path
    } catch (e: ApiException) {
        if (e.status == 404) null else throw e
    }

    /** Uploads can be large voice memos over a slow link, so they get the long timeouts. */
    suspend fun capture(text: String, source: String = "android", attachments: List<Attachment> = emptyList()): Note =
        decode(send(request(url("capture")).post(json.encodeToString(CaptureBody(text, source, attachments)).toRequestBody(JSON)).build(), streaming))

    suspend fun models(): ModelsState = get(url("models"))

    suspend fun setModels(chat: String, vision: String): ModelsState = decode(
        send(request(url("models")).put(json.encodeToString(ModelsBody(chat, vision)).toRequestBody(JSON)).build())
    )

    /** Bytes of an attachment stored in the vault. */
    suspend fun file(path: String): ByteArray = withContext(Dispatchers.IO) {
        val u = base().newBuilder().addPathSegments("api/files").apply {
            path.split('/').filter { it.isNotEmpty() }.forEach { addPathSegment(it) }
        }.build()
        http.newCall(request(u).get().build()).await().use { resp ->
            if (!resp.isSuccessful) throw error(resp)
            resp.body?.bytes() ?: ByteArray(0)
        }
    }

    suspend fun completeTask(task: Task) {
        post<CompleteBody, Unit>(url("tasks", "complete"), CompleteBody(task.path, task.text))
    }

    suspend fun agents(): List<Agent> = get(url("agents"))

    suspend fun runAgent(name: String) {
        post<RunBody, Unit>(url("agents", "run"), RunBody(name))
    }

    suspend fun runs(agent: String = "", limit: Int = 50): List<Run> = get(
        url("runs").newBuilder().apply {
            if (agent.isNotEmpty()) addQueryParameter("agent", agent)
            addQueryParameter("limit", limit.toString())
        }.build()
    )

    /**
     * Streams POST /api/chat. Emits each NDJSON line as a [ChatChunk]: deltas,
     * then one chunk with done=true (or one with error set). Cancelling the
     * collector cancels the HTTP call.
     */
    fun chat(messages: List<ChatMessage>, save: Boolean = false): Flow<ChatChunk> = flow {
        val req = request(url("chat"))
            .post(json.encodeToString(ChatBody(messages, save)).toRequestBody(JSON))
            .build()
        val call = streaming.newCall(req)
        try {
            call.execute().use { resp ->
                if (!resp.isSuccessful) throw error(resp)
                val source = resp.body!!.source()
                while (true) {
                    val line = source.readUtf8Line() ?: break
                    if (line.isBlank()) continue
                    val chunk = json.decodeFromString<ChatChunk>(line)
                    emit(chunk)
                    if (chunk.done || chunk.error != null) break
                }
            }
        } finally {
            call.cancel()
        }
    }.flowOn(Dispatchers.IO)

    /** Trades a 6-digit pairing code (shown on a signed-in device) for the API token. */
    suspend fun pairClaim(code: String): String = post<PairBody, PairToken>(url("pair", "claim"), PairBody(code)).token

    suspend fun themes(): ThemesResponse = get(url("themes"))

    suspend fun setTheme(id: String) {
        decode<Unit>(send(request(url("settings")).put(json.encodeToString(ThemeBody(id)).toRequestBody(JSON)).build()))
    }

    suspend fun inbox(): InboxResponse = get(url("inbox"))

    suspend fun fileNote(path: String, s: Suggestion) {
        post<FileBody, Unit>(url("inbox", "file"), FileBody(path, s.folder, s.tags, s.title))
    }

    suspend fun suggestAll() {
        post<PathBody, Unit>(url("inbox", "suggest"), PathBody())
    }

    /**
     * Follows the server's live event stream (Server-Sent Events) until it
     * ends or the coroutine is cancelled, calling [onEvent] with each event
     * type ("note", "run", "settings" …).
     */
    suspend fun events(onEvent: (String) -> Unit) = withContext(Dispatchers.IO) {
        val call = events.newCall(request(url("events")).get().build())
        val cancel = kotlinx.coroutines.currentCoroutineContext()[kotlinx.coroutines.Job]?.invokeOnCompletion { call.cancel() }
        try {
            call.execute().use { resp ->
                if (!resp.isSuccessful) throw error(resp)
                val source = resp.body!!.source()
                while (true) {
                    val line = source.readUtf8Line() ?: break
                    if (line.startsWith("event:")) onEvent(line.removePrefix("event:").trim())
                }
            }
        } finally {
            cancel?.dispose()
            call.cancel()
        }
    }

    // ---- Plumbing --------------------------------------------------------

    private fun base(): HttpUrl {
        val cfg = config()
        if (!cfg.isConfigured) throw ApiException(0, "Set the server URL in Settings first")
        return HostPolicy.check(cfg.url).getOrElse { throw ApiException(0, it.message ?: "Invalid server URL") }
    }

    private fun url(vararg segments: String): HttpUrl =
        base().newBuilder().addPathSegment("api").apply { segments.forEach { addPathSegment(it) } }.build()

    /** Each vault path segment is encoded on its own, so "feed/a b.md" → feed/a%20b.md. */
    private fun notePath(path: String): HttpUrl =
        base().newBuilder().addPathSegments("api/notes").apply {
            path.split('/').filter { it.isNotEmpty() }.forEach { addPathSegment(it) }
        }.build()

    private fun request(url: HttpUrl): Request.Builder = Request.Builder().url(url).apply {
        val token = config().token
        if (token.isNotEmpty()) header("Authorization", "Bearer $token")
    }

    private suspend inline fun <reified T> get(url: HttpUrl): T = decode(send(request(url).get().build()))

    private suspend inline fun <reified B, reified T> post(url: HttpUrl, body: B): T =
        decode(send(request(url).post(json.encodeToString(body).toRequestBody(JSON)).build()))

    private inline fun <reified T> decode(body: String): T =
        if (T::class == Unit::class) Unit as T else json.decodeFromString(body)

    private suspend fun send(req: Request, client: OkHttpClient = http): String = withContext(Dispatchers.IO) {
        client.newCall(req).await().use { resp ->
            if (!resp.isSuccessful) throw error(resp)
            resp.body?.string() ?: ""
        }
    }

    private fun error(resp: Response): ApiException {
        val text = resp.body?.string().orEmpty()
        val msg = runCatching { json.decodeFromString<ErrorBody>(text).error }.getOrNull()
            ?: text.ifBlank { resp.message }
        return ApiException(resp.code, if (resp.code == 401) "Unauthorized — check the token in Settings" else msg)
    }

    private suspend fun Call.await(): Response = suspendCancellableCoroutine { cont ->
        enqueue(object : Callback {
            override fun onResponse(call: Call, response: Response) = cont.resume(response) { _: Throwable -> response.close() }
            override fun onFailure(call: Call, e: IOException) = cont.resumeWithException(e)
        })
        cont.invokeOnCancellation { cancel() }
    }

    @Serializable private data class Resolved(val path: String)
    @Serializable private data class ErrorBody(val error: String)
    @Serializable private data class CaptureBody(val text: String, val source: String, val attachments: List<Attachment> = emptyList())
    @Serializable private data class ModelsBody(
        @kotlinx.serialization.SerialName("chat_model") val chatModel: String,
        @kotlinx.serialization.SerialName("vision_model") val visionModel: String,
    )
    @Serializable private data class CompleteBody(val path: String, val text: String)
    @Serializable private data class RunBody(val agent: String)
    @Serializable private data class ChatBody(val messages: List<ChatMessage>, val save: Boolean)

    companion object {
        private val JSON = "application/json".toMediaType()
        val json = Json {
            ignoreUnknownKeys = true
            coerceInputValues = true // null → field default (Go encodes empty slices as null)
            explicitNulls = false
        }
    }
}
