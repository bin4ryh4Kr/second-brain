package com.secondbrain.android

import android.app.Application
import android.content.Context
import com.secondbrain.android.data.BrainApi
import com.secondbrain.android.data.SettingsStore
import com.secondbrain.android.media.Speaker

class BrainApp : Application() {
    val settings by lazy { SettingsStore(this) }
    val api by lazy { BrainApi({ settings.config.value }) }
    val speaker by lazy { Speaker(this) }
    /** A server address + token from a pairing code, waiting for the user to Save in Settings. */
    val pendingPairing = kotlinx.coroutines.flow.MutableStateFlow<com.secondbrain.android.data.ServerConfig?>(null)
    val live by lazy { com.secondbrain.android.data.Live(this, api) }
}

val Context.brain: BrainApp get() = applicationContext as BrainApp
