package com.secondbrain.android.data

import android.content.Context
import android.content.SharedPreferences
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

data class ServerConfig(val url: String, val token: String) {
    val isConfigured get() = url.isNotBlank()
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
            .putString(KEY_TOKEN, config.token.trim()).apply()
        _config.value = read()
    }

    private companion object {
        const val KEY_URL = "server_url"
        const val KEY_TOKEN = "token"
        const val KEY_SPEAK = "speak_answers"
        const val KEY_ON_DEVICE = "on_device_dictation"
    }
}
