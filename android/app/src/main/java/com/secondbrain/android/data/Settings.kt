package com.secondbrain.android.data

import android.content.Context
import android.content.SharedPreferences
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import java.net.URLDecoder
import java.security.MessageDigest

data class ServerConfig(val url: String, val token: String) {
    val isConfigured get() = url.isNotBlank()
}

/**
 * Cleans a pasted token: drops a "BRAIN_TOKEN=" label (what `grep` prints),
 * then everything that can't be part of a token, including the invisible
 * characters chat and mail apps add when text is copied out of them.
 */
fun cleanToken(raw: String): String =
    raw.substringAfter("BRAIN_TOKEN=").filter { it in 'a'..'z' || it in 'A'..'Z' || it in '0'..'9' || it == '-' || it == '_' }

/**
 * "64 characters · 5505…13c6 · check 64f555": enough to compare with the
 * server without showing the token. The check (start of its SHA-256) changes
 * with any typo, including in the middle that the ends don't show.
 */
fun tokenFingerprint(token: String): String =
    if (token.length < 10) "${token.length} characters"
    else "${token.length} characters · ${token.take(4)}…${token.takeLast(4)} · check ${tokenCheck(token)}"

fun tokenCheck(token: String): String =
    MessageDigest.getInstance("SHA-256").digest(token.toByteArray()).joinToString("") { "%02x".format(it) }.take(6)

/** Reads the Mac app's pairing QR code: secondbrain://pair?url=…&token=… */
fun parsePairing(text: String): ServerConfig? {
    val uri = runCatching { java.net.URI(text.trim()) }.getOrNull() ?: return null
    if (uri.scheme != "secondbrain" || uri.host != "pair") return null
    val q = (uri.rawQuery ?: return null).split('&').associate {
        val (k, v) = it.split('=', limit = 2).let { p -> p[0] to p.getOrElse(1) { "" } }
        k to URLDecoder.decode(v, "UTF-8")
    }
    val url = q["url"]?.takeIf { it.startsWith("http://") || it.startsWith("https://") } ?: return null
    return ServerConfig(url, cleanToken(q["token"].orEmpty()))
}

/** Server URL and bearer token, encrypted at rest with a Keystore-backed key. */
class SettingsStore(context: Context) {
    private val prefs: SharedPreferences = EncryptedSharedPreferences.create(
        context,
        "brain_settings",
        MasterKey.Builder(context).setKeyScheme(MasterKey.KeyScheme.AES256_GCM).build(),
        EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
        EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
    )

    private val _config = MutableStateFlow(read())
    val config: StateFlow<ServerConfig> = _config.asStateFlow()

    private fun read() = ServerConfig(
        url = prefs.getString(KEY_URL, "") ?: "",
        token = prefs.getString(KEY_TOKEN, "") ?: "",
    )

    /** Check for finished agent runs in the background and notify. */
    var notifyRuns: Boolean
        get() = prefs.getBoolean(KEY_NOTIFY, false)
        set(v) { prefs.edit().putBoolean(KEY_NOTIFY, v).apply() }

    /** Read chat answers aloud with the phone's text-to-speech voice. */
    var speakAnswers: Boolean
        get() = prefs.getBoolean(KEY_SPEAK, false)
        set(v) { prefs.edit().putBoolean(KEY_SPEAK, v).apply() }

    /** Keep dictation audio on the phone (no cloud speech service). */
    var onDeviceDictation: Boolean
        get() = prefs.getBoolean(KEY_ON_DEVICE, true)
        set(v) { prefs.edit().putBoolean(KEY_ON_DEVICE, v).apply() }

    fun save(config: ServerConfig) {
        prefs.edit().putString(KEY_URL, config.url.trim().trimEnd('/'))
            .putString(KEY_TOKEN, cleanToken(config.token)).apply()
        _config.value = read()
    }

    private companion object {
        const val KEY_URL = "server_url"
        const val KEY_TOKEN = "token"
        const val KEY_SPEAK = "speak_answers"
        const val KEY_ON_DEVICE = "on_device_dictation"
        const val KEY_NOTIFY = "notify_runs"
    }
}
