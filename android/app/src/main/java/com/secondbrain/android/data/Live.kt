package com.secondbrain.android.data

import android.content.Context
import com.secondbrain.android.ui.Neon
import com.secondbrain.android.ui.Palette
import com.secondbrain.android.ui.from
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json

/**
 * Keeps the app in step with the server while it's on screen: follows the
 * live event stream and bumps [tick] when something changed (a note saved on
 * another device, an agent finishing), so screens reload. Also applies the
 * server's theme. Started and stopped by MainActivity with the app's
 * visibility, so it costs no battery in the background.
 */
class Live(private val context: Context, private val api: BrainApi) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private val _tick = MutableStateFlow(0)
    val tick: StateFlow<Int> = _tick.asStateFlow()
    private val _connected = MutableStateFlow(false)
    val connected: StateFlow<Boolean> = _connected.asStateFlow()
    private var job: Job? = null
    private var bump: Job? = null
    private val prefs = context.getSharedPreferences("live", Context.MODE_PRIVATE)
    private val json = Json { ignoreUnknownKeys = true }

    init {
        // Last theme first, so the app doesn't flash Neon before the server answers.
        prefs.getString("theme", null)?.let { runCatching { Neon.palette = Palette.from(json.decodeFromString<ThemeInfo>(it)) } }
    }

    fun start() {
        if (job?.isActive == true) return
        _tick.value++ // coming back to the app: reload what's on screen
        job = scope.launch {
            var backoff = 2_000L
            while (isActive) {
                loadTheme()
                runCatching {
                    api.events { type ->
                        _connected.value = true
                        backoff = 2_000L
                        if (type == "settings") scope.launch { loadTheme() }
                        changed()
                    }
                }
                _connected.value = false
                delay(backoff)
                backoff = (backoff * 2).coerceAtMost(60_000L)
            }
        }
    }

    fun stop() {
        job?.cancel()
        job = null
        _connected.value = false
    }

    /** Coalesces bursts (an agent writing several notes) into one reload. */
    private fun changed() {
        bump?.cancel()
        bump = scope.launch { delay(400); _tick.value++ }
    }

    suspend fun loadTheme() {
        val t = runCatching { api.themes() }.getOrNull() ?: return
        val theme = t.themes.firstOrNull { it.id == t.current } ?: return
        applyTheme(theme)
    }

    fun applyTheme(theme: ThemeInfo) {
        val p = Palette.from(theme)
        if (p != Neon.palette) Neon.palette = p
        prefs.edit().putString("theme", json.encodeToString(ThemeInfo.serializer(), theme)).apply()
    }
}
